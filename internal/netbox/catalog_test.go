package netbox

import (
	"testing"

	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
)

func TestSyncDeviceUpsertsCatalog(t *testing.T) {
	db := newImportTestDB(t)

	if _, err := syncDevice(db, &netboxtool.NBDevice{
		NetboxID:       10,
		Name:           "sw1",
		Manufacturer:   "Arista",
		ManufacturerID: 3,
		ModelName:      "DCS-7050",
		ModelID:        8,
		Platform:       "eos",
		PlatformID:     4,
		Status:         "active",
		CfSource:       "netbox",
	}, nil); err != nil {
		t.Fatal(err)
	}

	var mfr models.Manufacturer
	if err := db.Where("slug = ?", "arista").First(&mfr).Error; err != nil {
		t.Fatalf("manufacturer: %v", err)
	}
	if mfr.Source != "netbox" || mfr.NetboxID != 3 || mfr.Name != "Arista" {
		t.Fatalf("manufacturer = %+v", mfr)
	}
	var dt models.DeviceType
	if err := db.Where("model = ?", "DCS-7050").First(&dt).Error; err != nil {
		t.Fatalf("device type: %v", err)
	}
	if dt.ManufacturerID != mfr.ID || dt.Source != "netbox" || dt.NetboxID != 8 {
		t.Fatalf("device type = %+v", dt)
	}
	var plat models.Platform
	if err := db.Where("slug = ?", "eos").First(&plat).Error; err != nil {
		t.Fatalf("platform: %v", err)
	}
	if plat.Source != "netbox" || plat.NetboxID != 4 {
		t.Fatalf("platform = %+v", plat)
	}

	// Second sync of the same NetBox objects is idempotent.
	if _, err := syncDevice(db, &netboxtool.NBDevice{
		NetboxID:       10,
		Name:           "sw1",
		Manufacturer:   "Arista",
		ManufacturerID: 3,
		ModelName:      "DCS-7050",
		ModelID:        8,
		Platform:       "eos",
		PlatformID:     4,
		Status:         "active",
		CfSource:       "netbox",
	}, nil); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&models.Manufacturer{}).Count(&n)
	if n != 1 {
		t.Fatalf("manufacturers = %d, want 1", n)
	}
}

func TestSyncDeviceVMFlag(t *testing.T) {
	db := newImportTestDB(t)

	if _, err := syncDevice(db, &netboxtool.NBDevice{
		VM:             true,
		NetboxID:       5,
		Name:           "vm1",
		Manufacturer:   "Generic",
		ManufacturerID: 1,
		ModelName:      "virt",
		ModelID:        2,
		Status:         "active",
		CfSource:       "netbox",
	}, nil); err != nil {
		t.Fatal(err)
	}
	var dev models.Device
	if err := db.Where("name = ?", "vm1").First(&dev).Error; err != nil {
		t.Fatal(err)
	}
	if !dev.VM {
		t.Fatal("synced virtual machine has vm=false")
	}
	var dt models.DeviceType
	if err := db.Where("model = ?", "virt").First(&dt).Error; err != nil {
		t.Fatal(err)
	}
	if !dt.VM {
		t.Fatal("device type imported from a virtual machine has vm=false")
	}

	// A later physical import of the same NetBox device type clears the flag.
	if _, err := syncDevice(db, &netboxtool.NBDevice{
		NetboxID:       10,
		Name:           "sw1",
		Manufacturer:   "Generic",
		ManufacturerID: 1,
		ModelName:      "virt",
		ModelID:        2,
		Status:         "active",
		CfSource:       "netbox",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&dt, dt.ID).Error; err != nil {
		t.Fatal(err)
	}
	if dt.VM {
		t.Fatal("physical device sync left device type vm=true")
	}
	if err := db.Where("name = ?", "vm1").First(&dev).Error; err != nil {
		t.Fatal(err)
	}
	if !dev.VM {
		t.Fatal("physical sync cleared the virtual machine's own vm flag")
	}

	// A Factum-only type keeps the flag when it is not claimed by a NetBox id.
	local := models.DeviceType{
		ManufacturerID: dt.ManufacturerID,
		Model:          "local-vm",
		Slug:           "local-vm",
		VM:             true,
		Source:         "factum",
	}
	if err := db.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := upsertDeviceType(db, local.ManufacturerID, "local-vm", 0, false); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&local, local.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !local.VM || local.Source != "factum" {
		t.Fatalf("factum device type = %+v, want vm kept", local)
	}
}

func TestUpsertManufacturerAdoptsFactumSlug(t *testing.T) {
	db := newImportTestDB(t)
	local := models.Manufacturer{Name: "Arista", Slug: "arista", Source: "factum"}
	if err := db.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	got, err := upsertManufacturer(db, "Arista", 99)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != local.ID {
		t.Fatalf("id = %d, want adopted %d", got.ID, local.ID)
	}
	if got.Source != "netbox" || got.NetboxID != 99 {
		t.Fatalf("got = %+v", got)
	}
}

func TestUpsertInterfaceTemplatesAdoptsNameAndKeepsLocal(t *testing.T) {
	db := newImportTestDB(t)
	mfr := models.Manufacturer{Name: "Arista", Slug: "arista", Source: "factum"}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "DCS-7050", Slug: "dcs-7050", Source: "factum"}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	local := models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Ethernet1", Type: "1000base-t", Source: "factum"}
	extra := models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Loopback0", Type: "virtual", Source: "factum"}
	if err := db.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&extra).Error; err != nil {
		t.Fatal(err)
	}

	if err := upsertInterfaceTemplates(db, dt.ID, []netboxtool.NetboxInterfaceTemplate{
		{ID: 11, Name: "Ethernet1", Type: "10gbase-x-sfpp", Description: "uplink"},
		{ID: 12, Name: "Management1", Type: "1000base-t"},
	}); err != nil {
		t.Fatal(err)
	}

	var rows []models.InterfaceTemplate
	if err := db.Where("device_type_id = ?", dt.ID).Order("name").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("templates = %d, want 3 (adopted + new + local extra): %+v", len(rows), rows)
	}
	byName := map[string]models.InterfaceTemplate{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	eth := byName["Ethernet1"]
	if eth.ID != local.ID || eth.Source != "netbox" || eth.NetboxID != 11 || eth.Type != "10gbase-x-sfpp" {
		t.Fatalf("Ethernet1 = %+v, want adopted local id %d", eth, local.ID)
	}
	if byName["Loopback0"].Source != "factum" {
		t.Fatalf("Loopback0 should stay factum: %+v", byName["Loopback0"])
	}
	if byName["Management1"].Source != "netbox" || byName["Management1"].NetboxID != 12 {
		t.Fatalf("Management1 = %+v", byName["Management1"])
	}

	if err := upsertInterfaceTemplates(db, dt.ID, []netboxtool.NetboxInterfaceTemplate{
		{ID: 11, Name: "Ethernet1", Type: "10gbase-x-sfpp"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("device_type_id = ?", dt.ID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	byName = map[string]models.InterfaceTemplate{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	if _, ok := byName["Management1"]; ok {
		t.Fatal("Management1 should be removed after leaving the NetBox payload")
	}
	if byName["Loopback0"].Source != "factum" {
		t.Fatal("local extra template was deleted")
	}
}

type fakeDeviceTypeSrc struct {
	detail *netboxtool.NetboxDeviceTypeDetail
	err    error
}

func (f fakeDeviceTypeSrc) GetDeviceType(string, string) (*netboxtool.NetboxDeviceTypeDetail, error) {
	return f.detail, f.err
}

func TestSyncDeviceTypeTemplates(t *testing.T) {
	db := newImportTestDB(t)
	mfr := models.Manufacturer{Name: "Arista", Slug: "arista", Source: "netbox"}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "DCS-7050", Slug: "dcs-7050", Source: "netbox"}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	src := fakeDeviceTypeSrc{detail: &netboxtool.NetboxDeviceTypeDetail{
		Interfaces: []netboxtool.NetboxInterfaceTemplate{{ID: 3, Name: "Ethernet1", Type: "1000base-t"}},
	}}
	if err := syncDeviceTypeTemplates(db, src, []*netboxtool.NBDevice{
		{Manufacturer: "Arista", ModelName: "DCS-7050"},
		{Manufacturer: "Arista", ModelName: "DCS-7050"},
	}); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&models.InterfaceTemplate{}).Count(&n)
	if n != 1 {
		t.Fatalf("templates = %d, want 1 (deduped)", n)
	}
}

func TestSyncDeviceTypeDefaultPlatform(t *testing.T) {
	db := newImportTestDB(t)
	mfr := models.Manufacturer{Name: "Arista", Slug: "arista", Source: "netbox"}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{ManufacturerID: mfr.ID, Model: "DCS-7050", Slug: "dcs-7050", Source: "netbox", NetboxID: 12}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	local := models.Platform{Name: "Arista EOS", Slug: "arista-eos", Source: "factum"}
	if err := db.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	src := fakeDeviceTypeSrc{detail: &netboxtool.NetboxDeviceTypeDetail{
		DefaultPlatform: &netboxtool.NetboxPlatform{ID: 9, Name: "Arista EOS"},
	}}
	devices := []*netboxtool.NBDevice{{Manufacturer: "Arista", ModelName: "DCS-7050"}}
	if err := syncDeviceTypeTemplates(db, src, devices); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&dt, dt.ID).Error; err != nil {
		t.Fatal(err)
	}
	if dt.PlatformID != local.ID {
		t.Fatalf("platform_id = %d, want adopted %d", dt.PlatformID, local.ID)
	}
	var plat models.Platform
	if err := db.First(&plat, local.ID).Error; err != nil {
		t.Fatal(err)
	}
	if plat.NetboxID != 9 || plat.Source != "netbox" || plat.Slug != "arista-eos" {
		t.Fatalf("platform = %+v", plat)
	}

	src.detail.DefaultPlatform = nil
	if err := syncDeviceTypeTemplates(db, src, devices); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&dt, dt.ID).Error; err != nil {
		t.Fatal(err)
	}
	if dt.PlatformID != 0 {
		t.Fatalf("platform_id = %d after NetBox cleared the default, want 0", dt.PlatformID)
	}
	if err := db.First(&plat, local.ID).Error; err != nil {
		t.Fatal("clearing the device-type default deleted the platform row")
	}
}

func TestUpsertPlatformKeepsCustomSlug(t *testing.T) {
	db := newImportTestDB(t)
	row := models.Platform{
		Name:           "Arista EOS",
		Slug:           "eos",
		Source:         "netbox",
		NetboxID:       4,
		ManufacturerID: 7,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	got, err := upsertPlatform(db, "Arista EOS", 4)
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != "eos" || got.ManufacturerID != 7 || got.NetboxID != 4 || got.Source != "netbox" {
		t.Fatalf("custom slug overwritten: %+v", got)
	}

	auto := models.Platform{Name: "Juniper Junos", Slug: "juniper-junos", Source: "netbox", NetboxID: 5}
	if err := db.Create(&auto).Error; err != nil {
		t.Fatal(err)
	}
	got, err = upsertPlatform(db, "Junos", 5)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Junos" || got.Slug != "junos" {
		t.Fatalf("generated slug should follow a NetBox rename: %+v", got)
	}
}
