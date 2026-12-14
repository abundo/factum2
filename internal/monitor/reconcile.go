// Package monitor owns inventory reconciliation into monitor_* tables and
// the factum2-monitor process loop (embedded collector for small sites).
package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/collector"
	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/internal/metrics/vm"
	"github.com/abundo/factum2/internal/monitor/alert"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const localCollectorID = "local"

// ReconcileTargets upserts SNMP targets/checks/assignments for devices that
// have a community and a management address. Scoped to CfMonitorGrafana when
// that flag is set on any device; otherwise any device with SNMP community.
func ReconcileTargets(ctx context.Context, db *gorm.DB) (int, error) {
	var devices []models.Device
	if err := db.WithContext(ctx).
		Where("snmp_community <> '' AND snmp_community IS NOT NULL").
		Find(&devices).Error; err != nil {
		return 0, fmt.Errorf("monitor: list devices: %w", err)
	}

	// Prefer the Grafana/Prometheus cohort as the lab native cohort.
	var scoped []models.Device
	for _, d := range devices {
		if d.CfMonitorGrafana {
			scoped = append(scoped, d)
		}
	}
	if len(scoped) > 0 {
		devices = scoped
	}

	n := 0
	for _, d := range devices {
		addr := deviceAddress(d)
		if addr == "" {
			continue
		}
		target := models.MonitorTarget{
			ResourceKind:  "device",
			ResourceID:    d.ID,
			Protocol:      "snmp",
			Address:       addr,
			CredentialRef: "device.snmp_community",
			Enabled:       true,
		}
		if err := db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "resource_kind"}, {Name: "resource_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"address", "protocol", "credential_ref", "enabled", "updated_at"}),
		}).Create(&target).Error; err != nil {
			return n, fmt.Errorf("monitor: upsert target device %d: %w", d.ID, err)
		}
		// Reload id after upsert.
		if target.ID == 0 {
			if err := db.WithContext(ctx).
				Where("resource_kind = ? AND resource_id = ?", "device", d.ID).
				First(&target).Error; err != nil {
				return n, fmt.Errorf("monitor: load target device %d: %w", d.ID, err)
			}
		}

		var check models.MonitorCheck
		err := db.WithContext(ctx).
			Where("target_id = ? AND check_type = ?", target.ID, "snmp_ifmib").
			First(&check).Error
		if err == gorm.ErrRecordNotFound {
			check = models.MonitorCheck{
				TargetID:        target.ID,
				CheckType:       "snmp_ifmib",
				IntervalSeconds: 60,
				TimeoutSeconds:  10,
				Config:          "{}",
				Generation:      1,
				Enabled:         true,
			}
			if err := db.WithContext(ctx).Create(&check).Error; err != nil {
				return n, fmt.Errorf("monitor: create check device %d: %w", d.ID, err)
			}
		} else if err != nil {
			return n, fmt.Errorf("monitor: load check device %d: %w", d.ID, err)
		} else if !check.Enabled {
			if err := db.WithContext(ctx).Model(&check).Update("enabled", true).Error; err != nil {
				return n, err
			}
		}

		if err := upsertAssignment(ctx, db, check.ID, localCollectorID, check.Generation); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// ReconcileActiveOpts controls active-check inventory upserts.
type ReconcileActiveOpts struct {
	// CollectorIDs receive independent assignments (perspectives). Default ["local"].
	CollectorIDs []string
	// EnsureICMP adds an icmp check per device when missing.
	EnsureICMP bool
	// EnsureTCPPort, when >0, adds a tcp check to that port.
	EnsureTCPPort int
}

// ReconcileActiveChecks upserts ICMP (and optional TCP) checks for the same
// device cohort as SNMP, assigned to each configured collector perspective.
func ReconcileActiveChecks(ctx context.Context, db *gorm.DB, opts ReconcileActiveOpts) (int, error) {
	collectors := opts.CollectorIDs
	if len(collectors) == 0 {
		collectors = []string{localCollectorID}
	}
	if !opts.EnsureICMP && opts.EnsureTCPPort <= 0 {
		opts.EnsureICMP = true
	}

	var devices []models.Device
	if err := db.WithContext(ctx).
		Where("snmp_community <> '' AND snmp_community IS NOT NULL").
		Find(&devices).Error; err != nil {
		return 0, fmt.Errorf("monitor: list devices for active checks: %w", err)
	}
	var scoped []models.Device
	for _, d := range devices {
		if d.CfMonitorGrafana {
			scoped = append(scoped, d)
		}
	}
	if len(scoped) > 0 {
		devices = scoped
	}

	n := 0
	for _, d := range devices {
		addr := deviceAddress(d)
		if addr == "" {
			continue
		}
		var target models.MonitorTarget
		err := db.WithContext(ctx).
			Where("resource_kind = ? AND resource_id = ?", "device", d.ID).
			First(&target).Error
		if err == gorm.ErrRecordNotFound {
			target = models.MonitorTarget{
				ResourceKind:  "device",
				ResourceID:    d.ID,
				Protocol:      "active",
				Address:       addr,
				CredentialRef: "",
				Enabled:       true,
			}
			if err := db.WithContext(ctx).Create(&target).Error; err != nil {
				return n, fmt.Errorf("monitor: create active target device %d: %w", d.ID, err)
			}
		} else if err != nil {
			return n, err
		} else if target.Address != addr {
			if err := db.WithContext(ctx).Model(&target).Update("address", addr).Error; err != nil {
				return n, err
			}
		}

		if opts.EnsureICMP {
			cfg, _ := json.Marshal(map[string]any{"host": addr, "count": 3})
			check, err := ensureCheck(ctx, db, target.ID, active.TypeICMP, string(cfg), 60, 10)
			if err != nil {
				return n, err
			}
			for _, cid := range collectors {
				if err := upsertAssignment(ctx, db, check.ID, cid, check.Generation); err != nil {
					return n, err
				}
			}
			n++
		}
		if opts.EnsureTCPPort > 0 {
			cfg, _ := json.Marshal(map[string]any{"host": addr, "port": opts.EnsureTCPPort})
			check, err := ensureCheck(ctx, db, target.ID, active.TypeTCP, string(cfg), 60, 5)
			if err != nil {
				return n, err
			}
			for _, cid := range collectors {
				if err := upsertAssignment(ctx, db, check.ID, cid, check.Generation); err != nil {
					return n, err
				}
			}
			n++
		}
	}
	return n, nil
}

func ensureCheck(ctx context.Context, db *gorm.DB, targetID uint, checkType, config string, interval, timeout int) (models.MonitorCheck, error) {
	var check models.MonitorCheck
	err := db.WithContext(ctx).
		Where("target_id = ? AND check_type = ?", targetID, checkType).
		First(&check).Error
	if err == gorm.ErrRecordNotFound {
		check = models.MonitorCheck{
			TargetID:        targetID,
			CheckType:       checkType,
			IntervalSeconds: interval,
			TimeoutSeconds:  timeout,
			Config:          config,
			Generation:      1,
			Enabled:         true,
		}
		if err := db.WithContext(ctx).Create(&check).Error; err != nil {
			return check, fmt.Errorf("monitor: create %s check: %w", checkType, err)
		}
		return check, nil
	}
	if err != nil {
		return check, err
	}
	updates := map[string]any{}
	if !check.Enabled {
		updates["enabled"] = true
	}
	if config != "" && check.Config != config {
		updates["config"] = config
	}
	if len(updates) > 0 {
		if err := db.WithContext(ctx).Model(&check).Updates(updates).Error; err != nil {
			return check, err
		}
	}
	return check, nil
}

func upsertAssignment(ctx context.Context, db *gorm.DB, checkID uint, collectorID string, generation uint64) error {
	if collectorID == "" {
		collectorID = localCollectorID
	}
	asgn := models.MonitorAssignment{
		CheckID:          checkID,
		CollectorID:      collectorID,
		Epoch:            1,
		ConfigGeneration: generation,
	}
	if err := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "check_id"}, {Name: "collector_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"config_generation", "updated_at"}),
	}).Create(&asgn).Error; err != nil {
		return fmt.Errorf("monitor: upsert assignment check %d collector %s: %w", checkID, collectorID, err)
	}
	return nil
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
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}

// RunParams configures factum2-monitor start.
type RunParams struct {
	DB             *gorm.DB
	CollectorID    string
	PollInterval   time.Duration
	ReconcileEvery time.Duration
	Log            *slog.Logger
}

// Run reconciles targets periodically and embeds the local collector loop.
// Feature flag and VM URL are read from Settings on each reconcile.
func Run(ctx context.Context, p RunParams) error {
	if p.Log == nil {
		p.Log = slog.Default()
	}
	if p.CollectorID == "" {
		p.CollectorID = localCollectorID
	}
	if p.PollInterval <= 0 {
		p.PollInterval = 60 * time.Second
	}
	if p.ReconcileEvery <= 0 {
		p.ReconcileEvery = 5 * time.Minute
	}

	settings, err := util.GetOrCreateSettings(p.DB)
	if err != nil {
		return err
	}
	if settings.NativeMonitorEnabled == nil || !*settings.NativeMonitorEnabled {
		p.Log.Info("native monitor feature flag is off; idle until enabled (Settings.native_monitor_enabled)")
	}

	doReconcile := func() {
		n, err := ReconcileTargets(ctx, p.DB)
		if err != nil {
			p.Log.Error("monitor reconcile", "error", err)
			return
		}
		p.Log.Info("monitor reconcile complete", "targets", n)
		s, err := util.GetOrCreateSettings(p.DB)
		if err != nil {
			p.Log.Error("load settings", "error", err)
			return
		}
		if s.ActiveChecksEnabled != nil && *s.ActiveChecksEnabled {
			an, err := ReconcileActiveChecks(ctx, p.DB, ReconcileActiveOpts{
				CollectorIDs: []string{p.CollectorID},
				EnsureICMP:   true,
			})
			if err != nil {
				p.Log.Error("monitor active reconcile", "error", err)
				return
			}
			p.Log.Info("monitor active reconcile complete", "checks", an)
		}
	}
	doReconcile()

	var writer collector.Writer
	budget := settings.NativeMonitorSeriesBudget
	if budget <= 0 {
		budget = 500
	}
	if settings.VictoriaMetricsURL != "" {
		writer = vm.New(settings.VictoriaMetricsURL)
	} else {
		p.Log.Warn("victoria_metrics_url is empty; polls will not persist samples")
	}

	poller := collector.NewPoller(p.DB, writer, collector.Options{
		CollectorID:  p.CollectorID,
		SeriesBudget: budget,
		Log:          p.Log,
	})

	reconcileTick := time.NewTicker(p.ReconcileEvery)
	defer reconcileTick.Stop()
	pollTick := time.NewTicker(p.PollInterval)
	defer pollTick.Stop()

	newActiveRunner := func(s *models.Settings) *active.Runner {
		return active.NewRunner(p.DB, writer, active.RunnerOptions{
			CollectorID: p.CollectorID,
			PluginDirs:  s.ActiveCheckPluginDirs,
			Version:     buildinfo.Version,
			Protocol:    ProtocolVersion,
			Log:         p.Log,
		})
	}

	runActive := func(s *models.Settings) {
		ar := newActiveRunner(s)
		// Heartbeat always so embedded SNMP-only sites renew leases.
		if err := ar.Heartbeat(ctx); err != nil {
			p.Log.Warn("monitor heartbeat", "error", err)
		}
		if s.ActiveChecksEnabled == nil || !*s.ActiveChecksEnabled {
			return
		}
		staleAfter := time.Duration(s.ActiveCheckStaleAfterSeconds) * time.Second
		if staleAfter <= 0 {
			staleAfter = 180 * time.Second
		}
		if n, err := active.MarkStaleForLostCollectors(ctx, p.DB, staleAfter, time.Now()); err != nil {
			p.Log.Warn("mark stale collectors", "error", err)
		} else if n > 0 {
			p.Log.Info("marked check states stale after collector loss", "rows", n)
		}
		if err := ar.RunOnce(ctx); err != nil {
			p.Log.Warn("monitor active checks", "error", err)
		}
	}

	runOutbox := func(s *models.Settings) {
		if s.NativeNotificationsEnabled == nil || !*s.NativeNotificationsEnabled {
			return
		}
		sent, failed, dead, err := alert.ClaimAndDeliver(ctx, p.DB, s, p.CollectorID, 32, nil, time.Now().UTC(), p.Log)
		if err != nil {
			p.Log.Warn("monitor outbox", "error", err)
			return
		}
		if sent > 0 || failed > 0 || dead > 0 {
			p.Log.Info("monitor outbox", "sent", sent, "failed", failed, "dead", dead)
		}
	}

	// Refresh settings (flag / URL / budget) on poll tick.
	refresh := func() {
		s, err := util.GetOrCreateSettings(p.DB)
		if err != nil {
			p.Log.Error("load settings", "error", err)
			return
		}
		if s.NativeMonitorEnabled == nil || !*s.NativeMonitorEnabled {
			p.Log.Debug("native monitor disabled; skipping poll")
			return
		}
		if s.VictoriaMetricsURL != "" {
			writer = vm.New(s.VictoriaMetricsURL)
			poller = collector.NewPoller(p.DB, writer, collector.Options{
				CollectorID:  p.CollectorID,
				SeriesBudget: max(s.NativeMonitorSeriesBudget, 1),
				Log:          p.Log,
			})
		}
		if err := poller.RunOnce(ctx); err != nil {
			p.Log.Warn("monitor poll", "error", err)
		}
		runActive(s)
		runOutbox(s)
	}

	// First poll if enabled.
	if settings.NativeMonitorEnabled != nil && *settings.NativeMonitorEnabled {
		if err := poller.RunOnce(ctx); err != nil {
			p.Log.Warn("monitor initial poll", "error", err)
		}
		runActive(settings)
		runOutbox(settings)
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-reconcileTick.C:
			doReconcile()
		case <-pollTick.C:
			refresh()
		}
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
