package monitor

import (
	"context"
	"testing"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func opsDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedAssignment(t *testing.T, db *gorm.DB, collector string) models.MonitorAssignment {
	t.Helper()
	target := models.MonitorTarget{ResourceKind: "device", ResourceID: 1, Address: "10.0.0.1", Enabled: true}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	check := models.MonitorCheck{TargetID: target.ID, CheckType: "snmp_ifmib", Enabled: true}
	if err := db.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	lease := time.Now().UTC().Add(time.Hour)
	asgn := models.MonitorAssignment{CheckID: check.ID, CollectorID: collector, LeaseUntil: &lease, Epoch: 1}
	if err := db.Create(&asgn).Error; err != nil {
		t.Fatal(err)
	}
	return asgn
}

func TestDrainCollectorClearsLease(t *testing.T) {
	db := opsDB(t)
	asgn := seedAssignment(t, db, "site-a")
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	n, err := DrainCollector(context.Background(), db, "site-a", now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("drained %d", n)
	}
	var got models.MonitorAssignment
	if err := db.First(&got, asgn.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.LeaseUntil == nil || !got.LeaseUntil.Before(now) {
		t.Fatalf("lease_until %+v", got.LeaseUntil)
	}
	if got.Epoch != 2 {
		t.Fatalf("epoch %d", got.Epoch)
	}
}

func TestReassignAssignmentsMoves(t *testing.T) {
	db := opsDB(t)
	asgn := seedAssignment(t, db, "site-a")
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	moved, skipped, err := ReassignAssignments(context.Background(), db, "site-a", "site-b", now)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 || skipped != 0 {
		t.Fatalf("moved=%d skipped=%d", moved, skipped)
	}
	var got models.MonitorAssignment
	if err := db.First(&got, asgn.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.CollectorID != "site-b" {
		t.Fatalf("collector %q", got.CollectorID)
	}
	if got.LeaseUntil != nil {
		t.Fatalf("lease should be cleared, got %+v", got.LeaseUntil)
	}
	if got.Epoch != 2 {
		t.Fatalf("epoch %d", got.Epoch)
	}
	var col models.MonitorCollector
	if err := db.Where("collector_id = ?", "site-b").First(&col).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReassignSkipsConflict(t *testing.T) {
	db := opsDB(t)
	asgn := seedAssignment(t, db, "site-a")
	// Destination already owns same check as a second perspective row.
	dup := models.MonitorAssignment{CheckID: asgn.CheckID, CollectorID: "site-b", Epoch: 1}
	if err := db.Create(&dup).Error; err != nil {
		t.Fatal(err)
	}
	moved, skipped, err := ReassignAssignments(context.Background(), db, "site-a", "site-b", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if moved != 0 || skipped != 1 {
		t.Fatalf("moved=%d skipped=%d", moved, skipped)
	}
	var n int64
	if err := db.Model(&models.MonitorAssignment{}).Where("check_id = ?", asgn.CheckID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expected one assignment left, got %d", n)
	}
}

func TestProtocolCompatible(t *testing.T) {
	if !ProtocolCompatible(ProtocolVersion) {
		t.Fatal("current must be compatible")
	}
	if ProtocolCompatible(0) {
		t.Fatal("0 should be incompatible")
	}
	if ProtocolCompatible(ProtocolVersion + 1) {
		t.Fatal("future major should be incompatible")
	}
}
