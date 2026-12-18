// Package inventory writes the columns device-sync owns onto Factum
// rows: interfaces, addresses, VRFs, prefixes, and direct cables.
// It does not save the device row, so a NetBox edit of the site, role,
// or a monitor flag stays until the next NetBox sync.
package inventory

import (
	"errors"
	"strings"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ApplyDevice reconciles deviceID's interfaces and addresses with live.
// Template port names are kept even when live does not list them. An
// interface that holds the device primary address is not deleted.
// An empty live list does not delete anything: a failed read must not
// wipe the device.
//
// namespace is the IPAM namespace discovered prefixes are ensured in.
// Empty skips prefixes. Host routes (/32 and /128) are skipped.
// Parent, bridge, and LAG are stored in the Factum id columns.
// parent_id, bridge_id, and lag_id are left as they are.
func ApplyDevice(db *gorm.DB, deviceID uint, live []drivers.Interface, namespace string) error {
	var device models.Device
	if err := db.First(&device, deviceID).Error; err != nil {
		return err
	}
	var existing []models.Interface
	if err := db.Where("device_id = ?", deviceID).Preload("Addresses").Find(&existing).Error; err != nil {
		return err
	}
	templates, err := templateNames(db, device.DeviceTypeID)
	if err != nil {
		return err
	}

	byName := map[string]*models.Interface{}
	byFold := map[string]*models.Interface{}
	for i := range existing {
		row := &existing[i]
		byName[row.Name] = row
		byFold[strings.ToLower(row.Name)] = row
	}

	liveByName := map[string]drivers.Interface{}
	for _, iface := range live {
		name := strings.TrimSpace(iface.Name)
		if name == "" {
			continue
		}
		iface.Name = name
		liveByName[name] = iface
	}

	if len(liveByName) > 0 {
		for _, row := range existing {
			if _, ok := liveByName[row.Name]; ok {
				continue
			}
			if _, ok := templates[row.Name]; ok {
				continue
			}
			if holdsPrimary(&device, &row) {
				continue
			}
			if err := deleteInterface(db, row.ID); err != nil {
				return err
			}
		}
	}

	for _, iface := range liveByName {
		row := byName[iface.Name]
		if row == nil {
			row = byFold[strings.ToLower(iface.Name)]
		}
		if row == nil {
			created := models.Interface{
				DeviceID:    deviceID,
				Name:        iface.Name,
				Description: iface.Description,
				Type:        iface.Type,
				VRF:         iface.VRF,
				Enabled:     true,
			}
			if err := db.Create(&created).Error; err != nil {
				return err
			}
			byName[iface.Name] = &created
			continue
		}
		updates := map[string]any{
			"name":        iface.Name,
			"description": iface.Description,
			"type":        iface.Type,
			"vrf":         iface.VRF,
		}
		if err := db.Model(&models.Interface{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			return err
		}
		row.Name = iface.Name
		byName[iface.Name] = row
	}

	if err := db.Where("device_id = ?", deviceID).Find(&existing).Error; err != nil {
		return err
	}
	idByName := map[string]uint{}
	for i := range existing {
		idByName[existing[i].Name] = existing[i].ID
		idByName[strings.ToLower(existing[i].Name)] = existing[i].ID
	}
	for _, iface := range liveByName {
		id := idByName[iface.Name]
		if id == 0 {
			continue
		}
		parentID := factumIfaceID(idByName, iface.Parent)
		bridgeID := uint(0)
		if iface.BridgeKnown {
			bridgeID = factumIfaceID(idByName, iface.Bridge)
		}
		lagID := uint(0)
		if iface.LagKnown {
			lagID = factumIfaceID(idByName, iface.Lag)
		}
		updates := map[string]any{}
		if iface.Parent != "" || parentID != 0 {
			updates["parent_interface_id"] = parentID
		}
		if iface.BridgeKnown {
			updates["bridge_interface_id"] = bridgeID
		}
		if iface.LagKnown {
			updates["lag_interface_id"] = lagID
		}
		if len(updates) == 0 {
			continue
		}
		if err := db.Model(&models.Interface{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
	}

	if err := db.Where("device_id = ?", deviceID).Preload("Addresses").Find(&existing).Error; err != nil {
		return err
	}
	current := map[string]*models.Interface{}
	for i := range existing {
		current[existing[i].Name] = &existing[i]
	}
	for _, iface := range liveByName {
		row := current[iface.Name]
		if row == nil {
			continue
		}
		if err := reconcileAddresses(db, &device, row, iface.IPAddresses); err != nil {
			return err
		}
	}

	if strings.TrimSpace(namespace) == "" || len(liveByName) == 0 {
		return nil
	}
	return ensurePrefixes(db, namespace, live)
}

func factumIfaceID(idByName map[string]uint, name string) uint {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0
	}
	if id := idByName[name]; id != 0 {
		return id
	}
	return idByName[strings.ToLower(name)]
}

func templateNames(db *gorm.DB, deviceTypeID uint) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	if deviceTypeID == 0 {
		return out, nil
	}
	var rows []models.InterfaceTemplate
	if err := db.Where("device_type_id = ?", deviceTypeID).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.Name] = struct{}{}
	}
	return out, nil
}

func holdsPrimary(device *models.Device, iface *models.Interface) bool {
	for _, addr := range iface.Addresses {
		if addr.ID != 0 && (addr.ID == device.PrimaryIPv4ID || addr.ID == device.PrimaryIPv6ID) {
			return true
		}
	}
	return false
}

func deleteInterface(db *gorm.DB, id uint) error {
	if err := db.Where("interface_id = ?", id).Delete(&models.Address{}).Error; err != nil {
		return err
	}
	if err := db.Where("interface_a_id = ? OR interface_b_id = ?", id, id).Delete(&models.Connection{}).Error; err != nil {
		return err
	}
	return db.Delete(&models.Interface{}, id).Error
}

func reconcileAddresses(db *gorm.DB, device *models.Device, iface *models.Interface, live []drivers.InterfaceAddress) error {
	want := map[string]drivers.InterfaceAddress{}
	for _, addr := range live {
		key := addr.Address.String()
		if key == "" || !addr.Address.IsValid() {
			continue
		}
		want[key] = addr
	}
	have := map[string]models.Address{}
	for _, addr := range iface.Addresses {
		have[addr.Address] = addr
	}
	for key, addr := range have {
		if _, ok := want[key]; ok {
			continue
		}
		if addr.ID == device.PrimaryIPv4ID || addr.ID == device.PrimaryIPv6ID {
			continue
		}
		if err := db.Delete(&models.Address{}, addr.ID).Error; err != nil {
			return err
		}
	}
	for key, addr := range want {
		if row, ok := have[key]; ok {
			if err := db.Model(&models.Address{}).Where("id = ?", row.ID).Updates(map[string]any{
				"vrf": addr.VRF,
			}).Error; err != nil {
				return err
			}
			continue
		}
		row := models.Address{
			InterfaceID: iface.ID,
			Address:     key,
			VRF:         addr.VRF,
		}
		if err := db.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensurePrefixes(db *gorm.DB, namespace string, live []drivers.Interface) error {
	var ns models.IpamNamespace
	err := db.Where("name = ?", strings.TrimSpace(namespace)).First(&ns).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	seen := map[string]string{}
	for _, iface := range live {
		vrfName := strings.TrimSpace(iface.VRF)
		if vrfName == "" {
			vrfName = "default"
		}
		for _, addr := range iface.IPAddresses {
			network := addr.Address.Masked()
			if !network.IsValid() {
				continue
			}
			bits := network.Bits()
			if (network.Addr().Is4() && bits == 32) || (network.Addr().Is6() && bits == 128) {
				continue
			}
			vrf := addr.VRF
			if strings.TrimSpace(vrf) == "" {
				vrf = vrfName
			}
			seen[network.String()] = vrf
		}
	}
	for prefix, vrfName := range seen {
		vrf, err := ensureVRF(db, ns.ID, vrfName)
		if err != nil {
			return err
		}
		if _, err := ipam.Allocate(db, ns.ID, vrf.ID, prefix, "", ipam.PrefixDHCP{}); err != nil {
			var se *ipam.StatusError
			if errors.As(err, &se) && (se.Status == 409) {
				continue
			}
			return err
		}
	}
	return nil
}

func ensureVRF(db *gorm.DB, namespaceID uint, name string) (*models.IpamVRF, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "default"
	}
	var row models.IpamVRF
	err := db.Where("namespace_id = ? AND LOWER(name) = LOWER(?)", namespaceID, name).First(&row).Error
	if err == nil {
		return &row, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row = models.IpamVRF{
		NamespaceID: namespaceID,
		Name:        name,
		IsDefault:   strings.EqualFold(name, "default"),
		Source:      models.VRFSourceFactum,
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// EnsureCable inserts one Factum connection between the two interfaces
// when none exists. A second call does not add another row. netbox_id
// stays 0. Unknown interface ids return an error.
func EnsureCable(db *gorm.DB, interfaceA, interfaceB uint) error {
	if interfaceA == 0 || interfaceB == 0 || interfaceA == interfaceB {
		return nil
	}
	var n int64
	if err := db.Model(&models.Connection{}).Where(
		"(interface_a_id = ? AND interface_b_id = ?) OR (interface_a_id = ? AND interface_b_id = ?)",
		interfaceA, interfaceB, interfaceB, interfaceA,
	).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	var a, b models.Interface
	if err := db.First(&a, interfaceA).Error; err != nil {
		return err
	}
	if err := db.First(&b, interfaceB).Error; err != nil {
		return err
	}
	return db.Create(&models.Connection{
		DeviceAID:    a.DeviceID,
		InterfaceAID: a.ID,
		DeviceBID:    b.DeviceID,
		InterfaceBID: b.ID,
	}).Error
}

// EnsureCableByName resolves interface names on two devices and ensures
// one cable. A missing name is ignored: an LLDP neighbor whose port is
// not in Factum yet does not fail the run.
func EnsureCableByName(db *gorm.DB, deviceA uint, nameA string, deviceB uint, nameB string) error {
	a, err := interfaceByName(db, deviceA, nameA)
	if err != nil || a == nil {
		return err
	}
	b, err := interfaceByName(db, deviceB, nameB)
	if err != nil || b == nil {
		return err
	}
	return EnsureCable(db, a.ID, b.ID)
}

func interfaceByName(db *gorm.DB, deviceID uint, name string) (*models.Interface, error) {
	name = strings.TrimSpace(name)
	if deviceID == 0 || name == "" {
		return nil, nil
	}
	var rows []models.Interface
	if err := db.Where("device_id = ?", deviceID).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].Name == name || strings.EqualFold(rows[i].Name, name) {
			return &rows[i], nil
		}
	}
	return nil, nil
}
