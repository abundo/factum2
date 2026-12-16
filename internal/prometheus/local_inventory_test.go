package prometheus

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/inventory"
	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestLocalInventoryRendersPrometheusTarget(t *testing.T) {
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
	off := false
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxEnabled = &off
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}

	dev := models.Device{
		Name: "edge-1", Enabled: true, CfSource: "factum",
		CfMonitorGrafana: true, Status: "active",
	}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	peer := models.Device{Name: "edge-2", Enabled: true, CfSource: "factum"}
	if err := db.Create(&peer).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ipam.CreateNamespace(db, "discovery", ""); err != nil {
		t.Fatal(err)
	}
	live := []drivers.Interface{{
		Name: "Ethernet1", Type: "1000base-t",
		IPAddresses: []drivers.InterfaceAddress{{
			Address: netip.MustParsePrefix("10.9.0.1/30"),
		}},
	}}
	if err := inventory.ApplyDevice(db, dev.ID, live, "discovery"); err != nil {
		t.Fatal(err)
	}
	if err := inventory.ApplyDevice(db, peer.ID, []drivers.Interface{{
		Name: "Ethernet1", Type: "1000base-t",
	}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := inventory.EnsureCableByName(db, dev.ID, "Ethernet1", peer.ID, "Ethernet1"); err != nil {
		t.Fatal(err)
	}
	var cables int64
	if err := db.Model(&models.Connection{}).Count(&cables).Error; err != nil {
		t.Fatal(err)
	}
	if cables != 1 {
		t.Fatalf("cables = %d", cables)
	}

	if err := db.First(&dev, dev.ID).Error; err != nil {
		t.Fatal(err)
	}
	var addr models.Address
	if err := db.Where("address = ?", "10.9.0.1/30").First(&addr).Error; err != nil {
		t.Fatal(err)
	}
	dev.PrimaryIPv4 = addr.Address
	dev.PrimaryIPv4ID = addr.ID

	path := filepath.Join(t.TempDir(), "snmp.json")
	n, err := testClient(path).Prometheus.SaveTargets(path, []*models.Device{&dev})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("targets = %d", n)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []fileSDTarget
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Targets[0] != "10.9.0.1" {
		t.Fatalf("payload = %s", raw)
	}
}
