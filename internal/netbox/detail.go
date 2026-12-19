package netbox

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

type restChoice string

func (c *restChoice) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == "" {
		*c = ""
		return nil
	}
	if len(s) >= 2 && s[0] == '"' {
		*c = restChoice(strings.Trim(s, `"`))
		return nil
	}
	var obj struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	*c = restChoice(obj.Value)
	return nil
}

type restNamed struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type restDeviceDetail struct {
	ID          uint       `json:"id"`
	Description string     `json:"description"`
	Comments    string     `json:"comments"`
	Serial      string     `json:"serial"`
	AssetTag    *string    `json:"asset_tag"`
	Airflow     restChoice `json:"airflow"`
	Tenant      *restNamed `json:"tenant"`
	Location    *restNamed `json:"location"`
	Rack        *restNamed `json:"rack"`
	Position    *float64   `json:"position"`
	Face        restChoice `json:"face"`
	OOBIP       *struct {
		Address string `json:"address"`
	} `json:"oob_ip"`
	Cluster *restNamed `json:"cluster"`
}

type restVMDetail struct {
	ID          uint       `json:"id"`
	Description string     `json:"description"`
	Comments    string     `json:"comments"`
	Serial      string     `json:"serial"`
	Tenant      *restNamed `json:"tenant"`
	Cluster     *struct {
		ID    uint       `json:"id"`
		Name  string     `json:"name"`
		Type  *restNamed `json:"type"`
		Group *restNamed `json:"group"`
	} `json:"cluster"`
	Device *restNamed `json:"device"`
}

type restIfaceDetail struct {
	ID         uint   `json:"id"`
	MTU        *int   `json:"mtu"`
	MACAddress string `json:"mac_address"`
	PrimaryMAC *struct {
		MACAddress string `json:"mac_address"`
	} `json:"primary_mac_address"`
	Speed         *int       `json:"speed"`
	Duplex        restChoice `json:"duplex"`
	WWN           *string    `json:"wwn"`
	MgmtOnly      bool       `json:"mgmt_only"`
	MarkConnected bool       `json:"mark_connected"`
}

type restVMIfaceDetail struct {
	ID         uint   `json:"id"`
	MTU        *int   `json:"mtu"`
	MACAddress string `json:"mac_address"`
	PrimaryMAC *struct {
		MACAddress string `json:"mac_address"`
	} `json:"primary_mac_address"`
}

type restIPDetail struct {
	ID                 uint       `json:"id"`
	Address            string     `json:"address"`
	Status             restChoice `json:"status"`
	Role               restChoice `json:"role"`
	DNSName            string     `json:"dns_name"`
	Description        string     `json:"description"`
	Comments           string     `json:"comments"`
	AssignedObjectType *string    `json:"assigned_object_type"`
	AssignedObjectID   *uint      `json:"assigned_object_id"`
	VRF                *restNamed `json:"vrf"`
}

type restIPRange struct {
	ID            uint       `json:"id"`
	StartAddress  string     `json:"start_address"`
	EndAddress    string     `json:"end_address"`
	Size          int64      `json:"size"`
	Status        restChoice `json:"status"`
	Role          *restNamed `json:"role"`
	Description   string     `json:"description"`
	Comments      string     `json:"comments"`
	Tenant        *restNamed `json:"tenant"`
	VRF           *restNamed `json:"vrf"`
	MarkPopulated bool       `json:"mark_populated"`
	MarkUtilized  bool       `json:"mark_utilized"`
}

type restJournal struct {
	ID                 uint       `json:"id"`
	AssignedObjectType string     `json:"assigned_object_type"`
	AssignedObjectID   uint       `json:"assigned_object_id"`
	Created            time.Time  `json:"created"`
	CreatedBy          *restNamed `json:"created_by"`
	Kind               restChoice `json:"kind"`
	Comments           string     `json:"comments"`
}

type restImage struct {
	ID          uint   `json:"id"`
	ObjectType  string `json:"object_type"`
	ObjectID    uint   `json:"object_id"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	ImageHeight int    `json:"image_height"`
	ImageWidth  int    `json:"image_width"`
}

// syncInventoryDetail copies NetBox fields that the device GraphQL query
// does not carry, plus addresses with no interface, IP ranges, journals,
// and image attachments. deviceNetboxID 0 means the full inventory.
func syncInventoryDetail(db *gorm.DB, nb *netboxtool.NetboxClient, reporter jobevent.Reporter, deviceNetboxID uint, vm bool) error {
	if err := enrichDevices(db, nb, deviceNetboxID, vm); err != nil {
		return err
	}
	if err := enrichInterfaces(db, nb, deviceNetboxID, vm); err != nil {
		return err
	}
	if deviceNetboxID == 0 {
		if err := syncLooseAddresses(db, nb, reporter); err != nil {
			return err
		}
		if err := syncIPRanges(db, nb, reporter); err != nil {
			return err
		}
		if err := syncJournals(db, nb, reporter, 0, false); err != nil {
			return err
		}
		if err := syncImageAttachments(db, nb, reporter); err != nil {
			return err
		}
		return resolveVMHosts(db)
	}
	return syncJournals(db, nb, reporter, deviceNetboxID, vm)
}

func enrichDevices(db *gorm.DB, nb *netboxtool.NetboxClient, onlyID uint, vm bool) error {
	if onlyID != 0 && vm {
		return enrichOneVM(db, nb, onlyID)
	}
	if onlyID != 0 {
		return enrichOneDevice(db, nb, onlyID)
	}
	devices, err := restListAll[restDeviceDetail](nb, "/api/dcim/devices/")
	if err != nil {
		return err
	}
	for _, row := range devices {
		if err := applyDeviceDetail(db, row); err != nil {
			return err
		}
	}
	vms, err := restListAll[restVMDetail](nb, "/api/virtualization/virtual-machines/")
	if err != nil {
		return err
	}
	for _, row := range vms {
		if err := applyVMDetail(db, row); err != nil {
			return err
		}
	}
	return nil
}

func enrichOneDevice(db *gorm.DB, nb *netboxtool.NetboxClient, id uint) error {
	row, err := restGetOptional[restDeviceDetail](nb, fmt.Sprintf("/api/dcim/devices/%d/", id))
	if err != nil || row == nil {
		return err
	}
	return applyDeviceDetail(db, *row)
}

func enrichOneVM(db *gorm.DB, nb *netboxtool.NetboxClient, id uint) error {
	row, err := restGetOptional[restVMDetail](nb, fmt.Sprintf("/api/virtualization/virtual-machines/%d/", id))
	if err != nil || row == nil {
		return err
	}
	if err := applyVMDetail(db, *row); err != nil {
		return err
	}
	return resolveVMHosts(db)
}

func applyDeviceDetail(db *gorm.DB, row restDeviceDetail) error {
	changes := map[string]any{
		"description":        row.Description,
		"comments":           row.Comments,
		"serial":             row.Serial,
		"airflow":            string(row.Airflow),
		"rack_face":          string(row.Face),
		"tenant":             named(row.Tenant),
		"asset_tag":          "",
		"oob_ip":             "",
		"location_name":      "",
		"location_netbox_id": 0,
		"rack_name":          "",
		"rack_position":      0.0,
	}
	if row.AssetTag != nil {
		changes["asset_tag"] = *row.AssetTag
	}
	if row.OOBIP != nil {
		changes["oob_ip"] = row.OOBIP.Address
	}
	if row.Location != nil {
		changes["location_name"] = row.Location.Name
		changes["location_netbox_id"] = row.Location.ID
	}
	if row.Rack != nil {
		changes["rack_name"] = row.Rack.Name
	}
	if row.Position != nil {
		changes["rack_position"] = *row.Position
	}
	if row.Cluster != nil {
		changes["cluster_netbox_id"] = row.Cluster.ID
		changes["cluster_name"] = row.Cluster.Name
	}
	return db.Model(&models.Device{}).
		Where("netbox_id = ? AND vm = ? AND cf_source = ?", row.ID, false, "netbox").
		Updates(changes).Error
}

func applyVMDetail(db *gorm.DB, row restVMDetail) error {
	changes := map[string]any{
		"description":       row.Description,
		"comments":          row.Comments,
		"serial":            row.Serial,
		"tenant":            named(row.Tenant),
		"cluster_netbox_id": 0,
		"cluster_name":      "",
		"cluster_type":      "",
		"cluster_group":     "",
		"host_netbox_id":    0,
		"host_name":         "",
		"host_device_id":    0,
	}
	if row.Cluster != nil {
		changes["cluster_netbox_id"] = row.Cluster.ID
		changes["cluster_name"] = row.Cluster.Name
		if row.Cluster.Type != nil {
			changes["cluster_type"] = row.Cluster.Type.Name
		}
		if row.Cluster.Group != nil {
			changes["cluster_group"] = row.Cluster.Group.Name
		}
	}
	if row.Device != nil {
		changes["host_netbox_id"] = row.Device.ID
		changes["host_name"] = row.Device.Name
	}
	return db.Model(&models.Device{}).
		Where("netbox_id = ? AND vm = ? AND cf_source = ?", row.ID, true, "netbox").
		Updates(changes).Error
}

func enrichInterfaces(db *gorm.DB, nb *netboxtool.NetboxClient, onlyDevice uint, vm bool) error {
	if onlyDevice != 0 && !vm {
		rows, err := restListAll[restIfaceDetail](nb, "/api/dcim/interfaces/?device_id="+strconv.FormatUint(uint64(onlyDevice), 10))
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := applyIfaceDetail(db, row, false); err != nil {
				return err
			}
		}
		return nil
	}
	if onlyDevice != 0 && vm {
		rows, err := restListAll[restVMIfaceDetail](nb, "/api/virtualization/interfaces/?virtual_machine_id="+strconv.FormatUint(uint64(onlyDevice), 10))
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := applyVMIfaceDetail(db, row); err != nil {
				return err
			}
		}
		return nil
	}
	rows, err := restListAll[restIfaceDetail](nb, "/api/dcim/interfaces/")
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := applyIfaceDetail(db, row, false); err != nil {
			return err
		}
	}
	vms, err := restListAll[restVMIfaceDetail](nb, "/api/virtualization/interfaces/")
	if err != nil {
		return err
	}
	for _, row := range vms {
		if err := applyVMIfaceDetail(db, row); err != nil {
			return err
		}
	}
	return nil
}

func applyIfaceDetail(db *gorm.DB, row restIfaceDetail, vm bool) error {
	mac := row.MACAddress
	if mac == "" && row.PrimaryMAC != nil {
		mac = row.PrimaryMAC.MACAddress
	}
	changes := map[string]any{
		"mac_address":    mac,
		"duplex":         string(row.Duplex),
		"mgmt_only":      row.MgmtOnly,
		"mark_connected": row.MarkConnected,
		"mtu":            0,
		"speed":          0,
		"wwn":            "",
	}
	if row.MTU != nil {
		changes["mtu"] = *row.MTU
	}
	if row.Speed != nil {
		changes["speed"] = *row.Speed
	}
	if row.WWN != nil {
		changes["wwn"] = *row.WWN
	}
	return updateIfaceByNetbox(db, row.ID, vm, changes)
}

func applyVMIfaceDetail(db *gorm.DB, row restVMIfaceDetail) error {
	mac := row.MACAddress
	if mac == "" && row.PrimaryMAC != nil {
		mac = row.PrimaryMAC.MACAddress
	}
	changes := map[string]any{"mac_address": mac, "mtu": 0}
	if row.MTU != nil {
		changes["mtu"] = *row.MTU
	}
	return updateIfaceByNetbox(db, row.ID, true, changes)
}

func updateIfaceByNetbox(db *gorm.DB, netboxID uint, vm bool, changes map[string]any) error {
	return db.Model(&models.Interface{}).
		Where("netbox_id = ? AND netbox_id <> 0 AND device_id IN (?)", netboxID,
			db.Model(&models.Device{}).Select("id").Where("vm = ?", vm)).
		Updates(changes).Error
}

func syncLooseAddresses(db *gorm.DB, nb *netboxtool.NetboxClient, reporter jobevent.Reporter) error {
	rows, err := restListAll[restIPDetail](nb, "/api/ipam/ip-addresses/")
	if err != nil {
		return err
	}
	var ifaces []models.Interface
	if err := db.Select("id", "netbox_id", "device_id").Where("netbox_id <> 0").Find(&ifaces).Error; err != nil {
		return err
	}
	// Interface NetBox ids are unique only together with the device VM flag.
	// A physical interface and a VM interface can share an id, so match on
	// the assigned object type as well.
	phys := map[uint]models.Interface{}
	virt := map[uint]models.Interface{}
	var devices []models.Device
	if err := db.Select("id", "vm").Find(&devices).Error; err != nil {
		return err
	}
	vmDev := map[uint]bool{}
	for _, d := range devices {
		vmDev[d.ID] = d.VM
	}
	for _, iface := range ifaces {
		if vmDev[iface.DeviceID] {
			virt[iface.NetboxID] = iface
		} else {
			phys[iface.NetboxID] = iface
		}
	}

	seen := map[uint]struct{}{}
	var created, updated int
	for _, row := range rows {
		kind := ""
		if row.AssignedObjectType != nil {
			kind = *row.AssignedObjectType
		}
		if kind == "ipam.fhrpgroup" {
			continue
		}
		seen[row.ID] = struct{}{}
		var ifaceID uint
		if row.AssignedObjectID != nil {
			switch kind {
			case "dcim.interface":
				ifaceID = phys[*row.AssignedObjectID].ID
			case "virtualization.vminterface":
				ifaceID = virt[*row.AssignedObjectID].ID
			}
		}
		vrf := ""
		if row.VRF != nil {
			vrf = row.VRF.Name
		}
		var existing models.Address
		err := db.Where("netbox_id = ?", row.ID).Take(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err == gorm.ErrRecordNotFound {
			if ifaceID != 0 {
				// Assigned addresses are written by the device sync.
				continue
			}
			addr := models.Address{
				NetboxID:    row.ID,
				InterfaceID: 0,
				Address:     row.Address,
				Status:      string(row.Status),
				Role:        string(row.Role),
				DNSName:     row.DNSName,
				Description: row.Description,
				Comments:    row.Comments,
				VRF:         vrf,
			}
			if err := db.Create(&addr).Error; err != nil {
				return err
			}
			created++
			continue
		}
		changes := map[string]any{
			"status":      string(row.Status),
			"description": row.Description,
			"comments":    row.Comments,
			"dns_name":    row.DNSName,
			"role":        string(row.Role),
			"vrf":         vrf,
			"address":     row.Address,
		}
		if ifaceID == 0 && (kind == "" || (kind != "dcim.interface" && kind != "virtualization.vminterface")) {
			changes["interface_id"] = 0
		}
		if err := db.Model(&existing).Updates(changes).Error; err != nil {
			return err
		}
		updated++
	}
	var stale []models.Address
	if err := db.Where("netbox_id <> 0 AND interface_id = 0").Find(&stale).Error; err != nil {
		return err
	}
	deleted := 0
	for _, addr := range stale {
		if _, ok := seen[addr.NetboxID]; ok {
			continue
		}
		if err := db.Delete(&models.Address{}, addr.ID).Error; err != nil {
			return err
		}
		deleted++
	}
	reporter.Emit(jobevent.Info, "Netbox unassigned addresses: %d new, %d updated, %d deleted", created, updated, deleted)
	return nil
}

func syncIPRanges(db *gorm.DB, nb *netboxtool.NetboxClient, reporter jobevent.Reporter) error {
	rows, err := restListAll[restIPRange](nb, "/api/ipam/ip-ranges/")
	if err != nil {
		return err
	}
	seen := map[uint]struct{}{}
	var created, updated int
	for _, row := range rows {
		seen[row.ID] = struct{}{}
		rec := models.IpamIPRange{
			StartAddress:  row.StartAddress,
			EndAddress:    row.EndAddress,
			Size:          row.Size,
			Status:        string(row.Status),
			Description:   row.Description,
			Comments:      row.Comments,
			MarkPopulated: row.MarkPopulated,
			MarkUtilized:  row.MarkUtilized,
			Source:        models.VRFSourceNetbox,
			NetboxID:      row.ID,
		}
		if row.Role != nil {
			rec.Role = row.Role.Name
		}
		if row.Tenant != nil {
			rec.Tenant = row.Tenant.Name
		}
		if row.VRF != nil {
			rec.VRF = row.VRF.Name
		}
		var existing models.IpamIPRange
		err := db.Where("netbox_id = ?", row.ID).Take(&existing).Error
		if err == gorm.ErrRecordNotFound {
			if err := db.Create(&rec).Error; err != nil {
				return err
			}
			created++
			continue
		}
		if err != nil {
			return err
		}
		rec.ID = existing.ID
		if err := db.Model(&existing).Updates(map[string]any{
			"start_address":  rec.StartAddress,
			"end_address":    rec.EndAddress,
			"size":           rec.Size,
			"vrf":            rec.VRF,
			"status":         rec.Status,
			"role":           rec.Role,
			"description":    rec.Description,
			"comments":       rec.Comments,
			"tenant":         rec.Tenant,
			"mark_populated": rec.MarkPopulated,
			"mark_utilized":  rec.MarkUtilized,
			"source":         rec.Source,
		}).Error; err != nil {
			return err
		}
		updated++
	}
	var existing []models.IpamIPRange
	if err := db.Where("netbox_id <> 0").Find(&existing).Error; err != nil {
		return err
	}
	deleted := 0
	for _, row := range existing {
		if _, ok := seen[row.NetboxID]; ok {
			continue
		}
		if err := db.Delete(&models.IpamIPRange{}, row.ID).Error; err != nil {
			return err
		}
		deleted++
	}
	reporter.Emit(jobevent.Info, "Netbox IP ranges: %d new, %d updated, %d deleted", created, updated, deleted)
	return nil
}

func syncJournals(db *gorm.DB, nb *netboxtool.NetboxClient, reporter jobevent.Reporter, onlyID uint, vm bool) error {
	path := "/api/extras/journal-entries/"
	if onlyID != 0 {
		kind := "dcim.device"
		if vm {
			kind = "virtualization.virtualmachine"
		}
		path += "?assigned_object_type=" + kind + "&assigned_object_id=" + strconv.FormatUint(uint64(onlyID), 10)
	}
	rows, err := restListAll[restJournal](nb, path)
	if err != nil {
		return err
	}
	var devices []models.Device
	q := db.Select("id", "netbox_id", "vm").Where("netbox_id <> 0")
	if onlyID != 0 {
		q = q.Where("netbox_id = ? AND vm = ?", onlyID, vm)
	}
	if err := q.Find(&devices).Error; err != nil {
		return err
	}
	byKey := map[string]uint{}
	for _, d := range devices {
		byKey[deviceKey(d.VM, d.NetboxID)] = d.ID
	}
	seen := map[uint]struct{}{}
	var created, updated int
	for _, row := range rows {
		isVM := row.AssignedObjectType == "virtualization.virtualmachine"
		if row.AssignedObjectType != "dcim.device" && !isVM {
			continue
		}
		deviceID, ok := byKey[deviceKey(isVM, row.AssignedObjectID)]
		if !ok {
			continue
		}
		seen[row.ID] = struct{}{}
		createdAt := row.Created
		entry := models.JournalEntry{
			DeviceID: deviceID,
			NetboxID: row.ID,
			Kind:     string(row.Kind),
			Comments: row.Comments,
			Created:  &createdAt,
		}
		if row.CreatedBy != nil {
			entry.CreatedBy = row.CreatedBy.Name
		}
		var existing models.JournalEntry
		err := db.Where("netbox_id = ?", row.ID).Take(&existing).Error
		if err == gorm.ErrRecordNotFound {
			if err := db.Create(&entry).Error; err != nil {
				return err
			}
			created++
			continue
		}
		if err != nil {
			return err
		}
		if err := db.Model(&existing).Updates(map[string]any{
			"device_id":  entry.DeviceID,
			"kind":       entry.Kind,
			"comments":   entry.Comments,
			"created_by": entry.CreatedBy,
			"created":    entry.Created,
		}).Error; err != nil {
			return err
		}
		updated++
	}
	del := db.Where("netbox_id <> 0")
	if onlyID != 0 {
		var device models.Device
		if err := db.Select("id").Where("netbox_id = ? AND vm = ?", onlyID, vm).Take(&device).Error; err == nil {
			del = del.Where("device_id = ?", device.ID)
		}
	}
	var existing []models.JournalEntry
	if err := del.Find(&existing).Error; err != nil {
		return err
	}
	deleted := 0
	for _, row := range existing {
		if _, ok := seen[row.NetboxID]; ok {
			continue
		}
		if err := db.Delete(&models.JournalEntry{}, row.ID).Error; err != nil {
			return err
		}
		deleted++
	}
	reporter.Emit(jobevent.Info, "Netbox journals: %d new, %d updated, %d deleted", created, updated, deleted)
	return nil
}

func syncImageAttachments(db *gorm.DB, nb *netboxtool.NetboxClient, reporter jobevent.Reporter) error {
	rows, err := restListAll[restImage](nb, "/api/extras/image-attachments/")
	if err != nil {
		return err
	}
	devices := map[string]uint{}
	var devRows []models.Device
	if err := db.Select("id", "netbox_id", "vm").Where("netbox_id <> 0").Find(&devRows).Error; err != nil {
		return err
	}
	for _, d := range devRows {
		devices[deviceKey(d.VM, d.NetboxID)] = d.ID
	}
	racks := map[uint]uint{}
	var rackRows []models.Rack
	if err := db.Select("id", "netbox_id").Where("netbox_id <> 0").Find(&rackRows).Error; err != nil {
		return err
	}
	for _, r := range rackRows {
		racks[r.NetboxID] = r.ID
	}
	sites := map[uint]uint{}
	var siteRows []models.Site
	if err := db.Select("id", "netbox_id").Where("netbox_kind = ? AND netbox_id <> 0", models.SiteNetboxKindSite).Find(&siteRows).Error; err != nil {
		return err
	}
	for _, s := range siteRows {
		sites[s.NetboxID] = s.ID
	}

	seen := map[uint]struct{}{}
	var created, updated int
	for _, row := range rows {
		kind, id, ok := attachmentTarget(row, devices, racks, sites)
		if !ok {
			continue
		}
		seen[row.ID] = struct{}{}
		rec := models.ImageAttachment{
			ObjectKind:  kind,
			ObjectID:    id,
			NetboxID:    row.ID,
			Name:        row.Name,
			ImageURL:    row.Image,
			ImageHeight: row.ImageHeight,
			ImageWidth:  row.ImageWidth,
		}
		var existing models.ImageAttachment
		err := db.Where("netbox_id = ?", row.ID).Take(&existing).Error
		if err == gorm.ErrRecordNotFound {
			if err := db.Create(&rec).Error; err != nil {
				return err
			}
			created++
			continue
		}
		if err != nil {
			return err
		}
		if err := db.Model(&existing).Updates(map[string]any{
			"object_kind":  rec.ObjectKind,
			"object_id":    rec.ObjectID,
			"name":         rec.Name,
			"image_url":    rec.ImageURL,
			"image_height": rec.ImageHeight,
			"image_width":  rec.ImageWidth,
		}).Error; err != nil {
			return err
		}
		updated++
	}
	var existing []models.ImageAttachment
	if err := db.Where("netbox_id <> 0").Find(&existing).Error; err != nil {
		return err
	}
	deleted := 0
	for _, row := range existing {
		if _, ok := seen[row.NetboxID]; ok {
			continue
		}
		if err := db.Delete(&models.ImageAttachment{}, row.ID).Error; err != nil {
			return err
		}
		deleted++
	}
	reporter.Emit(jobevent.Info, "Netbox image attachments: %d new, %d updated, %d deleted", created, updated, deleted)
	return nil
}

func attachmentTarget(row restImage, devices map[string]uint, racks, sites map[uint]uint) (string, uint, bool) {
	switch row.ObjectType {
	case "dcim.device":
		id, ok := devices[deviceKey(false, row.ObjectID)]
		return models.AttachmentDevice, id, ok
	case "virtualization.virtualmachine":
		id, ok := devices[deviceKey(true, row.ObjectID)]
		return models.AttachmentDevice, id, ok
	case "dcim.rack":
		id, ok := racks[row.ObjectID]
		return models.AttachmentRack, id, ok
	case "dcim.site":
		id, ok := sites[row.ObjectID]
		return models.AttachmentSite, id, ok
	default:
		return "", 0, false
	}
}

func resolveVMHosts(db *gorm.DB) error {
	var hosts []models.Device
	if err := db.Select("id", "netbox_id").Where("vm = ? AND netbox_id <> 0", false).Find(&hosts).Error; err != nil {
		return err
	}
	byNB := map[uint]uint{}
	for _, h := range hosts {
		byNB[h.NetboxID] = h.ID
	}
	var vms []models.Device
	if err := db.Select("id", "host_netbox_id").Where("vm = ? AND host_netbox_id <> 0", true).Find(&vms).Error; err != nil {
		return err
	}
	for _, vm := range vms {
		hostID := byNB[vm.HostNetboxID]
		if err := db.Model(&models.Device{}).Where("id = ?", vm.ID).Update("host_device_id", hostID).Error; err != nil {
			return err
		}
	}
	return nil
}

func deviceKey(vm bool, netboxID uint) string {
	if vm {
		return "vm:" + strconv.FormatUint(uint64(netboxID), 10)
	}
	return "dev:" + strconv.FormatUint(uint64(netboxID), 10)
}

func named(n *restNamed) string {
	if n == nil {
		return ""
	}
	return n.Name
}
