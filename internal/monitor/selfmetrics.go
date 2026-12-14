package monitor

import (
	"context"
	"fmt"
	"time"

	"github.com/abundo/factum2/internal/metrics/selfserve"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// SnapshotDB returns gauges for stale checks, collectors, outbox backlog,
// and series-budget drops visible from recent poll self-metrics in Postgres
// state (not VM). Used by factum2-monitor /metrics.
func SnapshotDB(ctx context.Context, db *gorm.DB) []selfserve.Sample {
	var out []selfserve.Sample
	var stale int64
	_ = db.WithContext(ctx).Model(&models.MonitorCheckState{}).
		Where("state = ? OR hard_state = ?", "stale", "stale").
		Count(&stale).Error
	out = append(out, selfserve.Sample{
		Name:  "factum_monitor_stale_checks",
		Help:  "Check states currently marked stale",
		Type:  "gauge",
		Value: float64(stale),
	})

	var collectors int64
	_ = db.WithContext(ctx).Model(&models.MonitorCollector{}).Count(&collectors).Error
	out = append(out, selfserve.Sample{
		Name:  "factum_monitor_collectors",
		Help:  "Registered collector perspectives",
		Type:  "gauge",
		Value: float64(collectors),
	})

	cutoff := time.Now().UTC().Add(-3 * time.Minute)
	var silent int64
	_ = db.WithContext(ctx).Model(&models.MonitorCollector{}).
		Where("last_seen IS NULL OR last_seen < ?", cutoff).
		Count(&silent).Error
	out = append(out, selfserve.Sample{
		Name:  "factum_monitor_collectors_silent",
		Help:  "Collectors with last_seen older than 3m (or never)",
		Type:  "gauge",
		Value: float64(silent),
	})

	var pending, dead int64
	_ = db.WithContext(ctx).Model(&models.MonitorOutbox{}).
		Where("status = ?", models.OutboxPending).Count(&pending).Error
	_ = db.WithContext(ctx).Model(&models.MonitorOutbox{}).
		Where("status = ?", models.OutboxDead).Count(&dead).Error
	out = append(out,
		selfserve.Sample{
			Name:  "factum_monitor_outbox_pending",
			Help:  "Notification outbox rows pending delivery",
			Type:  "gauge",
			Value: float64(pending),
		},
		selfserve.Sample{
			Name:  "factum_monitor_outbox_dead",
			Help:  "Notification outbox dead-letter rows",
			Type:  "gauge",
			Value: float64(dead),
		},
	)

	var openIncidents int64
	_ = db.WithContext(ctx).Model(&models.MonitorIncident{}).
		Where("status IN ?", []string{models.IncidentOpen, models.IncidentAcked}).
		Count(&openIncidents).Error
	out = append(out, selfserve.Sample{
		Name:  "factum_monitor_incidents_open",
		Help:  "Open or acked incidents",
		Type:  "gauge",
		Value: float64(openIncidents),
	})

	var budget int
	var settings models.Settings
	if err := db.WithContext(ctx).First(&settings).Error; err == nil {
		budget = settings.NativeMonitorSeriesBudget
	}
	if budget <= 0 {
		budget = 500
	}
	out = append(out, selfserve.Sample{
		Name:  "factum_monitor_series_budget",
		Help:  "Configured per-device IF-MIB series budget (Settings)",
		Type:  "gauge",
		Value: float64(budget),
	})
	return out
}

// ReadyCheck returns an error when the monitor should not be considered ready.
func ReadyCheck(ctx context.Context, db *gorm.DB, requireNative bool) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("db handle: %w", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return fmt.Errorf("db ping: %w", err)
	}
	if !requireNative {
		return nil
	}
	var s models.Settings
	if err := db.WithContext(ctx).First(&s).Error; err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	if s.NativeMonitorEnabled == nil || !*s.NativeMonitorEnabled {
		return fmt.Errorf("native_monitor_enabled is off")
	}
	if s.VictoriaMetricsURL == "" {
		return fmt.Errorf("victoria_metrics_url is empty")
	}
	return nil
}
