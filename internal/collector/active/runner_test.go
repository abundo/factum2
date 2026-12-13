package active

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/metrics"
	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type memWriter struct {
	mu      sync.Mutex
	samples []metrics.Sample
}

func (m *memWriter) WriteImport(_ context.Context, samples []metrics.Sample) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples = append(m.samples, samples...)
	return nil
}

func testDB(t *testing.T) *gorm.DB {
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

func seedActive(t *testing.T, db *gorm.DB, collectorID, checkType string, cfg map[string]any) (models.Device, models.MonitorCheck) {
	t.Helper()
	dev := models.Device{Name: "r1-" + collectorID, PrimaryIPv4: "10.0.0.1/32", SNMPCommunity: "public", CfMonitorGrafana: true}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	target := models.MonitorTarget{ResourceKind: "device", ResourceID: dev.ID, Protocol: "active", Address: "10.0.0.1", Enabled: true}
	if err := db.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)
	check := models.MonitorCheck{
		TargetID: target.ID, CheckType: checkType, IntervalSeconds: 60, TimeoutSeconds: 5,
		Config: string(raw), Generation: 1, Enabled: true,
	}
	if err := db.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.MonitorAssignment{
		CheckID: check.ID, CollectorID: collectorID, Epoch: 1, ConfigGeneration: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	return dev, check
}

func TestPerspectivesDoNotCollapse(t *testing.T) {
	db := testDB(t)
	_, checkA := seedActive(t, db, "site-a", TypeICMP, map[string]any{"host": "10.0.0.1"})
	// Same check assigned to second collector (multi-perspective).
	if err := db.Create(&models.MonitorAssignment{
		CheckID: checkA.ID, CollectorID: "site-b", Epoch: 1, ConfigGeneration: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}

	pingA := func(ctx context.Context, host string, count int) (float64, float64, string, error) {
		return 0, 1, "a", nil
	}
	pingB := func(ctx context.Context, host string, count int) (float64, float64, string, error) {
		return 100, 0, "b", nil
	}
	w := &memWriter{}
	ra := NewRunner(db, w, RunnerOptions{CollectorID: "site-a", Deps: Deps{Ping: pingA}})
	rb := NewRunner(db, w, RunnerOptions{CollectorID: "site-b", Deps: Deps{Ping: pingB}})
	if err := ra.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := rb.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	var states []models.MonitorCheckState
	if err := db.Where("check_id = ?", checkA.ID).Order("perspective_id").Find(&states).Error; err != nil {
		t.Fatal(err)
	}
	if len(states) != 2 {
		t.Fatalf("want 2 perspectives, got %d %+v", len(states), states)
	}
	by := map[string]string{}
	for _, s := range states {
		by[s.PerspectiveID] = s.State
	}
	if by["site-a"] != StateOK || by["site-b"] != StateCritical {
		t.Fatalf("collapsed or wrong states: %+v", by)
	}
	// Samples must carry distinct perspective labels.
	seen := map[string]bool{}
	for _, s := range w.samples {
		if s.Name == metrics.MetricProbeOK {
			seen[s.Labels["perspective_id"]] = true
		}
	}
	if !seen["site-a"] || !seen["site-b"] {
		t.Fatalf("samples missing perspectives: %+v", seen)
	}
}

func TestMarkStaleOnCollectorLoss(t *testing.T) {
	db := testDB(t)
	_, check := seedActive(t, db, "remote", TypeTCP, map[string]any{"host": "10.0.0.1", "port": 22})
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	old := now.Add(-10 * time.Minute)
	if err := db.Create(&models.MonitorCollector{
		CollectorID: "remote", LastSeen: &old,
	}).Error; err != nil {
		t.Fatal(err)
	}
	st := models.MonitorCheckState{
		CheckID: check.ID, PerspectiveID: "remote", State: StateOK, HardState: StateOK, LastObserved: &old, Message: "was up",
	}
	if err := db.Create(&st).Error; err != nil {
		t.Fatal(err)
	}
	lease := old.Add(time.Minute)
	if err := db.Model(&models.MonitorAssignment{}).Where("check_id = ?", check.ID).Update("lease_until", lease).Error; err != nil {
		t.Fatal(err)
	}

	n, err := MarkStaleForLostCollectors(context.Background(), db, 3*time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("marked %d", n)
	}
	var got models.MonitorCheckState
	if err := db.Where("check_id = ? AND perspective_id = ?", check.ID, "remote").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.State != StateStale || got.HardState != StateStale {
		t.Fatalf("want stale not down, got %+v", got)
	}
	if got.State == StateCritical {
		t.Fatal("collector loss must not false-down")
	}
}

func TestHeartbeatRenewsLease(t *testing.T) {
	db := testDB(t)
	_, check := seedActive(t, db, "local", TypeICMP, map[string]any{"host": "127.0.0.1"})
	fixed := time.Date(2026, 12, 13, 1, 0, 0, 0, time.UTC)
	r := NewRunner(db, nil, RunnerOptions{
		CollectorID: "local",
		LeaseFor:    2 * time.Minute,
		Version:     "1.2.3-test",
		Protocol:    1,
		Now:         func() time.Time { return fixed },
		Deps:        Deps{Ping: func(ctx context.Context, host string, count int) (float64, float64, string, error) { return 0, 1, "", nil }},
	})
	if err := r.Heartbeat(context.Background()); err != nil {
		t.Fatal(err)
	}
	var col models.MonitorCollector
	if err := db.Where("collector_id = ?", "local").First(&col).Error; err != nil {
		t.Fatal(err)
	}
	if col.LastSeen == nil || !col.LastSeen.Equal(fixed) {
		t.Fatalf("last_seen %+v", col.LastSeen)
	}
	if col.Version != "1.2.3-test" {
		t.Fatalf("version %q", col.Version)
	}
	if !strings.Contains(col.Capabilities, "protocol=1") {
		t.Fatalf("capabilities %q", col.Capabilities)
	}
	var asgn models.MonitorAssignment
	if err := db.Where("check_id = ?", check.ID).First(&asgn).Error; err != nil {
		t.Fatal(err)
	}
	if asgn.LeaseUntil == nil || !asgn.LeaseUntil.Equal(fixed.Add(2*time.Minute)) {
		t.Fatalf("lease %+v", asgn.LeaseUntil)
	}
}
