package inventory

import (
	"errors"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// DetachDevice makes one NetBox-linked device editable in Factum.
// The device, its interfaces, addresses, and cables drop their NetBox
// ids. Factum parent, bridge, and LAG ids are kept. The site and the
// rack are detached only when no other still-linked device uses them.
// Prefixes referenced only by this device's addresses are detached.
//
// A later NetBox sync matches devices by NetBox id and will insert a
// second row for a device that was detached while sync is still on.
func DetachDevice(db *gorm.DB, deviceID uint) error {
	var device models.Device
	if err := db.First(&device, deviceID).Error; err != nil {
		return err
	}
	var ifaces []models.Interface
	if err := db.Where("device_id = ?", deviceID).Find(&ifaces).Error; err != nil {
		return err
	}
	ids := make([]uint, 0, len(ifaces))
	for _, iface := range ifaces {
		ids = append(ids, iface.ID)
	}
	if err := db.Model(&models.Device{}).Where("id = ?", deviceID).Updates(map[string]any{
		"cf_source": "factum",
		"netbox_id": 0,
	}).Error; err != nil {
		return err
	}
	if len(ids) > 0 {
		if err := db.Model(&models.Interface{}).Where("id IN ?", ids).Updates(map[string]any{
			"netbox_id": 0,
			"parent_id": 0,
			"bridge_id": 0,
			"lag_id":    0,
			"cable_id":  0,
		}).Error; err != nil {
			return err
		}
		if err := db.Model(&models.Address{}).Where("interface_id IN ?", ids).Update("netbox_id", 0).Error; err != nil {
			return err
		}
		if err := db.Model(&models.Connection{}).Where(
			"interface_a_id IN ? OR interface_b_id IN ?", ids, ids,
		).Update("netbox_id", 0).Error; err != nil {
			return err
		}
		if err := detachPrefixes(db, ids); err != nil {
			return err
		}
	}
	if device.SiteID != 0 {
		var others int64
		if err := db.Model(&models.Device{}).Where(
			"site_id = ? AND id <> ? AND netbox_id <> 0", device.SiteID, deviceID,
		).Count(&others).Error; err != nil {
			return err
		}
		if others == 0 {
			if err := db.Model(&models.Site{}).Where("id = ?", device.SiteID).Updates(map[string]any{
				"source":    models.SiteSourceFactum,
				"netbox_id": 0,
			}).Error; err != nil {
				return err
			}
		}
	}
	return detachRack(db, deviceID)
}

func detachPrefixes(db *gorm.DB, ifaceIDs []uint) error {
	var addrs []models.Address
	if err := db.Where("interface_id IN ? AND prefix_id IS NOT NULL", ifaceIDs).Find(&addrs).Error; err != nil {
		return err
	}
	seen := map[uint]struct{}{}
	for _, addr := range addrs {
		if addr.PrefixID == nil || *addr.PrefixID == 0 {
			continue
		}
		if _, ok := seen[*addr.PrefixID]; ok {
			continue
		}
		seen[*addr.PrefixID] = struct{}{}
		var outside int64
		q := db.Model(&models.Address{}).Where("prefix_id = ?", *addr.PrefixID)
		if len(ifaceIDs) > 0 {
			q = q.Where("interface_id NOT IN ?", ifaceIDs)
		}
		if err := q.Count(&outside).Error; err != nil {
			return err
		}
		if outside > 0 {
			continue
		}
		if err := db.Model(&models.IpamPrefix{}).Where("id = ?", *addr.PrefixID).Updates(map[string]any{
			"source":    models.VRFSourceFactum,
			"netbox_id": 0,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

func detachRack(db *gorm.DB, deviceID uint) error {
	var place models.DevicePlacement
	err := db.Where("device_id = ?", deviceID).First(&place).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := db.Model(&place).Update("source", models.DCIMSourceFactum).Error; err != nil {
		return err
	}
	var otherPlaces []models.DevicePlacement
	if err := db.Where("rack_id = ? AND device_id <> ?", place.RackID, deviceID).Find(&otherPlaces).Error; err != nil {
		return err
	}
	if len(otherPlaces) > 0 {
		ids := make([]uint, 0, len(otherPlaces))
		for _, p := range otherPlaces {
			ids = append(ids, p.DeviceID)
		}
		var linked int64
		if err := db.Model(&models.Device{}).Where("id IN ? AND netbox_id <> 0", ids).Count(&linked).Error; err != nil {
			return err
		}
		if linked > 0 {
			return nil
		}
	}
	return db.Model(&models.Rack{}).Where("id = ?", place.RackID).Updates(map[string]any{
		"source":    models.DCIMSourceFactum,
		"netbox_id": 0,
	}).Error
}
