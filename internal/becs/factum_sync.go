package becs

import (
	"strings"

	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// syncFactum writes BECS elements straight into Factum. It does not open
// a NetBox client. Used when NetBox is disabled or has no API credentials.
func syncFactum(db *gorm.DB, client *Client, settings *models.Settings, name string, reporter jobevent.Reporter, dryRun bool) error {
	if dryRun {
		reporter.Emit(jobevent.Info, "BECS sync dry-run: no writes to factum")
	} else {
		reporter.Emit(jobevent.Info, "BECS sync started (factum)")
	}
	rootOID := int(settings.BecsEapiOID)
	if err := client.LoadTree(rootOID); err != nil {
		reporter.EmitErr(err)
		return err
	}
	devices, err := client.Devices(settings.DefaultDomain)
	if err != nil {
		reporter.EmitErr(err)
		return err
	}
	if name != "" {
		want := strings.ToLower(strings.TrimSpace(name))
		filtered := devices[:0]
		for _, d := range devices {
			if strings.EqualFold(d.ShortName, want) || strings.EqualFold(d.Name, want) {
				filtered = append(filtered, d)
			}
		}
		devices = filtered
	}
	if dryRun {
		reporter.Emit(jobevent.Info, "dry-run: %d BECS elements, no changes applied", len(devices))
		return nil
	}
	n, err := ApplyFactumDevices(db, devices, name == "")
	if err != nil {
		reporter.EmitErr(err)
		return err
	}
	reporter.Emit(jobevent.Info, "BECS→factum: %d devices", n)
	return nil
}

// ApplyFactumDevices upserts BECS elements by becs:<oid>. full deletes
// Factum devices whose source is becs:<oid> and whose oid is absent.
func ApplyFactumDevices(db *gorm.DB, devices []*Device, full bool) (int, error) {
	seen := map[string]struct{}{}
	for _, d := range devices {
		if d == nil || d.OID == 0 {
			continue
		}
		source := netboxtool.FormatBecsSource(uint(d.OID))
		seen[source] = struct{}{}
		if err := upsertBecsDevice(db, d, source); err != nil {
			return 0, err
		}
	}
	if full {
		var rows []models.Device
		if err := db.Where("cf_source LIKE ?", "becs:%").Find(&rows).Error; err != nil {
			return 0, err
		}
		for _, row := range rows {
			if _, ok := seen[row.CfSource]; ok {
				continue
			}
			if err := deleteBecsDevice(db, row.ID); err != nil {
				return 0, err
			}
		}
	}
	return len(seen), nil
}

func upsertBecsDevice(db *gorm.DB, d *Device, source string) error {
	var row models.Device
	err := db.Where("cf_source = ?", source).First(&row).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	name := d.ShortName
	if name == "" {
		name = d.Name
	}
	row.Name = name
	row.CfSource = source
	row.CfSourceID = uint(d.OID)
	row.Enabled = d.Enabled
	row.Manufacturer = d.Manufacturer
	row.ModelName = d.Model
	row.Role = d.Role
	row.Platform = d.Platform
	if row.Platform == "" {
		row.Platform = defaultPlatform
	}
	row.CfAlarmTimeperiod = d.AlarmTimeperiod
	row.CfAlarmDestination = d.AlarmDestination
	row.CfConnectionMethod = d.ConnectionMethod
	row.Status = "active"
	if row.ID == 0 {
		if err := db.Create(&row).Error; err != nil {
			return err
		}
	} else if err := db.Save(&row).Error; err != nil {
		return err
	}

	names := map[string]struct{}{}
	for _, iface := range d.Interfaces {
		if iface == nil || iface.Name == "" || ignoreInterfaces[strings.ToLower(iface.Name)] {
			continue
		}
		names[iface.Name] = struct{}{}
		if err := upsertBecsInterface(db, row.ID, iface); err != nil {
			return err
		}
	}
	var existing []models.Interface
	if err := db.Where("device_id = ?", row.ID).Find(&existing).Error; err != nil {
		return err
	}
	idByName := map[string]uint{}
	for i := range existing {
		idByName[existing[i].Name] = existing[i].ID
	}
	for _, iface := range d.Interfaces {
		if iface == nil || iface.Parent == "" {
			continue
		}
		id := idByName[iface.Name]
		parent := idByName[iface.Parent]
		if id == 0 {
			continue
		}
		if err := db.Model(&models.Interface{}).Where("id = ?", id).Update("parent_interface_id", parent).Error; err != nil {
			return err
		}
	}
	if len(names) == 0 {
		return nil
	}
	return nil
}

func upsertBecsInterface(db *gorm.DB, deviceID uint, iface *Interface) error {
	var row models.Interface
	err := db.Where("device_id = ? AND name = ?", deviceID, iface.Name).First(&row).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	row.DeviceID = deviceID
	row.Name = iface.Name
	row.Enabled = iface.Enabled
	row.CfRole = iface.Role
	if row.Type == "" {
		row.Type = "virtual"
		if strings.Contains(strings.ToLower(iface.Name), "ethernet") || strings.HasPrefix(strings.ToLower(iface.Name), "gi") {
			row.Type = "1000base-t"
		}
	}
	if row.ID == 0 {
		if err := db.Create(&row).Error; err != nil {
			return err
		}
	} else if err := db.Save(&row).Error; err != nil {
		return err
	}
	want := map[string]struct{}{}
	for _, p := range iface.Prefix4 {
		if p.Address == "" {
			continue
		}
		want[p.Address] = struct{}{}
		var addr models.Address
		err := db.Where("interface_id = ? AND address = ?", row.ID, p.Address).First(&addr).Error
		if err == nil {
			continue
		}
		if err != gorm.ErrRecordNotFound {
			return err
		}
		if err := db.Create(&models.Address{InterfaceID: row.ID, Address: p.Address}).Error; err != nil {
			return err
		}
	}
	var addrs []models.Address
	if err := db.Where("interface_id = ?", row.ID).Find(&addrs).Error; err != nil {
		return err
	}
	for _, addr := range addrs {
		if _, ok := want[addr.Address]; ok || addr.NetboxID != 0 {
			continue
		}
		if err := db.Delete(&models.Address{}, addr.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

func deleteBecsDevice(db *gorm.DB, deviceID uint) error {
	var ifaces []models.Interface
	if err := db.Where("device_id = ?", deviceID).Find(&ifaces).Error; err != nil {
		return err
	}
	ids := make([]uint, 0, len(ifaces))
	for _, iface := range ifaces {
		ids = append(ids, iface.ID)
	}
	if len(ids) > 0 {
		if err := db.Where("interface_id IN ?", ids).Delete(&models.Address{}).Error; err != nil {
			return err
		}
		if err := db.Where("interface_a_id IN ? OR interface_b_id IN ?", ids, ids).Delete(&models.Connection{}).Error; err != nil {
			return err
		}
		if err := db.Where("id IN ?", ids).Delete(&models.Interface{}).Error; err != nil {
			return err
		}
	}
	return db.Delete(&models.Device{}, deviceID).Error
}
