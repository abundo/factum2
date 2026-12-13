package monitor

import (
	"context"
	"testing"

	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestReconcileTargetsIPv6(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:reconcile?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	dev := models.Device{
		Name:             "v6",
		PrimaryIPv6:      "2001:db8::10/128",
		SNMPCommunity:    "public",
		CfMonitorGrafana: true,
	}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	n, err := ReconcileTargets(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("n=%d", n)
	}
	var target models.MonitorTarget
	if err := db.Where("resource_id = ?", dev.ID).First(&target).Error; err != nil {
		t.Fatal(err)
	}
	if target.Address != "2001:db8::10" {
		t.Fatalf("address %q", target.Address)
	}
	var check models.MonitorCheck
	if err := db.Where("target_id = ?", target.ID).First(&check).Error; err != nil {
		t.Fatal(err)
	}
	var asgn models.MonitorAssignment
	if err := db.Where("check_id = ?", check.ID).First(&asgn).Error; err != nil {
		t.Fatal(err)
	}
	if asgn.CollectorID != localCollectorID {
		t.Fatalf("%+v", asgn)
	}
}
