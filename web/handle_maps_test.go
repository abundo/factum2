package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/abundo/factum2/internal/maps"
	"github.com/abundo/factum2/models"
)

func TestMapsCRUDConflictAndNoCableMutation(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	user := models.User{Username: "editor", Name: "Editor", PasswordHash: "x"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	c, rec := jsonRequest(t, http.MethodPost, "/api/maps", maps.CreateInput{Name: "Core"}, nil, nil)
	c.Set("user", user)
	if err := ctrl.ApiMapsCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created maps.MapDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.CurrentRevision != 1 || created.Document.SchemaVersion != maps.CurrentDocumentSchemaVersion {
		t.Fatalf("created %+v", created)
	}

	cable := models.Connection{DeviceAID: 1, InterfaceAID: 2, DeviceBID: 3, InterfaceBID: 4, Label: "keep"}
	if err := db.Create(&cable).Error; err != nil {
		t.Fatal(err)
	}

	doc := maps.EmptyDocument("Core")
	doc.Nodes = []maps.Node{{
		ID: "n1", Kind: "device", Resource: &maps.Resource{Kind: "device", ID: 1},
		Position: maps.Position{X: 1, Y: 2}, Data: maps.NodeData{DeviceID: 1, DeviceName: "a"},
	}, {
		ID: "n2", Kind: "device", Resource: &maps.Resource{Kind: "device", ID: 3},
		Position: maps.Position{X: 100, Y: 2}, Data: maps.NodeData{DeviceID: 3, DeviceName: "b"},
	}}
	doc.Edges = []maps.Edge{{
		ID: "e1", Source: "n1", Target: "n2", Kind: "bidirectional-link",
		Bindings: &maps.EdgeBindSet{
			SourceToTarget: &maps.MetricBinding{ResourceID: 2, Metric: "interface_tx_bps"},
			TargetToSource: &maps.MetricBinding{ResourceID: 4, Metric: "interface_rx_bps"},
		},
	}}

	id := strconv.FormatUint(uint64(created.ID), 10)
	c, rec = jsonRequest(t, http.MethodPut, "/api/maps/"+id, maps.SaveInput{
		Revision: 1, Name: "Core", Document: doc,
	}, []string{"id"}, []string{id})
	c.Set("user", user)
	if err := ctrl.ApiMapsPut(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}
	var saved maps.MapDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.CurrentRevision != 2 {
		t.Fatalf("revision %d", saved.CurrentRevision)
	}

	var cableAfter models.Connection
	if err := db.Take(&cableAfter, cable.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cableAfter.Label != "keep" || cableAfter.InterfaceAID != 2 {
		t.Fatalf("cable mutated %+v", cableAfter)
	}

	c, rec = jsonRequest(t, http.MethodPut, "/api/maps/"+id, maps.SaveInput{
		Revision: 1, Document: doc,
	}, []string{"id"}, []string{id})
	c.Set("user", user)
	if err := ctrl.ApiMapsPut(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("want 409 got %d %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["reason"] != maps.ReasonStaleVersion {
		t.Fatalf("body %+v", body)
	}

	c, rec = jsonRequest(t, http.MethodGet, "/api/maps/"+id, nil, []string{"id"}, []string{id})
	if err := ctrl.ApiMapsGet(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	var got maps.MapDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.CurrentRevision != 2 || len(got.Document.Nodes) != 2 {
		t.Fatalf("reload %+v", got)
	}

	c, rec = jsonRequest(t, http.MethodGet, "/api/maps", nil, nil, nil)
	if err := ctrl.ApiMapsList(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
}
