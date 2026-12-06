package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
)

func TestPeeringPrefixListDetailDiff(t *testing.T) {
	db := newTestDB(t)
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "DIFFWEB", Family: "ipv4", Origin: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := peering.ReplaceEntries(db, list.ID, []peering.EntryInput{
		{Prefix: "192.0.2.0/24", Seq: 10},
	}); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal([]map[string]string{{"prefix": "198.51.100.0/24"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringListChange{
		ListID: list.ID, State: "pending", Payload: payload,
	}).Error; err != nil {
		t.Fatal(err)
	}
	device := models.Device{Name: "edge-diff-web", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: device.ID, ObjectKind: peering.KindPrefixList, ObjectID: list.ID, State: "pushed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	ctrl := &Controller{DB: db}
	c, rec := jsonRequest(t, http.MethodGet, "/prefix-lists/"+idStr(list.ID), nil, []string{"id"}, []string{idStr(list.ID)})
	if err := ctrl.ApiPeeringPrefixListGet(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"added":["198.51.100.0/24"]`,
		`"removed":["192.0.2.0/24"]`,
		`"pushed":1`,
		`"devices":1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body %s missing %s", body, want)
		}
	}
	var entries int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ?", list.ID).Count(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Fatalf("entries = %d", entries)
	}
}
