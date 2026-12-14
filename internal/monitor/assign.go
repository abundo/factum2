package monitor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DrainCollector clears leases for collectorID and bumps assignment epochs so
// a stopped collector cannot keep writing under an old lease. Call before
// stopping the process (or after SIGTERM). Does not delete assignments —
// follow with ReassignAssignments to move work.
func DrainCollector(ctx context.Context, db *gorm.DB, collectorID string, now time.Time) (int64, error) {
	collectorID = strings.TrimSpace(collectorID)
	if collectorID == "" {
		return 0, fmt.Errorf("monitor: drain: collector id is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	past := now.Add(-time.Second)
	res := db.WithContext(ctx).Model(&models.MonitorAssignment{}).
		Where("collector_id = ?", collectorID).
		Updates(map[string]any{
			"lease_until": past,
			"epoch":       gorm.Expr("epoch + 1"),
			"updated_at":  now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("monitor: drain %q: %w", collectorID, res.Error)
	}
	// Soft-mark collector last_seen so stale detection can run promptly.
	_ = db.WithContext(ctx).Model(&models.MonitorCollector{}).
		Where("collector_id = ?", collectorID).
		Updates(map[string]any{"last_seen": past, "updated_at": now}).Error
	return res.RowsAffected, nil
}

// ReassignAssignments moves all assignments from one collector to another,
// bumping epoch and clearing lease so the destination must heartbeat before
// polling. Unique (check_id, collector_id) is preserved by updating in place
// when the destination does not already own the check; conflicts skip and
// return a count of skipped rows.
func ReassignAssignments(ctx context.Context, db *gorm.DB, from, to string, now time.Time) (moved, skipped int64, err error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == "" || to == "" {
		return 0, 0, fmt.Errorf("monitor: reassign: from and to collector ids are required")
	}
	if from == to {
		return 0, 0, fmt.Errorf("monitor: reassign: from and to must differ")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var rows []models.MonitorAssignment
	if err := db.WithContext(ctx).Where("collector_id = ?", from).Find(&rows).Error; err != nil {
		return 0, 0, fmt.Errorf("monitor: reassign list: %w", err)
	}
	for _, row := range rows {
		var existing models.MonitorAssignment
		qerr := db.WithContext(ctx).
			Where("check_id = ? AND collector_id = ?", row.CheckID, to).
			First(&existing).Error
		if qerr == nil {
			// Destination already has this check (multi-perspective). Drop
			// the source row rather than colliding on the unique index.
			if err := db.WithContext(ctx).Delete(&row).Error; err != nil {
				return moved, skipped, fmt.Errorf("monitor: reassign delete source check %d: %w", row.CheckID, err)
			}
			skipped++
			continue
		}
		if qerr != gorm.ErrRecordNotFound {
			return moved, skipped, fmt.Errorf("monitor: reassign lookup check %d: %w", row.CheckID, qerr)
		}
		if err := db.WithContext(ctx).Model(&row).Updates(map[string]any{
			"collector_id": to,
			"lease_until":  nil,
			"epoch":        row.Epoch + 1,
			"updated_at":   now,
		}).Error; err != nil {
			return moved, skipped, fmt.Errorf("monitor: reassign check %d: %w", row.CheckID, err)
		}
		moved++
	}

	// Ensure destination collector row exists for heartbeat visibility.
	dest := models.MonitorCollector{CollectorID: to, DesiredGeneration: 1}
	if err := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "collector_id"}},
		DoNothing: true,
	}).Create(&dest).Error; err != nil {
		return moved, skipped, fmt.Errorf("monitor: reassign ensure collector: %w", err)
	}
	return moved, skipped, nil
}
