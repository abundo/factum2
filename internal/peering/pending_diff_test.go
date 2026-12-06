package peering

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestPendingPrefixDiff(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{
		Name: "DIFF", Family: "ipv4", Origin: "manual", MaxLen: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	le := 32
	if err := ReplaceEntries(db, list.ID, []EntryInput{
		{Prefix: "192.0.2.0/24", LE: &le, Seq: 10},
		{Prefix: "203.0.113.0/24", Seq: 20},
	}); err != nil {
		t.Fatal(err)
	}
	payload, err := encodePayload([]CanonEntry{
		{Prefix: "192.0.2.0/24"},
		{Prefix: "198.51.100.0/24"},
	})
	if err != nil {
		t.Fatal(err)
	}
	change := models.PeeringListChange{
		ListID: list.ID, State: "pending", Payload: payload, Added: 2, Removed: 2,
	}
	if err := db.Create(&change).Error; err != nil {
		t.Fatal(err)
	}
	diff, err := PendingPrefixDiff(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if diff == nil || diff.ID != change.ID {
		t.Fatalf("diff = %+v", diff)
	}
	if strings.Join(diff.Added, ",") != "192.0.2.0/24,198.51.100.0/24" {
		t.Fatalf("added = %v", diff.Added)
	}
	if strings.Join(diff.Removed, ",") != "192.0.2.0/24 le 32,203.0.113.0/24" {
		t.Fatalf("removed = %v", diff.Removed)
	}
	raw, err := json.Marshal(diff)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Fatalf("null slice: %s", raw)
	}
	var entries int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ?", list.ID).Count(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if entries != 2 {
		t.Fatalf("entries = %d", entries)
	}
	none, err := PendingPrefixDiff(db, list.ID+1)
	if err != nil || none != nil {
		t.Fatalf("missing = %v %v", none, err)
	}
}

func TestPrefixListPushProgressNewestRow(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{Name: "DIFFPUSH", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	first := models.Device{Name: "edge-diff-a", Platform: "eos"}
	second := models.Device{Name: "edge-diff-b", Platform: "eos"}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	older := uint(1)
	newer := uint(2)
	rows := []models.PeeringDevicePush{
		{DeviceID: first.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, ChangeID: &older, State: "pushed"},
		{DeviceID: first.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, ChangeID: &newer, State: "pending"},
		{DeviceID: second.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, State: "pushed"},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	progress, err := PrefixListPushProgress(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if progress.Pushed != 1 || progress.Devices != 2 {
		t.Fatalf("progress = %+v", progress)
	}
}
