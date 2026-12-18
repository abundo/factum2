package becs

import (
	"testing"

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

func TestApplyFactumDevicesUpsertsByOID(t *testing.T) {
	db := testDB(t)
	devices := []*Device{{
		OID:       3641645,
		ShortName: "pe1",
		Enabled:   true,
		Interfaces: map[string]*Interface{
			"gi1": {Name: "gi1", Enabled: true, Prefix4: []Prefix{{Address: "10.0.0.1/30"}}},
		},
	}}
	if _, err := ApplyFactumDevices(db, devices, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyFactumDevices(db, devices, false); err != nil {
		t.Fatal(err)
	}
	var rows []models.Device
	if err := db.Where("cf_source = ?", "becs:3641645").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].NetboxID != 0 || rows[0].Name != "pe1" {
		t.Fatalf("devices = %+v", rows)
	}
	var addrs []models.Address
	if err := db.Find(&addrs).Error; err != nil {
		t.Fatal(err)
	}
	if len(addrs) != 1 || addrs[0].Address != "10.0.0.1/30" {
		t.Fatalf("addresses = %+v", addrs)
	}
}
