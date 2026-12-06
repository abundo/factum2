package peering

import (
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// WithdrawDevice is one router's remove slice. Commands are only the
// prefix-list remove blob. The add blob is not included.
type WithdrawDevice struct {
	DeviceID uint
	Commands []string
}

// PlanPrefixListWithdraw requires zero references, then builds one remove
// slice per device that has a push row for the list. It does not dial.
// No push rows is an empty plan.
func PlanPrefixListWithdraw(db *gorm.DB, id uint) ([]WithdrawDevice, error) {
	list, err := getList(db, id)
	if err != nil {
		return nil, err
	}
	if err := assertUnreferenced(db, KindPrefixList, id); err != nil {
		return nil, err
	}
	var pushes []models.PeeringDevicePush
	if err := db.Where("object_kind = ? AND object_id = ?", KindPrefixList, id).
		Order("device_id, id").Find(&pushes).Error; err != nil {
		return nil, err
	}
	seen := map[uint]struct{}{}
	var out []WithdrawDevice
	for _, row := range pushes {
		if _, ok := seen[row.DeviceID]; ok {
			continue
		}
		seen[row.DeviceID] = struct{}{}
		var device models.Device
		if err := db.First(&device, row.DeviceID).Error; err != nil {
			return nil, notFound(err, "device not found")
		}
		cmds, err := RenderCLIRemove(db, ObjectPrefixList, device.Platform, PrefixList{
			Name:   list.Name,
			Family: list.Family,
		})
		if err != nil {
			return nil, cliStatus(err)
		}
		if len(cmds) == 0 {
			return nil, statusErr(400, "empty command list")
		}
		out = append(out, WithdrawDevice{DeviceID: device.ID, Commands: cmds})
	}
	return out, nil
}
