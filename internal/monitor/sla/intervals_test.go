package sla

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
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
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestClassifyIntervalArithmetic(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mid := start.Add(30 * time.Minute)
	end := start.Add(60 * time.Minute)
	exclMid := []Exclusion{{StartsAt: start.Add(20 * time.Minute), EndsAt: start.Add(40 * time.Minute), Reason: "silence"}}

	intervals := []Interval{
		{State: "ok", StartsAt: start, EndsAt: mid},
		{State: "critical", StartsAt: mid, EndsAt: end},
	}
	up, down, unknown, excluded := classify(intervals, exclMid)
	if unknown != 0 {
		t.Fatalf("unknown=%v want 0", unknown)
	}
	if math.Abs(excluded-20*60) > 0.01 {
		t.Fatalf("excluded=%v want 1200", excluded)
	}
	// ok 0-20 (excl 20-30 of ok), critical 40-60 (excl 30-40 of critical)
	if math.Abs(up-20*60) > 0.01 {
		t.Fatalf("up=%v want 1200", up)
	}
	if math.Abs(down-20*60) > 0.01 {
		t.Fatalf("down=%v want 1200", down)
	}
}

func TestComputeFromDB(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	cutover := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	t0 := cutover.Add(1 * time.Hour)
	t1 := t0.Add(1 * time.Hour)
	t2 := t1.Add(1 * time.Hour)

	if err := RecordChange(ctx, db, 7, "local", "device", 42, "ok", t0); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, db, 7, "local", "device", 42, "critical", t1); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, db, 7, "local", "device", 42, "ok", t2); err != nil {
		t.Fatal(err)
	}

	// Idempotent same-state
	if err := RecordChange(ctx, db, 7, "local", "device", 42, "ok", t2.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&models.MonitorHardStateInterval{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("intervals=%d want 3", n)
	}

	rep, err := Compute(ctx, db, ComputeInput{
		ResourceKind: "device",
		ResourceID:   42,
		CheckID:      7,
		Start:        cutover,
		End:          t2.Add(30 * time.Minute),
		HistoryFrom:  cutover,
		IncludeRaw:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(rep.UpSeconds-(1*3600+30*60)) > 1 {
		t.Fatalf("up=%v", rep.UpSeconds)
	}
	if math.Abs(rep.DownSeconds-3600) > 1 {
		t.Fatalf("down=%v", rep.DownSeconds)
	}
	if rep.ObservedAvailability < 0.59 || rep.ObservedAvailability > 0.61 {
		t.Fatalf("observed=%v want ~0.6", rep.ObservedAvailability)
	}
	if len(rep.Intervals) != 3 {
		t.Fatalf("raw intervals=%d", len(rep.Intervals))
	}

	// Pre-cutover window → full gap
	pre, err := Compute(ctx, db, ComputeInput{
		ResourceKind: "device",
		ResourceID:   42,
		Start:        cutover.Add(-24 * time.Hour),
		End:          cutover.Add(-1 * time.Hour),
		HistoryFrom:  cutover,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pre.LabelGaps) == 0 {
		t.Fatal("expected pre-cutover gap label")
	}
	if pre.UpSeconds != 0 || pre.DownSeconds != 0 {
		t.Fatalf("pre-cutover should have no up/down: %+v", pre)
	}
}

func TestSubtractExclusionsEdges(t *testing.T) {
	iv := Interval{State: "ok", StartsAt: time.Unix(100, 0).UTC(), EndsAt: time.Unix(200, 0).UTC()}
	parts := subtractExclusions(iv, []Exclusion{{StartsAt: time.Unix(100, 0).UTC(), EndsAt: time.Unix(200, 0).UTC()}})
	if len(parts) != 0 {
		t.Fatalf("full cover should remove interval, got %#v", parts)
	}
}
