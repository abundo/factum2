package peering

import (
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ClearDeviceObject deletes the push rows for one object on one device.
// Withdraw calls it after the remove blob has been committed, so the next
// apply of that object is a first push.
func ClearDeviceObject(db *gorm.DB, deviceID uint, kind string, id uint) error {
	return db.Where("device_id = ? AND object_kind = ? AND object_id = ?", deviceID, kind, id).
		Delete(&models.PeeringDevicePush{}).Error
}

// RecordApply moves the device rows this attempt rendered, and the sessions
// whose neighbors were in the plan. Rows for other devices are left alone.
// A missing row is inserted so the next apply sees state pushed.
func RecordApply(db *gorm.DB, deviceID uint, targets []PushTarget, sessionIDs []uint, state, lastError string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for _, target := range targets {
			var rows []models.PeeringDevicePush
			err := tx.Where("device_id = ? AND object_kind = ? AND object_id = ?", deviceID, target.Kind, target.ID).
				Find(&rows).Error
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				row := models.PeeringDevicePush{
					DeviceID:   deviceID,
					ObjectKind: target.Kind,
					ObjectID:   target.ID,
					State:      state,
					LastError:  lastError,
				}
				if state == "pushed" {
					row.PushedAt = &now
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
				continue
			}
			for i := range rows {
				updates := map[string]any{
					"state":      state,
					"last_error": lastError,
				}
				if state == "pushed" {
					updates["pushed_at"] = now
				}
				if err := tx.Model(&rows[i]).Updates(updates).Error; err != nil {
					return err
				}
			}
		}
		seen := map[uint]struct{}{}
		for _, id := range sessionIDs {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			updates := map[string]any{
				"push_state": state,
				"last_error": lastError,
			}
			if state == "pushed" {
				updates["pushed_at"] = now
			}
			if err := tx.Model(&models.PeeringSession{}).Where("id = ?", id).Updates(updates).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
