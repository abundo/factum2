package alert

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// DeliverFunc sends one outbox row. Tests inject fakes; production uses Deliver.
type DeliverFunc func(ctx context.Context, row models.MonitorOutbox, settings *models.Settings) error

// ClaimAndDeliver leases pending outbox rows and attempts delivery with backoff.
// Delivery is at-least-once: a crash after a successful send but before marking
// sent can produce a duplicate; receivers should key on delivery_key.
func ClaimAndDeliver(ctx context.Context, db *gorm.DB, settings *models.Settings, workerID string, limit int, deliver DeliverFunc, now time.Time, log *slog.Logger) (sent, failed, dead int, err error) {
	if deliver == nil {
		deliver = Deliver
	}
	if log == nil {
		log = slog.Default()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if workerID == "" {
		workerID = "local"
	}
	if limit <= 0 {
		limit = 32
	}
	maxAttempts := 8
	if settings != nil && settings.OutboxMaxAttempts > 0 {
		maxAttempts = settings.OutboxMaxAttempts
	}
	leaseFor := 2 * time.Minute

	for i := 0; i < limit; i++ {
		var row models.MonitorOutbox
		claimErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			q := tx.Where("status = ? AND available_at <= ?", models.OutboxPending, now).
				Where("leased_until IS NULL OR leased_until < ?", now).
				Order("available_at ASC, id ASC")
			if err := q.First(&row).Error; err != nil {
				return err
			}
			until := now.Add(leaseFor)
			row.Status = models.OutboxLeased
			row.LeasedUntil = &until
			row.LeaseOwner = workerID
			return tx.Model(&row).Updates(map[string]any{
				"status":       models.OutboxLeased,
				"leased_until": until,
				"lease_owner":  workerID,
				"updated_at":   time.Now().UTC(),
			}).Error
		})
		if claimErr == gorm.ErrRecordNotFound {
			break
		}
		if claimErr != nil {
			return sent, failed, dead, fmt.Errorf("alert: claim outbox: %w", claimErr)
		}

		delErr := deliver(ctx, row, settings)
		if delErr == nil {
			sentAt := time.Now().UTC()
			if err := db.WithContext(ctx).Model(&row).Updates(map[string]any{
				"status":       models.OutboxSent,
				"sent_at":      sentAt,
				"leased_until": nil,
				"lease_owner":  "",
				"last_error":   "",
				"updated_at":   sentAt,
			}).Error; err != nil {
				return sent, failed, dead, fmt.Errorf("alert: mark sent: %w", err)
			}
			sent++
			continue
		}

		failed++
		attempts := row.Attempts + 1
		updates := map[string]any{
			"attempts":     attempts,
			"last_error":   delErr.Error(),
			"leased_until": nil,
			"lease_owner":  "",
			"updated_at":   time.Now().UTC(),
		}
		if attempts >= maxAttempts {
			updates["status"] = models.OutboxDead
			dead++
			log.Warn("outbox dead-letter", "id", row.ID, "delivery_key", row.DeliveryKey, "error", delErr)
		} else {
			backoff := outboxBackoff(attempts)
			updates["status"] = models.OutboxPending
			updates["available_at"] = now.Add(backoff)
			log.Info("outbox retry scheduled", "id", row.ID, "attempts", attempts, "backoff", backoff, "error", delErr)
		}
		if err := db.WithContext(ctx).Model(&row).Updates(updates).Error; err != nil {
			return sent, failed, dead, fmt.Errorf("alert: record failure: %w", err)
		}
	}
	return sent, failed, dead, nil
}

func outboxBackoff(attempt int) time.Duration {
	// 5s, 10s, 20s, … capped at 15m
	sec := 5 * math.Pow(2, float64(attempt-1))
	if sec > 900 {
		sec = 900
	}
	return time.Duration(sec) * time.Second
}

// ListDeadLetters returns visible failed deliveries for operators.
func ListDeadLetters(ctx context.Context, db *gorm.DB, limit int) ([]models.MonitorOutbox, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []models.MonitorOutbox
	err := db.WithContext(ctx).
		Where("status = ?", models.OutboxDead).
		Order("updated_at DESC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}
