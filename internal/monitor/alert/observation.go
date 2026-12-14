package alert

import (
	"context"
	"fmt"
	"time"

	"github.com/abundo/factum2/internal/monitor/sla"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// Observation is one check result to fold into soft/hard state.
type Observation struct {
	CheckID       uint
	CheckType     string
	ResourceKind  string
	ResourceID    uint
	PerspectiveID string
	State         string // soft observation (ok/warning/critical/unknown/stale)
	Message       string
	ObservedAt    time.Time
	Site          string
	// ForceHard sets soft and hard immediately (used for collector-lost stale).
	ForceHard bool
}

// Result summarizes ApplyObservation.
type Result struct {
	SoftState     string
	HardState     string
	HardChanged   bool
	PreviousHard  string
	Attempt       int
	IncidentID    uint
	IncidentAction string // open|resolve|update|"" 
}

// Policy controls soft→hard hysteresis.
type Policy struct {
	HardAfter   int // consecutive non-OK to promote PROBLEM (default 3)
	OKHardAfter int // consecutive OK to promote recovery (default 1)
	AlertsOn    bool
	NotifyOn    bool
	Settings    *models.Settings
}

// PolicyFromSettings builds hysteresis + flag policy from Settings.
func PolicyFromSettings(s *models.Settings) Policy {
	p := Policy{HardAfter: 3, OKHardAfter: 1, Settings: s}
	if s == nil {
		return p
	}
	if s.AlertHardAfter > 0 {
		p.HardAfter = s.AlertHardAfter
	}
	if s.AlertOKHardAfter > 0 {
		p.OKHardAfter = s.AlertOKHardAfter
	}
	p.AlertsOn = s.NativeAlertsEnabled != nil && *s.NativeAlertsEnabled
	p.NotifyOn = s.NativeNotificationsEnabled != nil && *s.NativeNotificationsEnabled
	// Without the alert engine, keep soft==hard on every observation so M3/M4
	// check status stays immediate; hysteresis applies only when alerts are on.
	if !p.AlertsOn {
		p.HardAfter = 1
		p.OKHardAfter = 1
	}
	return p
}

// ApplyObservation updates soft/hard check state with hysteresis and, when
// alerts are enabled, opens/resolves incidents and enqueues outbox rows.
// STALE never opens a down incident or PROBLEM notification.
func ApplyObservation(ctx context.Context, db *gorm.DB, obs Observation, policy Policy) (Result, error) {
	if obs.PerspectiveID == "" {
		obs.PerspectiveID = "local"
	}
	if obs.ResourceKind == "" {
		obs.ResourceKind = "device"
	}
	if obs.ObservedAt.IsZero() {
		obs.ObservedAt = time.Now().UTC()
	} else {
		obs.ObservedAt = obs.ObservedAt.UTC()
	}
	if obs.State == "" {
		obs.State = "unknown"
	}

	var out Result
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.MonitorCheckState
		err := tx.Where("check_id = ? AND perspective_id = ?", obs.CheckID, obs.PerspectiveID).
			First(&row).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return fmt.Errorf("alert: load check state: %w", err)
		}
		created := err == gorm.ErrRecordNotFound
		if created {
			row = models.MonitorCheckState{
				CheckID:       obs.CheckID,
				PerspectiveID: obs.PerspectiveID,
				State:         "unknown",
				HardState:     "unknown",
			}
		}

		prevHard := row.HardState
		soft := obs.State
		hard := row.HardState
		attempt := row.Attempt

		if obs.ForceHard {
			// Immediate hard (e.g. collector-lost stale): never notify-as-down.
			hard = soft
			attempt = 0
		} else if soft == hard {
			attempt = 0
		} else {
			// Soft differs from hard: count consecutive soft in the new state.
			if soft == row.State && attempt > 0 {
				attempt++
			} else {
				attempt = 1
			}
			need := policy.HardAfter
			if soft == "ok" {
				need = policy.OKHardAfter
			}
			if soft == "stale" {
				// Soft stale without ForceHard still promotes, but incidents
				// treat stale as non-problem (see onHardChange).
				need = 1
			}
			if need < 1 {
				need = 1
			}
			if attempt >= need {
				hard = soft
				attempt = 0
			}
		}

		row.State = soft
		row.HardState = hard
		row.Attempt = attempt
		row.Message = obs.Message
		row.LastObserved = &obs.ObservedAt
		row.LastSeq++

		if created {
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("alert: create check state: %w", err)
			}
		} else {
			if err := tx.Model(&row).Updates(map[string]any{
				"state":         row.State,
				"hard_state":    row.HardState,
				"attempt":       row.Attempt,
				"message":       row.Message,
				"last_observed": row.LastObserved,
				"last_seq":      row.LastSeq,
				"updated_at":    time.Now().UTC(),
			}).Error; err != nil {
				return fmt.Errorf("alert: update check state: %w", err)
			}
		}

		out.SoftState = soft
		out.HardState = hard
		out.PreviousHard = prevHard
		out.Attempt = attempt
		out.HardChanged = hard != prevHard

		if out.HardChanged || created {
			// Durable hard-state intervals for SLA (M6), independent of alert flag.
			if err := sla.RecordChange(ctx, tx, obs.CheckID, obs.PerspectiveID, obs.ResourceKind, obs.ResourceID, hard, obs.ObservedAt); err != nil {
				return err
			}
		}

		if !out.HardChanged || !policy.AlertsOn {
			return nil
		}
		ir, err := onHardChange(ctx, tx, obs, prevHard, hard, policy)
		if err != nil {
			return err
		}
		out.IncidentID = ir.IncidentID
		out.IncidentAction = ir.Action
		return nil
	})
	return out, err
}

// MarkPerspectiveStale sets soft+hard to stale for all checks of a perspective
// without opening CRITICAL incidents or enqueueing PROBLEM notifications.
func MarkPerspectiveStale(ctx context.Context, db *gorm.DB, perspectiveID, message string, now time.Time) (int, error) {
	if perspectiveID == "" {
		return 0, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if message == "" {
		message = "collector lost or lease expired; state marked stale (not down)"
	}

	var rows []models.MonitorCheckState
	if err := db.WithContext(ctx).
		Where("perspective_id = ? AND hard_state <> ?", perspectiveID, "stale").
		Find(&rows).Error; err != nil {
		return 0, fmt.Errorf("alert: list perspective states: %w", err)
	}

	n := 0
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.MonitorCheckState{}).
			Where("perspective_id = ? AND state <> ?", perspectiveID, "stale").
			Updates(map[string]any{
				"state":      "stale",
				"hard_state": "stale",
				"attempt":    0,
				"message":    message,
				"updated_at": now,
			})
		if res.Error != nil {
			return fmt.Errorf("alert: mark perspective stale: %w", res.Error)
		}
		n = int(res.RowsAffected)
		for _, row := range rows {
			// Resolve resource from check when possible; zero IDs still record the check interval.
			var check models.MonitorCheck
			rk, rid := "device", uint(0)
			if err := tx.Take(&check, row.CheckID).Error; err == nil {
				var tgt models.MonitorTarget
				if err := tx.Take(&tgt, check.TargetID).Error; err == nil {
					rk, rid = tgt.ResourceKind, tgt.ResourceID
				}
			}
			if err := sla.RecordChange(ctx, tx, row.CheckID, perspectiveID, rk, rid, "stale", now); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}
