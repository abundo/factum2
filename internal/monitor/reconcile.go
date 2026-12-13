// Package monitor owns inventory reconciliation into monitor_* tables and
// the factum2-monitor process loop (embedded collector for small sites).
package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/collector"
	"github.com/abundo/factum2/internal/metrics/vm"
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

		asgn := models.MonitorAssignment{
			CheckID:          check.ID,
			CollectorID:      localCollectorID,
			Epoch:            1,
			ConfigGeneration: check.Generation,
		}
		if err := db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "check_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"collector_id", "config_generation", "updated_at"}),
		}).Create(&asgn).Error; err != nil {
			return n, fmt.Errorf("monitor: upsert assignment check %d: %w", check.ID, err)
		}
		n++
	}
	return n, nil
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
	DB           *gorm.DB
	CollectorID  string
	PollInterval time.Duration
	ReconcileEvery time.Duration
	Log          *slog.Logger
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

	// Refresh settings (flag / URL / budget) on reconcile.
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
	}

	// First poll if enabled.
	if settings.NativeMonitorEnabled != nil && *settings.NativeMonitorEnabled {
		if err := poller.RunOnce(ctx); err != nil {
			p.Log.Warn("monitor initial poll", "error", err)
		}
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
