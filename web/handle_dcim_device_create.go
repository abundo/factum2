package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

func applyCreatedInterfaceAddresses(tx *gorm.DB, deviceID uint, inputs []models.DeviceInterfaceInput) error {
	for _, in := range inputs {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			continue
		}
		var iface models.Interface
		err := tx.Where("device_id = ? AND name = ?", deviceID, name).First(&iface).Error
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			typ := strings.TrimSpace(in.Type)
			if typ == "" {
				typ = "other"
			}
			iface = models.Interface{DeviceID: deviceID, Name: name, Type: typ, Enabled: true}
			if err := tx.Create(&iface).Error; err != nil {
				return err
			}
		}
		for _, addr := range in.Addresses {
			raw := strings.TrimSpace(addr.Address)
			if raw == "" {
				return echo.NewHTTPError(http.StatusBadRequest, "address is required")
			}
			var pref *uint
			if addr.PrefixID != 0 {
				id := addr.PrefixID
				pref = &id
			}
			var mgmt *bool
			if addr.Primary {
				on := true
				mgmt = &on
			}
			row := models.Address{}
			dto := models.AddressCreateDTO{
				InterfaceID: iface.ID,
				Address:     raw,
				DNSName:     addr.DNSName,
				VRF:         addr.VRF,
				Role:        addr.Role,
				PrefixID:    pref,
				Management:  mgmt,
			}
			if err := applyAddressWrite(tx, &row, dto, true); err != nil {
				return err
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if err := syncDevicePrimaryFromAddress(tx, &row, mgmt); err != nil {
				return err
			}
		}
	}
	return nil
}

// pushCreatedDeviceToNetbox creates the Factum device in NetBox and stamps
// the returned ids. On failure it deletes the NetBox device it created.
// nb is opened before the caller's transaction so a one-connection
// database does not deadlock on the settings read.
func pushCreatedDeviceToNetbox(tx *gorm.DB, nb *netboxtool.NetboxClient, device *models.Device) error {
	var dt models.DeviceType
	if !device.VM {
		if err := tx.First(&dt, device.DeviceTypeID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "device type not found")
		}
		if dt.NetboxID == 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "device type is not in NetBox")
		}
	}
	if device.SiteID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "NetBox requires a site")
	}
	var site models.Site
	if err := tx.First(&site, device.SiteID).Error; err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "site not found")
	}
	if site.NetboxKind != models.SiteNetboxKindSite || site.NetboxID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "pick a site that exists in NetBox")
	}
	roleID, err := netboxRoleID(tx, device.Role)
	if err != nil {
		return err
	}
	var platformID uint
	if device.PlatformID != 0 {
		var plat models.Platform
		if err := tx.First(&plat, device.PlatformID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "platform not found")
		}
		if plat.NetboxID == 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "platform is not in NetBox")
		}
		platformID = plat.NetboxID
	}

	payload := map[string]any{
		"site":   site.NetboxID,
		"status": device.Status,
	}
	if roleID != 0 {
		payload["role"] = roleID
	}
	if platformID != 0 {
		payload["platform"] = platformID
	}
	if strings.TrimSpace(device.Comments) != "" {
		payload["comments"] = device.Comments
	}
	if strings.TrimSpace(device.Description) != "" {
		payload["description"] = device.Description
	}
	if strings.TrimSpace(device.Serial) != "" {
		payload["serial"] = device.Serial
	}
	if !device.VM {
		if strings.TrimSpace(device.AssetTag) != "" {
			payload["asset_tag"] = device.AssetTag
		}
		if strings.TrimSpace(device.Airflow) != "" {
			payload["airflow"] = device.Airflow
		}
	}
	var createdID uint
	if device.VM {
		for k, v := range vmNetboxFields(device) {
			payload[k] = v
		}
		created, err := nb.CreateVM(device.Name, payload)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		createdID = created.ID
	} else {
		payload["device_type"] = dt.NetboxID
		created, err := nb.CreateDevice(device.Name, payload)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		createdID = created.ID
	}
	cleanup := true
	defer func() {
		if !cleanup {
			return
		}
		if device.VM {
			_ = nb.DeleteVM(int(createdID))
			return
		}
		_ = nb.DeleteDevice(int(createdID))
	}()

	var ifaces []models.Interface
	if err := tx.Where("device_id = ?", device.ID).Find(&ifaces).Error; err != nil {
		return err
	}
	existing := map[string]uint{}
	if !device.VM {
		listed, err := nb.DeviceInterfaces(createdID)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		for _, row := range listed {
			existing[row.Name] = row.ID
		}
	}
	ifaceNetbox := map[uint]uint{}
	for _, iface := range ifaces {
		nbID, ok := existing[iface.Name]
		if !ok {
			if device.VM {
				extra := map[string]any{}
				if iface.Description != "" {
					extra["description"] = iface.Description
				}
				id, err := nb.CreateVMInterface(createdID, iface.Name, extra)
				if err != nil {
					return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
				}
				nbID = id
			} else {
				extra := map[string]any{}
				if typ := strings.TrimSpace(iface.Type); typ != "" && typ != "other" {
					extra["type"] = typ
				}
				if iface.Description != "" {
					extra["description"] = iface.Description
				}
				nbIface, err := nb.CreateInterfaceWithOptions(createdID, iface.Name, extra)
				if err != nil {
					return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
				}
				nbID = nbIface.ID
			}
		}
		if err := tx.Model(&models.Interface{}).Where("id = ?", iface.ID).Update("netbox_id", nbID).Error; err != nil {
			return err
		}
		if sla := strings.TrimSpace(iface.CfAlarmTimeperiod); sla != "" {
			if err := nb.InterfaceUpdate(int(nbID), map[string]any{
				"custom_fields": map[string]any{"alarm_timeperiod": sla},
			}); err != nil {
				return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
			}
		}
		ifaceNetbox[iface.ID] = nbID
	}

	var addrs []models.Address
	if len(ifaces) > 0 {
		ids := make([]uint, len(ifaces))
		for i, iface := range ifaces {
			ids[i] = iface.ID
		}
		if err := tx.Where("interface_id IN ?", ids).Find(&addrs).Error; err != nil {
			return err
		}
	}
	var primary4, primary6 uint
	for _, addr := range addrs {
		extra := map[string]any{}
		if vrfID, err := netboxVRFID(tx, addr.VRF); err != nil {
			return err
		} else if vrfID != 0 {
			extra["vrf"] = vrfID
		}
		if addr.DNSName != "" {
			extra["dns_name"] = addr.DNSName
		}
		if addr.Role != "" {
			extra["role"] = addr.Role
		}
		objectType := "dcim.interface"
		if device.VM {
			objectType = "virtualization.vminterface"
		}
		nbAddr, err := nb.CreateAssignedAddress(objectType, ifaceNetbox[addr.InterfaceID], addr.Address, extra)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		if err := tx.Model(&models.Address{}).Where("id = ?", addr.ID).Update("netbox_id", nbAddr.NetboxID).Error; err != nil {
			return err
		}
		if device.PrimaryIPv4ID == addr.ID {
			primary4 = nbAddr.NetboxID
		}
		if device.PrimaryIPv6ID == addr.ID {
			primary6 = nbAddr.NetboxID
		}
	}

	changes := map[string]any{}
	// Device custom fields are on dcim.device. A VM does not have that set.
	if !device.VM {
		customFields := deviceNetboxCustomFields(device)
		customFields[netboxtool.SourceField] = netboxtool.FormatSourceRef("factum", strconv.FormatUint(uint64(device.ID), 10))
		changes["custom_fields"] = customFields
	}
	if primary4 != 0 {
		changes["primary_ip4"] = primary4
	}
	if primary6 != 0 {
		changes["primary_ip6"] = primary6
	}
	if len(changes) > 0 {
		var updateErr error
		if device.VM {
			updateErr = nb.UpdateVM(createdID, changes)
		} else {
			updateErr = nb.UpdateDevice(createdID, changes)
		}
		if updateErr != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+updateErr.Error())
		}
	}

	stamped := map[string]any{
		"netbox_id":    createdID,
		"role_id":      roleID,
		"cf_source":    "netbox",
		"cf_source_id": createdID,
	}
	if !device.VM {
		stamped["model_id"] = dt.NetboxID
	}
	if err := tx.Model(&models.Device{}).Where("id = ?", device.ID).Updates(stamped).Error; err != nil {
		return err
	}
	cleanup = false
	return nil
}

// pushDeviceUpdate writes an existing NetBox device or VM. The caller opens
// nb before changing the Factum row.
func pushDeviceUpdate(db *gorm.DB, nb *netboxtool.NetboxClient, device *models.Device) error {
	if device.NetboxID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "device is not in NetBox")
	}
	changes := map[string]any{
		"name":        device.Name,
		"status":      device.Status,
		"comments":    device.Comments,
		"description": device.Description,
		"serial":      device.Serial,
	}
	if !device.VM {
		if device.AssetTag == "" {
			changes["asset_tag"] = nil
		} else {
			changes["asset_tag"] = device.AssetTag
		}
		if device.Airflow != "" {
			changes["airflow"] = device.Airflow
		}
	}
	if device.SiteID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "pick a site that exists in NetBox")
	}
	var site models.Site
	if err := db.First(&site, device.SiteID).Error; err != nil || site.NetboxKind != models.SiteNetboxKindSite || site.NetboxID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "pick a site that exists in NetBox")
	}
	changes["site"] = site.NetboxID
	roleID, err := netboxRoleID(db, device.Role)
	if err != nil {
		return err
	}
	if roleID != 0 {
		changes["role"] = roleID
	}
	if device.PlatformID != 0 {
		var plat models.Platform
		if err := db.First(&plat, device.PlatformID).Error; err != nil || plat.NetboxID == 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "platform is not in NetBox")
		}
		changes["platform"] = plat.NetboxID
	}
	if device.VM {
		for k, v := range vmNetboxFields(device) {
			changes[k] = v
		}
		if err := nb.UpdateVM(device.NetboxID, changes); err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		return nil
	}
	var dt models.DeviceType
	if err := db.First(&dt, device.DeviceTypeID).Error; err != nil || dt.NetboxID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "device type is not in NetBox")
	}
	changes["device_type"] = dt.NetboxID
	// These fields exist on dcim.device. VMs do not have them, so a VM
	// update leaves the NetBox custom fields alone.
	changes["custom_fields"] = deviceNetboxCustomFields(device)
	if err := nb.UpdateDevice(device.NetboxID, changes); err != nil {
		return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
	}
	return nil
}

// deviceNetboxCustomFields is the device-form subset NetBox stores as
// custom fields. Names match extras.CustomField, not the Factum cf_ columns.
// vmNetboxFields is the virtualization.VirtualMachine resource subset.
// Zero vcpus, memory, and disk are sent as null so NetBox clears them.
func vmNetboxFields(device *models.Device) map[string]any {
	boot := device.StartOnBoot
	if boot == "" {
		boot = "off"
	}
	fields := map[string]any{"start_on_boot": boot}
	if device.VCPUs > 0 {
		fields["vcpus"] = device.VCPUs
	} else {
		fields["vcpus"] = nil
	}
	if device.Memory > 0 {
		fields["memory"] = device.Memory
	} else {
		fields["memory"] = nil
	}
	if device.Disk > 0 {
		fields["disk"] = device.Disk
	} else {
		fields["disk"] = nil
	}
	return fields
}

func deviceNetboxCustomFields(device *models.Device) map[string]any {
	return map[string]any{
		"location":          device.CfLocation,
		"monitor_icinga":    device.CfMonitorIcinga,
		"monitor_librenms":  device.CfMonitorLibrenms,
		"monitor_grafana":   device.CfMonitorGrafana,
		"backup_oxidized":   device.CfBackupOxidized,
		"alarm_interfaces":  device.CfAlarmInterfaces,
		"alarm_timeperiod":  device.CfAlarmTimeperiod,
		"alarm_destination": device.CfAlarmDestination,
	}
}

func netboxRoleID(tx *gorm.DB, name string) (uint, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, nil
	}
	var rows []models.DeviceRole
	if err := tx.Where("LOWER(name) = LOWER(?) AND netbox_id <> 0", name).Find(&rows).Error; err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, echo.NewHTTPError(http.StatusBadRequest, "role is not in NetBox")
	}
	return rows[0].NetboxID, nil
}

func netboxVRFID(tx *gorm.DB, name string) (uint, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, "default") {
		return 0, nil
	}
	var rows []models.IpamVRF
	if err := tx.Where("LOWER(name) = LOWER(?) AND netbox_id <> 0", name).Find(&rows).Error; err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, echo.NewHTTPError(http.StatusBadRequest, "VRF is not in NetBox")
	}
	return rows[0].NetboxID, nil
}
