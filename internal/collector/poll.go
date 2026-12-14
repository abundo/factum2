package collector

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/abundo/factum2/internal/collector/snmp"
	"github.com/abundo/factum2/internal/metrics"
	"github.com/abundo/factum2/internal/monitor/alert"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Writer accepts metric samples (VictoriaMetrics import, mock, …).
type Writer interface {
	WriteImport(ctx context.Context, samples []metrics.Sample) error
}

// SNMPOpen opens an SNMP querier. Tests replace this.
type SNMPOpen func(ctx context.Context, address, community string, timeout time.Duration) (snmp.Querier, error)

// Options configure the embeddable poller.
type Options struct {
	CollectorID  string
	SeriesBudget int
	Concurrency  int
	OpenSNMP     SNMPOpen
	Now          func() time.Time
	Log          *slog.Logger
}

// Poller runs IF-MIB polls for assigned checks and writes samples.
type Poller struct {
	db     *gorm.DB
	writer Writer
	opts   Options
}

// NewPoller builds a Poller. writer may be nil only for dry reconcile tests.
func NewPoller(db *gorm.DB, writer Writer, opts Options) *Poller {
	if opts.CollectorID == "" {
		opts.CollectorID = "local"
	}
	if opts.SeriesBudget <= 0 {
		opts.SeriesBudget = 500
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	if opts.OpenSNMP == nil {
		opts.OpenSNMP = snmp.Open
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &Poller{db: db, writer: writer, opts: opts}
}

// RunOnce reconciles nothing — polls current assignments once.
func (p *Poller) RunOnce(ctx context.Context) error {
	tasks, err := p.loadTasks(ctx)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}

	type result struct {
		samples []metrics.Sample
		err     error
		task    pollTask
		msg     string
		state   string
	}

	sem := make(chan struct{}, p.opts.Concurrency)
	var wg sync.WaitGroup
	results := make(chan result, len(tasks))

	for _, t := range tasks {
		t := t
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-ctx.Done():
				results <- result{task: t, err: ctx.Err(), state: "unknown", msg: ctx.Err().Error()}
				return
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()
			samples, msg, state, err := p.pollDevice(ctx, t)
			results <- result{samples: samples, err: err, task: t, msg: msg, state: state}
		}()
	}
	wg.Wait()
	close(results)

	var all []metrics.Sample
	var firstErr error
	for r := range results {
		if err := p.saveState(ctx, r.task, r.state, r.msg); err != nil && firstErr == nil {
			firstErr = err
		}
		if r.err != nil && firstErr == nil {
			firstErr = r.err
			p.opts.Log.Warn("collector poll failed", "device_id", r.task.DeviceID, "error", r.err)
		}
		all = append(all, r.samples...)
	}
	if p.writer != nil && len(all) > 0 {
		if err := p.writer.WriteImport(ctx, all); err != nil {
			return fmt.Errorf("collector: write samples: %w", err)
		}
	}
	return firstErr
}

type pollTask struct {
	CheckID        uint
	TargetID       uint
	DeviceID       uint
	Address        string
	Community      string
	Timeout        time.Duration
	Epoch          uint64
	Generation     uint64
	Interfaces     []models.Interface
}

func (p *Poller) loadTasks(ctx context.Context) ([]pollTask, error) {
	var rows []struct {
		models.MonitorAssignment
		CheckType       string
		TimeoutSeconds  int
		TargetResource  uint
		TargetAddress   string
		TargetEnabled   bool
		CheckEnabled    bool
		CheckGeneration uint64
	}
	err := p.db.WithContext(ctx).Table("monitor_assignments AS a").
		Select(`a.*, c.check_type AS check_type, c.timeout_seconds AS timeout_seconds,
			c.enabled AS check_enabled, c.generation AS check_generation,
			t.resource_id AS target_resource, t.address AS target_address, t.enabled AS target_enabled`).
		Joins("JOIN monitor_checks c ON c.id = a.check_id").
		Joins("JOIN monitor_targets t ON t.id = c.target_id").
		Where("a.collector_id = ? AND c.check_type = ? AND c.enabled AND t.enabled", p.opts.CollectorID, "snmp_ifmib").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("collector: load assignments: %w", err)
	}

	var out []pollTask
	for _, r := range rows {
		if !r.TargetEnabled || !r.CheckEnabled {
			continue
		}
		var dev models.Device
		if err := p.db.WithContext(ctx).First(&dev, r.TargetResource).Error; err != nil {
			p.opts.Log.Warn("collector: device missing", "device_id", r.TargetResource, "error", err)
			continue
		}
		community := strings.TrimSpace(dev.SNMPCommunity)
		if community == "" {
			continue
		}
		addr := strings.TrimSpace(r.TargetAddress)
		if addr == "" {
			addr = deviceAddress(dev)
		}
		if addr == "" {
			continue
		}
		var ifaces []models.Interface
		if err := p.db.WithContext(ctx).Where("device_id = ?", dev.ID).Find(&ifaces).Error; err != nil {
			return nil, fmt.Errorf("collector: load interfaces: %w", err)
		}
		timeout := time.Duration(r.TimeoutSeconds) * time.Second
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		out = append(out, pollTask{
			CheckID:    r.CheckID,
			TargetID:   r.ID, // unused; keep check link
			DeviceID:   dev.ID,
			Address:    addr,
			Community:  community,
			Timeout:    timeout,
			Epoch:      r.Epoch,
			Generation: r.CheckGeneration,
			Interfaces: ifaces,
		})
	}
	return out, nil
}

func deviceAddress(dev models.Device) string {
	if ip := primaryHost(dev.PrimaryIPv4); ip != "" {
		return ip
	}
	return primaryHost(dev.PrimaryIPv6)
}

func primaryHost(cidr string) string {
	ip := strings.TrimSpace(strings.Split(cidr, "/")[0])
	if ip == "" {
		return ""
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ""
	}
	if parsed.To4() == nil {
		// IPv6 literal for gosnmp / dial.
		return ip
	}
	return ip
}

func (p *Poller) pollDevice(ctx context.Context, t pollTask) ([]metrics.Sample, string, string, error) {
	start := p.opts.Now()
	pollCtx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()

	q, err := p.opts.OpenSNMP(pollCtx, t.Address, t.Community, t.Timeout)
	if err != nil {
		return selfErrorSamples(t, start, p.opts.Now()), err.Error(), "critical", err
	}
	defer q.Close()

	names, descrs, err := snmp.DiscoverNames(q)
	if err != nil {
		return selfErrorSamples(t, start, p.opts.Now()), err.Error(), "critical", err
	}

	wantNames := make([]string, 0, len(t.Interfaces))
	ifaceByName := map[string]models.Interface{}
	for _, iface := range t.Interfaces {
		name := strings.TrimSpace(iface.Name)
		if name == "" {
			continue
		}
		wantNames = append(wantNames, name)
		ifaceByName[name] = iface
	}
	matched := snmp.MatchByName(names, descrs, wantNames)

	// Persist ifIndex map keyed by Factum interface id.
	now := p.opts.Now().UTC()
	for name, idx := range matched {
		iface := ifaceByName[name]
		row := models.MonitorIfaceMap{
			DeviceID:    t.DeviceID,
			InterfaceID: iface.ID,
			IfIndex:     idx,
			IfName:      name,
			LastSeen:    &now,
		}
		if err := p.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "interface_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"device_id", "if_index", "if_name", "last_seen", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return selfErrorSamples(t, start, p.opts.Now()), err.Error(), "unknown", err
		}
	}

	indexes := make([]int, 0, len(matched))
	ifaceByIndex := map[int]models.Interface{}
	for name, idx := range matched {
		indexes = append(indexes, idx)
		ifaceByIndex[idx] = ifaceByName[name]
	}
	counters, err := snmp.PollIndexes(q, indexes)
	if err != nil {
		return selfErrorSamples(t, start, p.opts.Now()), err.Error(), "critical", err
	}

	budget := p.opts.SeriesBudget
	var samples []metrics.Sample
	dropped := 0
	collectorLabel := p.opts.CollectorID
	deviceLabel := metrics.ResourceLabel(t.DeviceID)
	for _, c := range counters {
		iface, ok := ifaceByIndex[c.IfIndex]
		if !ok {
			continue
		}
		labels := map[string]string{
			"resource_id":  metrics.ResourceLabel(iface.ID),
			"device_id":    deviceLabel,
			"collector_id": collectorLabel,
		}
		add := func(name string, val float64) {
			if budget > 0 && len(samples) >= budget {
				dropped++
				return
			}
			samples = append(samples, metrics.Sample{
				Name:      name,
				Labels:    cloneLabels(labels),
				Value:     val,
				Timestamp: now,
			})
		}
		if c.HasIn {
			add(metrics.MetricReceiveBytesTotal, float64(c.InOctets))
		}
		if c.HasOut {
			add(metrics.MetricTransmitBytesTotal, float64(c.OutOctets))
		}
		if c.HasSpeed {
			add(metrics.MetricSpeedBitsPerSecond, float64(c.SpeedMbps)*1_000_000)
		}
		if c.HasOper {
			v := 0.0
			if c.OperUp {
				v = 1
			}
			add(metrics.MetricOperUp, v)
		}
		if c.HasErrors {
			add(metrics.MetricReceiveErrorsTotal, float64(c.InErrors))
		}
	}

	elapsed := p.opts.Now().Sub(start).Seconds()
	samples = append(samples, metrics.Sample{
		Name: metrics.MetricSelfPollSeconds,
		Labels: map[string]string{
			"device_id":    deviceLabel,
			"collector_id": collectorLabel,
		},
		Value:     elapsed,
		Timestamp: now,
	})
	if dropped > 0 {
		samples = append(samples, metrics.Sample{
			Name: metrics.MetricSelfSeriesDropped,
			Labels: map[string]string{
				"device_id":    deviceLabel,
				"collector_id": collectorLabel,
			},
			Value:     float64(dropped),
			Timestamp: now,
		})
	}
	msg := fmt.Sprintf("polled %d interfaces (%d series, %d dropped)", len(counters), len(samples), dropped)
	return samples, msg, "ok", nil
}

func selfErrorSamples(t pollTask, start, end time.Time) []metrics.Sample {
	return []metrics.Sample{
		{
			Name: metrics.MetricSelfPollErrors,
			Labels: map[string]string{
				"device_id": metrics.ResourceLabel(t.DeviceID),
			},
			Value:     1,
			Timestamp: end.UTC(),
		},
		{
			Name: metrics.MetricSelfPollSeconds,
			Labels: map[string]string{
				"device_id": metrics.ResourceLabel(t.DeviceID),
			},
			Value:     end.Sub(start).Seconds(),
			Timestamp: end.UTC(),
		},
	}
}

func (p *Poller) saveState(ctx context.Context, t pollTask, state, msg string) error {
	now := p.opts.Now().UTC()
	settings, err := util.GetOrCreateSettings(p.db)
	if err != nil {
		return fmt.Errorf("collector: settings: %w", err)
	}
	site := ""
	var d models.Device
	if err := p.db.WithContext(ctx).Select("site").First(&d, t.DeviceID).Error; err == nil {
		site = d.Site
	}
	_, err = alert.ApplyObservation(ctx, p.db, alert.Observation{
		CheckID:       t.CheckID,
		CheckType:     "snmp_ifmib",
		ResourceKind:  "device",
		ResourceID:    t.DeviceID,
		PerspectiveID: p.opts.CollectorID,
		State:         state,
		Message:       msg,
		ObservedAt:    now,
		Site:          site,
	}, alert.PolicyFromSettings(settings))
	return err
}

func cloneLabels(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Loop polls on interval until ctx is cancelled.
func (p *Poller) Loop(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	if err := p.RunOnce(ctx); err != nil {
		p.opts.Log.Warn("collector initial poll", "error", err)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if err := p.RunOnce(ctx); err != nil {
				p.opts.Log.Warn("collector poll", "error", err)
			}
		}
	}
}
