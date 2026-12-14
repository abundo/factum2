package active

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/abundo/factum2/internal/metrics"
	"github.com/abundo/factum2/internal/monitor/alert"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Writer accepts metric samples (optional; nil skips VM write).
type Writer interface {
	WriteImport(ctx context.Context, samples []metrics.Sample) error
}

// RunnerOptions configure the active-check poller.
type RunnerOptions struct {
	CollectorID string
	Concurrency int
	PluginDirs  string
	LeaseFor    time.Duration
	// Version is recorded on monitor_collectors.version (build stamp).
	Version string
	// Protocol is the collector protocol major (monitor.ProtocolVersion).
	Protocol int
	Deps     Deps
	Now      func() time.Time
	Log      *slog.Logger
}

// Runner executes assigned active checks and persists per-perspective state.
type Runner struct {
	db     *gorm.DB
	writer Writer
	opts   RunnerOptions
}

// NewRunner builds an active-check Runner.
func NewRunner(db *gorm.DB, writer Writer, opts RunnerOptions) *Runner {
	if opts.CollectorID == "" {
		opts.CollectorID = "local"
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 8
	}
	if opts.LeaseFor <= 0 {
		opts.LeaseFor = 3 * time.Minute
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	opts.Deps.Allow = ParseAllowlist(opts.PluginDirs)
	return &Runner{db: db, writer: writer, opts: opts}
}

type activeTask struct {
	CheckID    uint
	CheckType  string
	Config     string
	Timeout    time.Duration
	Epoch      uint64
	Generation uint64
	ResourceID uint
	Address    string
}

// Heartbeat upserts monitor_collectors.last_seen and renews leases for this collector.
func (r *Runner) Heartbeat(ctx context.Context) error {
	now := r.opts.Now().UTC()
	leaseUntil := now.Add(r.opts.LeaseFor)
	caps := "icmp,tcp,http,dns,plugin"
	if r.opts.Protocol > 0 {
		caps = fmt.Sprintf("%s;protocol=%d", caps, r.opts.Protocol)
	}
	row := models.MonitorCollector{
		CollectorID:       r.opts.CollectorID,
		Capabilities:      caps,
		LastSeen:          &now,
		Version:           r.opts.Version,
		DesiredGeneration: 1,
	}
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "collector_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"capabilities", "last_seen", "version", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return fmt.Errorf("active: heartbeat collector: %w", err)
	}
	if err := r.db.WithContext(ctx).Model(&models.MonitorAssignment{}).
		Where("collector_id = ?", r.opts.CollectorID).
		Updates(map[string]any{"lease_until": leaseUntil, "updated_at": now}).Error; err != nil {
		return fmt.Errorf("active: renew leases: %w", err)
	}
	return nil
}

// RunOnce loads this collector's active assignments and executes them.
func (r *Runner) RunOnce(ctx context.Context) error {
	if err := r.Heartbeat(ctx); err != nil {
		return err
	}
	tasks, err := r.loadTasks(ctx)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}

	type outcome struct {
		task   activeTask
		result Result
	}
	sem := make(chan struct{}, r.opts.Concurrency)
	var wg sync.WaitGroup
	out := make(chan outcome, len(tasks))

	for _, t := range tasks {
		t := t
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-ctx.Done():
				out <- outcome{task: t, result: Result{State: StateUnknown, Message: ctx.Err().Error(), ObservedAt: r.opts.Now().UTC(), ExitCode: 3}}
				return
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()
			timeout := t.Timeout
			if timeout <= 0 {
				timeout = 10 * time.Second
			}
			cctx, cancel := context.WithTimeout(ctx, timeout)
			res := Run(cctx, t.CheckType, t.Config, r.opts.Deps)
			cancel()
			if res.ObservedAt.IsZero() {
				res.ObservedAt = r.opts.Now().UTC()
			}
			out <- outcome{task: t, result: res}
		}()
	}
	wg.Wait()
	close(out)

	var samples []metrics.Sample
	var firstErr error
	for o := range out {
		if err := r.saveState(ctx, o.task, o.result); err != nil && firstErr == nil {
			firstErr = err
		}
		samples = append(samples, probeSamples(o.task, o.result, r.opts.CollectorID)...)
		if o.result.State == StateUnknown || o.result.State == StateCritical {
			r.opts.Log.Debug("active check",
				"check_id", o.task.CheckID,
				"type", o.task.CheckType,
				"state", o.result.State,
				"message", o.result.Message)
		}
	}
	if r.writer != nil && len(samples) > 0 {
		if err := r.writer.WriteImport(ctx, samples); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("active: write samples: %w", err)
		}
	}
	return firstErr
}

func (r *Runner) loadTasks(ctx context.Context) ([]activeTask, error) {
	var rows []struct {
		CheckID         uint
		Epoch           uint64
		CheckType       string
		TimeoutSeconds  int
		Config          string
		CheckGeneration uint64
		TargetResource  uint
		TargetAddress   string
		CheckEnabled    bool
		TargetEnabled   bool
	}
	err := r.db.WithContext(ctx).Table("monitor_assignments AS a").
		Select(`a.check_id AS check_id, a.epoch AS epoch,
			c.check_type AS check_type, c.timeout_seconds AS timeout_seconds, c.config AS config,
			c.enabled AS check_enabled, c.generation AS check_generation,
			t.resource_id AS target_resource, t.address AS target_address, t.enabled AS target_enabled`).
		Joins("JOIN monitor_checks c ON c.id = a.check_id").
		Joins("JOIN monitor_targets t ON t.id = c.target_id").
		Where("a.collector_id = ? AND c.enabled AND t.enabled AND c.check_type IN ?",
			r.opts.CollectorID, ActiveTypes).
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("active: load assignments: %w", err)
	}
	var out []activeTask
	for _, row := range rows {
		if !row.CheckEnabled || !row.TargetEnabled {
			continue
		}
		timeout := time.Duration(row.TimeoutSeconds) * time.Second
		cfg := row.Config
		if cfg == "" {
			cfg = "{}"
		}
		out = append(out, activeTask{
			CheckID:    row.CheckID,
			CheckType:  row.CheckType,
			Config:     cfg,
			Timeout:    timeout,
			Epoch:      row.Epoch,
			Generation: row.CheckGeneration,
			ResourceID: row.TargetResource,
			Address:    row.TargetAddress,
		})
	}
	return out, nil
}

func (r *Runner) saveState(ctx context.Context, t activeTask, res Result) error {
	now := res.ObservedAt
	if now.IsZero() {
		now = r.opts.Now().UTC()
	}
	msg := res.Message
	if res.Perfdata != "" {
		msg = msg + " | " + res.Perfdata
	}
	settings, err := util.GetOrCreateSettings(r.db)
	if err != nil {
		return fmt.Errorf("active: settings: %w", err)
	}
	site := ""
	if t.ResourceID != 0 {
		var d models.Device
		if err := r.db.WithContext(ctx).Select("site").First(&d, t.ResourceID).Error; err == nil {
			site = d.Site
		}
	}
	_, err = alert.ApplyObservation(ctx, r.db, alert.Observation{
		CheckID:       t.CheckID,
		CheckType:     t.CheckType,
		ResourceKind:  "device",
		ResourceID:    t.ResourceID,
		PerspectiveID: r.opts.CollectorID,
		State:         res.State,
		Message:       msg,
		ObservedAt:    now,
		Site:          site,
	}, alert.PolicyFromSettings(settings))
	return err
}

func probeSamples(t activeTask, res Result, collectorID string) []metrics.Sample {
	labels := map[string]string{
		"collector_id":   collectorID,
		"perspective_id": collectorID,
		"check_type":     t.CheckType,
		"check_id":       metrics.ResourceLabel(t.CheckID),
	}
	if t.ResourceID != 0 {
		labels["resource_id"] = metrics.ResourceLabel(t.ResourceID)
		labels["device_id"] = metrics.ResourceLabel(t.ResourceID)
	}
	ts := res.ObservedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	ok := 0.0
	if res.State == StateOK {
		ok = 1
	}
	return []metrics.Sample{
		{
			Name:      metrics.MetricProbeDurationSeconds,
			Labels:    cloneLabels(labels),
			Value:     res.Duration.Seconds(),
			Timestamp: ts,
		},
		{
			Name:      metrics.MetricProbeOK,
			Labels:    cloneLabels(labels),
			Value:     ok,
			Timestamp: ts,
		},
	}
}

func cloneLabels(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// MarkStaleForLostCollectors sets check states to stale (not critical) when
// the owning collector's last_seen is older than staleAfter. Lease expiry
// alone without a lost heartbeat is handled the same way.
func MarkStaleForLostCollectors(ctx context.Context, db *gorm.DB, staleAfter time.Duration, now time.Time) (int, error) {
	if staleAfter <= 0 {
		staleAfter = 3 * time.Minute
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	cutoff := now.Add(-staleAfter)

	var lost []models.MonitorCollector
	if err := db.WithContext(ctx).
		Where("last_seen IS NOT NULL AND last_seen < ?", cutoff).
		Find(&lost).Error; err != nil {
		return 0, fmt.Errorf("active: list lost collectors: %w", err)
	}
	// Also treat collectors with never-seen but expired leases.
	var expiredAsgn []models.MonitorAssignment
	if err := db.WithContext(ctx).
		Where("lease_until IS NOT NULL AND lease_until < ?", now).
		Find(&expiredAsgn).Error; err != nil {
		return 0, fmt.Errorf("active: list expired leases: %w", err)
	}

	perspectives := map[string]struct{}{}
	for _, c := range lost {
		perspectives[c.CollectorID] = struct{}{}
	}
	for _, a := range expiredAsgn {
		// Only mark stale if collector is also missing/old; lease expiry
		// during a brief blip should not false-down. Prefer heartbeat age.
		var col models.MonitorCollector
		err := db.WithContext(ctx).Where("collector_id = ?", a.CollectorID).First(&col).Error
		if err == gorm.ErrRecordNotFound {
			perspectives[a.CollectorID] = struct{}{}
			continue
		}
		if err != nil {
			return 0, err
		}
		if col.LastSeen == nil || col.LastSeen.Before(cutoff) {
			perspectives[a.CollectorID] = struct{}{}
		}
	}

	n := 0
	msg := "collector lost or lease expired; state marked stale (not down)"
	for pid := range perspectives {
		// Force hard stale without PROBLEM notifications (stale ≠ down).
		c, err := alert.MarkPerspectiveStale(ctx, db, pid, msg, now)
		if err != nil {
			return n, fmt.Errorf("active: mark stale %s: %w", pid, err)
		}
		n += c
	}
	return n, nil
}
