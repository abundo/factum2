package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type hardChangeResult struct {
	IncidentID uint
	Action     string
}

func onHardChange(ctx context.Context, tx *gorm.DB, obs Observation, prevHard, hard string, policy Policy) (hardChangeResult, error) {
	fp := Fingerprint(obs.CheckID, obs.CheckType, obs.ResourceKind, obs.ResourceID, obs.PerspectiveID)
	now := obs.ObservedAt

	// Stale / unknown are not PROBLEM. Recovery from critical/warning to ok
	// resolves. Transition into stale does not open a down incident.
	problem := hard == "critical" || hard == "warning"
	ok := hard == "ok"

	var active models.MonitorIncident
	err := tx.Where("fingerprint = ? AND status IN ?", fp, []string{models.IncidentOpen, models.IncidentAcked}).
		First(&active).Error
	hasActive := err == nil
	if err != nil && err != gorm.ErrRecordNotFound {
		return hardChangeResult{}, fmt.Errorf("alert: load active incident: %w", err)
	}

	owner := ResolveNotificationOwner(policy.Settings, obs.Site, nil)

	switch {
	case problem && !hasActive:
		inc := models.MonitorIncident{
			Fingerprint:       fp,
			CheckID:           obs.CheckID,
			CheckType:         obs.CheckType,
			ResourceKind:      obs.ResourceKind,
			ResourceID:        obs.ResourceID,
			PerspectiveID:     obs.PerspectiveID,
			Severity:          hard,
			Status:            models.IncidentOpen,
			OpenedAt:          now,
			LastSeen:          &now,
			Message:           obs.Message,
			Site:              obs.Site,
			NotificationOwner: owner,
		}
		if err := tx.Create(&inc).Error; err != nil {
			return hardChangeResult{}, fmt.Errorf("alert: open incident: %w", err)
		}
		if err := appendEvent(tx, inc.ID, now, "system", "open",
			fmt.Sprintf("hard %s → %s: %s", prevHard, hard, obs.Message)); err != nil {
			return hardChangeResult{}, err
		}
		if err := maybeEnqueue(ctx, tx, policy, inc, models.OutboxEventProblem, now); err != nil {
			return hardChangeResult{}, err
		}
		return hardChangeResult{IncidentID: inc.ID, Action: "open"}, nil

	case problem && hasActive:
		updates := map[string]any{
			"severity":  hard,
			"message":   obs.Message,
			"last_seen": now,
			"updated_at": time.Now().UTC(),
		}
		if err := tx.Model(&active).Updates(updates).Error; err != nil {
			return hardChangeResult{}, fmt.Errorf("alert: touch incident: %w", err)
		}
		if err := appendEvent(tx, active.ID, now, "system", "update",
			fmt.Sprintf("hard %s → %s: %s", prevHard, hard, obs.Message)); err != nil {
			return hardChangeResult{}, err
		}
		return hardChangeResult{IncidentID: active.ID, Action: "update"}, nil

	case ok && hasActive:
		resolved := now
		if err := tx.Model(&active).Updates(map[string]any{
			"status":      models.IncidentResolved,
			"resolved_at": resolved,
			"last_seen":   now,
			"message":     obs.Message,
			"updated_at":  time.Now().UTC(),
		}).Error; err != nil {
			return hardChangeResult{}, fmt.Errorf("alert: resolve incident: %w", err)
		}
		active.Status = models.IncidentResolved
		active.ResolvedAt = &resolved
		active.Message = obs.Message
		if err := appendEvent(tx, active.ID, now, "system", "resolve",
			fmt.Sprintf("hard %s → ok: %s", prevHard, obs.Message)); err != nil {
			return hardChangeResult{}, err
		}
		if err := maybeEnqueue(ctx, tx, policy, active, models.OutboxEventRecovery, now); err != nil {
			return hardChangeResult{}, err
		}
		return hardChangeResult{IncidentID: active.ID, Action: "resolve"}, nil

	default:
		// stale/unknown with or without active: record event only if active
		if hasActive {
			if err := appendEvent(tx, active.ID, now, "system", "state",
				fmt.Sprintf("hard %s → %s (no notify): %s", prevHard, hard, obs.Message)); err != nil {
				return hardChangeResult{}, err
			}
			_ = tx.Model(&active).Updates(map[string]any{"last_seen": now, "message": obs.Message}).Error
			return hardChangeResult{IncidentID: active.ID, Action: "update"}, nil
		}
		return hardChangeResult{}, nil
	}
}

func appendEvent(tx *gorm.DB, incidentID uint, at time.Time, actor, action, details string) error {
	ev := models.MonitorIncidentEvent{
		IncidentID: incidentID,
		EventTime:  at,
		Actor:      actor,
		Action:     action,
		Details:    details,
	}
	if err := tx.Create(&ev).Error; err != nil {
		return fmt.Errorf("alert: incident event: %w", err)
	}
	return nil
}

// AckIncident acknowledges an open incident with actor/reason audit.
func AckIncident(ctx context.Context, db *gorm.DB, incidentID uint, actor, reason string, now time.Time, policy Policy) (*models.MonitorIncident, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var inc models.MonitorIncident
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&inc, incidentID).Error; err != nil {
			return err
		}
		if inc.Status != models.IncidentOpen && inc.Status != models.IncidentAcked {
			return fmt.Errorf("incident %d is %s, cannot ack", incidentID, inc.Status)
		}
		inc.Status = models.IncidentAcked
		inc.AckedAt = &now
		inc.AckedBy = actor
		inc.AckReason = reason
		if err := tx.Model(&inc).Updates(map[string]any{
			"status":     models.IncidentAcked,
			"acked_at":   now,
			"acked_by":   actor,
			"ack_reason": reason,
			"updated_at": time.Now().UTC(),
		}).Error; err != nil {
			return err
		}
		if err := appendEvent(tx, inc.ID, now, actor, "ack", reason); err != nil {
			return err
		}
		return maybeEnqueue(ctx, tx, policy, inc, models.OutboxEventAck, now)
	})
	if err != nil {
		return nil, err
	}
	return &inc, nil
}

func maybeEnqueue(ctx context.Context, tx *gorm.DB, policy Policy, inc models.MonitorIncident, eventType string, now time.Time) error {
	if !policy.NotifyOn {
		return nil
	}
	if !NativeOwnsNotifications(policy.Settings, inc.Site, nil) {
		return nil
	}
	// Acked incidents suppress PROBLEM repeats; initial PROBLEM already sent.
	if eventType == models.OutboxEventProblem && inc.Status == models.IncidentAcked {
		return nil
	}
	eligible, why := NotificationEligible(ctx, tx, inc, now)
	if !eligible {
		if err := appendEvent(tx, inc.ID, now, "system", "suppress", why); err != nil {
			return err
		}
		return nil
	}
	return EnqueueNotification(tx, policy.Settings, inc, eventType, now)
}

// EnqueueNotification writes email and/or webhook outbox rows with idempotency keys.
func EnqueueNotification(tx *gorm.DB, settings *models.Settings, inc models.MonitorIncident, eventType string, now time.Time) error {
	payload, err := json.Marshal(map[string]any{
		"event":        eventType,
		"incident_id":  inc.ID,
		"fingerprint":  inc.Fingerprint,
		"check_id":     inc.CheckID,
		"check_type":   inc.CheckType,
		"resource":     map[string]any{"kind": inc.ResourceKind, "id": inc.ResourceID},
		"perspective":  inc.PerspectiveID,
		"severity":     inc.Severity,
		"status":       inc.Status,
		"message":      inc.Message,
		"site":         inc.Site,
		"opened_at":    inc.OpenedAt.UTC().Format(time.RFC3339),
		"acked_by":     inc.AckedBy,
		"ack_reason":   inc.AckReason,
	})
	if err != nil {
		return fmt.Errorf("alert: payload: %w", err)
	}
	channels := []string{}
	if settings != nil {
		if settings.NotificationEmailTo != "" {
			channels = append(channels, models.OutboxChannelEmail)
		}
		if settings.NotificationWebhookURL != "" {
			channels = append(channels, models.OutboxChannelWebhook)
		}
	}
	if len(channels) == 0 {
		// Nothing configured: still record a dead-letter-visible pending with channel "none"
		// skipped — operators enable destinations in Settings.
		return nil
	}
	for _, ch := range channels {
		key := fmt.Sprintf("%s|%d|%s|%s|%d", eventType, inc.ID, ch, inc.Fingerprint, now.UnixNano())
		row := models.MonitorOutbox{
			EventType:   eventType,
			Channel:     ch,
			IncidentID:  inc.ID,
			Fingerprint: inc.Fingerprint,
			Payload:     string(payload),
			DeliveryKey: key,
			AvailableAt: now,
			Status:      models.OutboxPending,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return fmt.Errorf("alert: enqueue outbox: %w", err)
		}
	}
	return nil
}
