package monitor

import (
	"context"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestListChecksPerspectivesAndSummary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:status?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "x", PrimaryIPv4: "10.1.1.1/32", SNMPCommunity: "public"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	target := models.MonitorTarget{ResourceKind: "device", ResourceID: dev.ID, Address: "10.1.1.1", Enabled: true}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	check := models.MonitorCheck{TargetID: target.ID, CheckType: active.TypeICMP, Enabled: true, Config: `{"host":"10.1.1.1"}`}
	if err := db.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, p := range []struct {
		id, state string
	}{
		{"site-a", active.StateOK},
		{"site-b", active.StateCritical},
	} {
		st := models.MonitorCheckState{CheckID: check.ID, PerspectiveID: p.id, State: p.state, HardState: p.state, LastObserved: &now}
		if err := db.Create(&st).Error; err != nil {
			t.Fatal(err)
		}
	}

	rows, err := ListChecks(context.Background(), db, ListChecksFilter{ActiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].Perspectives) != 2 {
		t.Fatalf("%+v", rows)
	}
	st, err := ResourceCheckStatus(context.Background(), db, "device", dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Summary.WorstState != active.StateCritical {
		t.Fatalf("summary %+v", st.Summary)
	}
	if st.Summary.PerspectiveN != 2 {
		t.Fatalf("perspectives %d", st.Summary.PerspectiveN)
	}
}

func TestReconcileActiveMultiCollector(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:active-rec?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "y", PrimaryIPv4: "10.2.2.2/32", SNMPCommunity: "public", CfMonitorGrafana: true}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	n, err := ReconcileActiveChecks(context.Background(), db, ReconcileActiveOpts{
		CollectorIDs: []string{"local", "site-b"},
		EnsureICMP:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Fatalf("n=%d", n)
	}
	var asgn []models.MonitorAssignment
	if err := db.Find(&asgn).Error; err != nil {
		t.Fatal(err)
	}
	if len(asgn) != 2 {
		t.Fatalf("want 2 assignments, got %d", len(asgn))
	}
}
