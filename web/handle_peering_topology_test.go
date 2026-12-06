package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestPeeringGroupOmitsMD5(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-1"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	table := models.PeeringTable{DeviceID: device.ID}
	if err := db.Create(&table).Error; err != nil {
		t.Fatal(err)
	}
	ctrl := Controller{DB: db}
	c, rec := jsonRequest(t, http.MethodPost, "/api/peering/groups", groupBody{
		TableID: table.ID, Name: "PEER-IX", MD5Secret: peeringStrPtr("s3cret"),
	}, nil, nil)
	if err := ctrl.ApiPeeringGroupCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cret") || !strings.Contains(rec.Body.String(), `"md5_set":true`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	var created groupDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatUint(uint64(created.ID), 10)
	c, rec = jsonRequest(t, http.MethodPut, "/api/peering/groups/"+id, groupBody{
		TableID: table.ID, Name: "PEER-IX",
	}, []string{"id"}, []string{id})
	if err := ctrl.ApiPeeringGroupUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"md5_set":true`) || strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("update %d %s", rec.Code, rec.Body.String())
	}
	var stored models.PeeringGroup
	if err := db.First(&stored, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.MD5Secret != "s3cret" {
		t.Fatalf("stored secret = %q", stored.MD5Secret)
	}

	c, rec = jsonRequest(t, http.MethodPost, "/api/peering/spoof-acls", spoofBody{Name: "EDGE", Kind: "ix"}, nil, nil)
	if err := ctrl.ApiPeeringSpoofCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ix data-plane acl is not generated in v1") {
		t.Fatalf("spoof %d %s", rec.Code, rec.Body.String())
	}
	c, rec = jsonRequest(t, http.MethodGet, "/api/peering/sessions/nope", nil, []string{"id"}, []string{"nope"})
	if err := ctrl.ApiPeeringSessionGet(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad id") {
		t.Fatalf("bad id %d %s", rec.Code, rec.Body.String())
	}
}

func peeringStrPtr(s string) *string { return &s }
