package inventory

import (
	"net/netip"
	"testing"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := util.MigrateDatabase(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestApplyKeepsTemplateAndPrimary(t *testing.T) {
	db := testDB(t)
	dt := models.DeviceType{Model: "sw", Slug: "sw"}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Ethernet1", Type: "1000base-t"}).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "r1", CfSource: "factum", DeviceTypeID: dt.ID, CfMonitorGrafana: true, Site: "lab"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	eth := models.Interface{DeviceID: dev.ID, Name: "Ethernet1", Type: "1000base-t"}
	loop := models.Interface{DeviceID: dev.ID, Name: "Loopback0", Type: "virtual"}
	gone := models.Interface{DeviceID: dev.ID, Name: "Vlan9", Type: "virtual"}
	if err := db.Create(&eth).Error; err != nil || db.Create(&loop).Error != nil || db.Create(&gone).Error != nil {
		t.Fatal("interfaces")
	}
	primary := models.Address{InterfaceID: loop.ID, Address: "10.0.0.1/32"}
	if err := db.Create(&primary).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&dev).Updates(map[string]any{
		"primary_ipv4": primary.Address, "primary_ipv4_id": primary.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	parent := models.Interface{DeviceID: dev.ID, Name: "Ethernet2", Type: "1000base-t"}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}

	live := []drivers.Interface{
		{Name: "Ethernet2", Type: "1000base-t", Description: "uplink"},
		{
			Name: "Vlan10", Type: "virtual", Parent: "Ethernet2",
			Bridge: "br0", BridgeKnown: true, Lag: "ae1", LagKnown: true,
		},
		{Name: "br0", Type: "bridge"},
		{Name: "ae1", Type: "lag"},
	}
	if err := ApplyDevice(db, dev.ID, live, ""); err != nil {
		t.Fatal(err)
	}

	var rows []models.Interface
	if err := db.Where("device_id = ?", dev.ID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	byName := map[string]models.Interface{}
	for _, row := range rows {
		byName[row.Name] = row
	}
	if _, ok := byName["Ethernet1"]; !ok {
		t.Fatal("template port Ethernet1 was deleted")
	}
	if _, ok := byName["Loopback0"]; !ok {
		t.Fatal("primary interface Loopback0 was deleted")
	}
	if _, ok := byName["Vlan9"]; ok {
		t.Fatal("Vlan9 should have been deleted")
	}
	sub := byName["Vlan10"]
	if sub.ParentInterfaceID != byName["Ethernet2"].ID || sub.BridgeInterfaceID != byName["br0"].ID || sub.LagInterfaceID != byName["ae1"].ID {
		t.Fatalf("factum links = parent %d bridge %d lag %d", sub.ParentInterfaceID, sub.BridgeInterfaceID, sub.LagInterfaceID)
	}
	if sub.ParentID != 0 || sub.BridgeID != 0 || sub.LagID != 0 || sub.NetboxID != 0 {
		t.Fatalf("netbox ids were set on a local interface: %+v", sub)
	}
	var again models.Device
	if err := db.First(&again, dev.ID).Error; err != nil {
		t.Fatal(err)
	}
	if again.Site != "lab" || !again.CfMonitorGrafana {
		t.Fatalf("device row changed: site %q grafana %v", again.Site, again.CfMonitorGrafana)
	}
}

func TestEnsureCableOnce(t *testing.T) {
	db := testDB(t)
	a := models.Device{Name: "a", CfSource: "factum"}
	b := models.Device{Name: "b", CfSource: "factum"}
	if err := db.Create(&a).Error; err != nil || db.Create(&b).Error != nil {
		t.Fatal("devices")
	}
	ia := models.Interface{DeviceID: a.ID, Name: "eth0"}
	ib := models.Interface{DeviceID: b.ID, Name: "eth0"}
	if err := db.Create(&ia).Error; err != nil || db.Create(&ib).Error != nil {
		t.Fatal("ifaces")
	}
	if err := EnsureCable(db, ia.ID, ib.ID); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCable(db, ib.ID, ia.ID); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&models.Connection{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("cables = %d", n)
	}
	var cable models.Connection
	if err := db.First(&cable).Error; err != nil {
		t.Fatal(err)
	}
	if cable.NetboxID != 0 {
		t.Fatalf("netbox_id = %d", cable.NetboxID)
	}
	if err := EnsureCableByName(db, a.ID, "missing", b.ID, "eth0"); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.Connection{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("unknown neighbor created a cable, count %d", n)
	}
}

func TestApplyPrefixInNamespace(t *testing.T) {
	db := testDB(t)
	view, err := ipam.CreateNamespace(db, "discovery", "")
	if err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "r1", CfSource: "factum"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	pfx := netip.MustParsePrefix("10.1.0.1/30")
	live := []drivers.Interface{{
		Name: "eth0", Type: "1000base-t",
		IPAddresses: []drivers.InterfaceAddress{{Address: pfx, VRF: "cust"}},
	}}
	if err := ApplyDevice(db, dev.ID, live, view.Name); err != nil {
		t.Fatal(err)
	}
	if err := ApplyDevice(db, dev.ID, live, view.Name); err != nil {
		t.Fatal(err)
	}
	var prefixes []models.IpamPrefix
	if err := db.Where("namespace_id = ?", view.ID).Find(&prefixes).Error; err != nil {
		t.Fatal(err)
	}
	if len(prefixes) != 1 || prefixes[0].Prefix != "10.1.0.0/30" {
		t.Fatalf("prefixes = %+v", prefixes)
	}
}

func TestDetachKeepsFactumLinks(t *testing.T) {
	db := testDB(t)
	site := models.Site{Name: "lab", Source: models.SiteSourceNetbox, NetboxKind: models.SiteNetboxKindSite, NetboxID: 4}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "r1", CfSource: "netbox", NetboxID: 9, SiteID: site.ID, Site: site.Name}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	parent := models.Interface{DeviceID: dev.ID, Name: "Ethernet1", NetboxID: 3}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	child := models.Interface{
		DeviceID: dev.ID, Name: "Ethernet1.10", NetboxID: 8,
		ParentID: 3, ParentInterfaceID: parent.ID, CableID: 11,
	}
	if err := db.Create(&child).Error; err != nil {
		t.Fatal(err)
	}
	if err := DetachDevice(db, dev.ID); err != nil {
		t.Fatal(err)
	}
	var got models.Interface
	if err := db.First(&got, child.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.NetboxID != 0 || got.ParentID != 0 || got.CableID != 0 {
		t.Fatalf("netbox ids remain: %+v", got)
	}
	if got.ParentInterfaceID != parent.ID {
		t.Fatalf("parent_interface_id = %d", got.ParentInterfaceID)
	}
	var device models.Device
	if err := db.First(&device, dev.ID).Error; err != nil {
		t.Fatal(err)
	}
	if device.CfSource != "factum" || device.NetboxID != 0 {
		t.Fatalf("device = %+v", device)
	}
	var gotSite models.Site
	if err := db.First(&gotSite, site.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSite.Source != models.SiteSourceFactum || gotSite.NetboxID != 0 {
		t.Fatalf("site = %+v", gotSite)
	}
}
