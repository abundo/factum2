package worker

import (
	"context"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
)

func TestStartJobPeeringIRRLeavesEntries(t *testing.T) {
	db := newHousekeepingTestDB(t)
	row, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	le := 24
	if err := db.Create(&models.PeeringPrefixEntry{
		ListID: row.ID, Prefix: "198.51.100.0/24", LE: &le, Seq: 1, Source: "irr",
	}).Error; err != nil {
		t.Fatal(err)
	}

	m := NewRemoteManager(db)
	m.SetIRRQuery(func(ctx context.Context, kind, query string) ([]peering.Object, error) {
		if query == "AS-EXAMPLE" {
			return []peering.Object{{Class: "as-set", Key: "AS-EXAMPLE", Members: []string{"AS65000"}}}, nil
		}
		return []peering.Object{{Class: "route", Prefix: "192.0.2.0/24", Origin: "AS65000"}}, nil
	})
	_, results, err := m.StartJob("sync", "test", []string{PeeringIRRTarget})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Matched != 1 {
		t.Fatalf("results = %+v", results)
	}
	task := waitFinished(t, db, results[0].TaskID)
	if task.ExitCode != 0 {
		t.Fatalf("exit %d err %q", task.ExitCode, task.Err)
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", row.ID).Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Prefix != "198.51.100.0/24" {
		t.Fatalf("entries = %+v", entries)
	}
	var n int64
	if err := db.Model(&models.PeeringListChange{}).Where("state = ?", "pending").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("pending changes = %d", n)
	}
}

func TestStartJobPeeringIRRBusy(t *testing.T) {
	db := newHousekeepingTestDB(t)
	if _, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24,
	}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	m := NewRemoteManager(db)
	m.SetIRRQuery(func(ctx context.Context, kind, query string) ([]peering.Object, error) {
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		return []peering.Object{{Class: "as-set", Key: "AS-EXAMPLE"}}, nil
	})
	done := make(chan error, 1)
	go func() {
		_, _, err := m.StartJob("sync", "test", []string{PeeringIRRTarget})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not start")
	}
	_, _, err := m.StartJob("sync", "other", []string{PeeringIRRTarget})
	if err == nil {
		t.Fatal("expected ErrSyncAlreadyRunning")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
