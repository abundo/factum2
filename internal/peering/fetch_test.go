package peering

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/abundo/factum2/models"
)

func exampleQuery(prefixes ...string) QueryFunc {
	return func(ctx context.Context, kind, name string) ([]Object, error) {
		if name == "AS-EXAMPLE" || name == "AS-OTHER" {
			key := name
			return []Object{{Class: "as-set", Key: key, Members: []string{"AS65000"}}}, nil
		}
		objs := make([]Object, len(prefixes))
		for i, prefix := range prefixes {
			objs[i] = Object{Class: "route", Prefix: prefix, Origin: "AS65000"}
		}
		return objs, nil
	}
}

func TestRunLeavesAcceptedRowsAndSkipsEmptyAccept(t *testing.T) {
	db := newTestDB(t)
	row, err := CreatePrefixList(db, PrefixListInput{Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24})
	if err != nil {
		t.Fatal(err)
	}
	le := 24
	if err := db.Create(&models.PeeringPrefixEntry{
		ListID: row.ID, Prefix: "198.51.100.0/24", LE: &le, Seq: 1, Source: "irr",
	}).Error; err != nil {
		t.Fatal(err)
	}
	hash := CanonicalHash([]CanonEntry{{Prefix: "198.51.100.0/24", LE: &le}})
	if err := db.Model(row).Updates(map[string]any{"accepted_hash": hash, "accepted_count": 1}).Error; err != nil {
		t.Fatal(err)
	}

	result, err := Run(context.Background(), db, RunOptions{Query: exampleQuery()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Failed {
		t.Fatalf("events %+v", result.Events)
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", row.ID).Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Prefix != "198.51.100.0/24" {
		t.Fatalf("accepted rows changed: %+v", entries)
	}
	var changes []models.PeeringListChange
	if err := db.Where("list_id = ?", row.ID).Find(&changes).Error; err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].State != "pending" || changes[0].Added != 0 || changes[0].Removed != 1 {
		t.Fatalf("change = %+v", changes)
	}
	if changes[0].NotifyStatus != "skipped" {
		t.Fatalf("notify = %s", changes[0].NotifyStatus)
	}
	if err := AcceptChange(db, changes[0].ID, "admin"); err == nil || !strings.Contains(err.Error(), "empty candidate is not accepted") {
		t.Fatalf("accept err = %v", err)
	}
	if err := db.Where("list_id = ?", row.ID).Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Prefix != "198.51.100.0/24" {
		t.Fatalf("empty accept changed rows: %+v", entries)
	}
}

func TestRunPendingDiffDoesNotReplaceEntries(t *testing.T) {
	db := newTestDB(t)
	row, err := CreatePrefixList(db, PrefixListInput{Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24})
	if err != nil {
		t.Fatal(err)
	}
	le := 24
	if err := db.Create(&models.PeeringPrefixEntry{
		ListID: row.ID, Prefix: "198.51.100.0/24", LE: &le, Seq: 1, Source: "irr",
	}).Error; err != nil {
		t.Fatal(err)
	}
	hash := CanonicalHash([]CanonEntry{{Prefix: "198.51.100.0/24", LE: &le}})
	if err := db.Model(row).Update("accepted_hash", hash).Error; err != nil {
		t.Fatal(err)
	}
	var sent []string
	_, err = Run(context.Background(), db, RunOptions{
		Query:      exampleQuery("192.0.2.0/24"),
		Recipients: []string{"ops@example.com"},
		Send: func(to, subject, body string) error {
			sent = append(sent, to+"|"+subject+"|"+body)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", row.ID).Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Prefix != "198.51.100.0/24" {
		t.Fatalf("entries = %+v", entries)
	}
	var change models.PeeringListChange
	if err := db.Where("list_id = ?", row.ID).First(&change).Error; err != nil {
		t.Fatal(err)
	}
	if change.Added != 1 || change.Removed != 1 || change.NotifyStatus != "sent" {
		t.Fatalf("change = %+v", change)
	}
	if len(sent) != 1 || strings.Contains(sent[0], "192.0.2.0/24") || !strings.Contains(sent[0], "/peering/prefix-lists/") {
		t.Fatalf("mail = %q", sent)
	}

	device := models.Device{Name: "edge-1"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	table := models.PeeringTable{DeviceID: device.ID, VRFName: ""}
	if err := db.Create(&table).Error; err != nil {
		t.Fatal(err)
	}
	session := models.PeeringSession{
		TableID: table.ID, Kind: "pni", Family: "ipv4", PeerIP: "192.0.2.2",
		ImportPolicyKind: KindPrefixList, ImportPolicyID: &row.ID,
	}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	if err := AcceptChange(db, change.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("list_id = ?", row.ID).Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Prefix != "192.0.2.0/24" || entries[0].Source != "irr" {
		t.Fatalf("accepted = %+v", entries)
	}
	var pushes []models.PeeringDevicePush
	if err := db.Find(&pushes).Error; err != nil {
		t.Fatal(err)
	}
	if len(pushes) != 1 || pushes[0].DeviceID != device.ID || pushes[0].State != "pending" {
		t.Fatalf("pushes = %+v", pushes)
	}
	if err := AcceptChange(db, change.ID, "admin"); err == nil {
		t.Fatal("second accept should fail")
	}
}

func TestRunUnchangedWritesNoChange(t *testing.T) {
	db := newTestDB(t)
	row, err := CreatePrefixList(db, PrefixListInput{Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24})
	if err != nil {
		t.Fatal(err)
	}
	le := 24
	hash := CanonicalHash([]CanonEntry{{Prefix: "192.0.2.0/24", LE: &le}})
	if err := db.Model(row).Updates(map[string]any{"accepted_hash": hash, "accepted_count": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringPrefixEntry{
		ListID: row.ID, Prefix: "192.0.2.0/24", LE: &le, Seq: 1, Source: "irr",
	}).Error; err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), db, RunOptions{Query: exampleQuery("192.0.2.0/24")})
	if err != nil || result.Failed {
		t.Fatalf("err=%v events=%+v", err, result.Events)
	}
	var n int64
	if err := db.Model(&models.PeeringListChange{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("changes = %d", n)
	}
	var run models.PeeringFetchRun
	if err := db.First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if run.Status != "ok" || run.CanonicalHash != hash {
		t.Fatalf("run = %+v", run)
	}
}

func TestRunStopsStartingLists(t *testing.T) {
	db := newTestDB(t)
	a, err := CreatePrefixList(db, PrefixListInput{Name: "a-set", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24})
	if err != nil {
		t.Fatal(err)
	}
	b, err := CreatePrefixList(db, PrefixListInput{Name: "b-set", Family: "ipv4", Origin: "irr", ASSet: "AS-OTHER", MaxLen: 24})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringFetchRequest{ListID: &a.ID, State: "queued"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringFetchRequest{ListID: &b.ID, State: "queued"}).Error; err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	calls := 0
	_, err = Run(context.Background(), db, RunOptions{
		Query: exampleQuery("192.0.2.0/24"),
		Now: func() time.Time {
			calls++
			if calls >= 3 {
				return start.Add(runTimeout + time.Second)
			}
			return start
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var reqs []models.PeeringFetchRequest
	if err := db.Order("id").Find(&reqs).Error; err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 2 || reqs[0].State != "done" || reqs[1].State != "queued" {
		t.Fatalf("requests = %+v", reqs)
	}
}

func TestRunMissingSetIsError(t *testing.T) {
	db := newTestDB(t)
	if _, err := CreatePrefixList(db, PrefixListInput{Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-MISSING", MaxLen: 24}); err != nil {
		t.Fatal(err)
	}
	query := func(context.Context, string, string) ([]Object, error) { return nil, nil }
	result, err := Run(context.Background(), db, RunOptions{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Failed {
		t.Fatal("missing as-set should fail the list")
	}
	var n int64
	if err := db.Model(&models.PeeringListChange{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("missing set wrote %d changes", n)
	}
}

func TestRejectLeavesEntries(t *testing.T) {
	db := newTestDB(t)
	row, err := CreatePrefixList(db, PrefixListInput{Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24})
	if err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), db, RunOptions{Query: exampleQuery("192.0.2.0/24")})
	if err != nil || result.Failed {
		t.Fatalf("err=%v events=%+v", err, result.Events)
	}
	var change models.PeeringListChange
	if err := db.First(&change).Error; err != nil {
		t.Fatal(err)
	}
	if err := RejectChange(db, change.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ?", row.ID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("reject wrote %d entries", n)
	}
	err = RejectChange(db, change.ID, "admin")
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 409 {
		t.Fatalf("reject after reject = %v", err)
	}
}
