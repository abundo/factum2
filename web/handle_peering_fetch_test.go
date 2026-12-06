package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/worker"
	"github.com/abundo/factum2/models"
)

func TestPeeringFetchDeletesRequestWhenBusy(t *testing.T) {
	db := newTestDB(t)
	row, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	rm := worker.NewRemoteManager(db)
	rm.SetIRRQuery(func(ctx context.Context, kind, query string) ([]peering.Object, error) {
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		if query == "AS-EXAMPLE" {
			return []peering.Object{{Class: "as-set", Key: "AS-EXAMPLE", Members: []string{"AS65000"}}}, nil
		}
		return []peering.Object{{Class: "route", Prefix: "192.0.2.0/24", Origin: "AS65000"}}, nil
	})
	ctrl := Controller{DB: db, RemoteManager: rm}
	done := make(chan error, 1)
	go func() {
		_, _, err := rm.StartJob("sync", "test", []string{worker.PeeringIRRTarget})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first job did not reach the query")
	}

	id := strconv.FormatUint(uint64(row.ID), 10)
	c, rec := jsonRequest(t, http.MethodPost, "/api/peering/prefix-lists/"+id+"/fetch", nil, []string{"id"}, []string{id})
	if err := ctrl.ApiPeeringPrefixListFetch(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var n int64
	if err := db.Model(&models.PeeringFetchRequest{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("fetch requests left = %d", n)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPeeringFetchRejectsManualList(t *testing.T) {
	db := newTestDB(t)
	row, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "static", Family: "ipv4", Origin: "manual", MaxLen: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := Controller{DB: db, RemoteManager: worker.NewRemoteManager(db)}
	id := strconv.FormatUint(uint64(row.ID), 10)
	c, rec := jsonRequest(t, http.MethodPost, "/api/peering/prefix-lists/"+id+"/fetch", nil, []string{"id"}, []string{id})
	if err := ctrl.ApiPeeringPrefixListFetch(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var n int64
	if err := db.Model(&models.PeeringFetchRequest{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("fetch requests left = %d", n)
	}
}

func TestPeeringChangeListOmitsPayload(t *testing.T) {
	db := newTestDB(t)
	row, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "customers", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE", MaxLen: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`[{"prefix":"192.0.2.0/24","le":24}]`)
	change := models.PeeringListChange{
		ListID: row.ID, State: "pending", AfterHash: "abc", Payload: payload, NotifyStatus: "skipped", Added: 1,
	}
	if err := db.Create(&change).Error; err != nil {
		t.Fatal(err)
	}
	ctrl := Controller{DB: db}
	c, rec := jsonRequest(t, http.MethodGet, "/api/peering/changes?state=pending", nil, nil, nil)
	if err := ctrl.ApiPeeringChangeList(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "192.0.2.0/24") || strings.Contains(rec.Body.String(), `"payload"`) {
		t.Fatalf("list returned payload: %s", rec.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["list_name"] != "customers" || rows[0]["added"] != float64(1) {
		t.Fatalf("rows = %#v", rows)
	}
	if _, ok := rows[0]["payload"]; ok {
		t.Fatal("payload field present")
	}
}
