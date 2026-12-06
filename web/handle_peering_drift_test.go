package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
)

func TestPeeringDrift(t *testing.T) {
	db := newTestDB(t)
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "DRIFTWEB", Family: "ipv4", Origin: "manual", ASSet: "AS65001", MaxLen: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := peering.ReplaceEntries(db, list.ID, []peering.EntryInput{
		{Prefix: "192.0.2.0/24", Seq: 10},
		{Prefix: "203.0.113.0/24", Seq: 20},
	}); err != nil {
		t.Fatal(err)
	}
	var gotPath string
	peering.SetRIPEStatFetch(func(_ context.Context, path string) ([]byte, error) {
		gotPath = path
		return []byte(`{
			"data": {"prefixes": [
				{"prefix": "192.0.2.0/24"},
				{"prefix": "198.51.100.0/24"},
				{"prefix": "2001:db8::/32"}
			]},
			"prefix": "1.2.3.0/24"
		}`), nil
	})
	t.Cleanup(func() { peering.SetRIPEStatFetch(nil) })

	ctrl := &Controller{DB: db}
	c, rec := jsonRequest(t, http.MethodPost, "/drift", nil, []string{"id"}, []string{idStr(list.ID)})
	c.Set("auth_method", "token")
	if err := ctrl.ApiPeeringPrefixListDrift(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("token %d %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/data/announced-prefixes/data.json?resource=AS65001" {
		t.Fatalf("path = %s", gotPath)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"asn":65001`,
		`"announced_not_in_irr":["198.51.100.0/24"]`,
		`"irr_not_announced":["203.0.113.0/24"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body %s missing %s", body, want)
		}
	}
	if strings.Contains(body, "1.2.3.0/24") || strings.Contains(body, "2001:db8") {
		t.Fatalf("noise in report: %s", body)
	}
	var entries int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ?", list.ID).Count(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if entries != 2 {
		t.Fatalf("entries = %d", entries)
	}
	var noise int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("prefix = ?", "1.2.3.0/24").Count(&noise).Error; err != nil {
		t.Fatal(err)
	}
	if noise != 0 {
		t.Fatal("noise prefix stored")
	}
	var changes int64
	if err := db.Model(&models.PeeringListChange{}).Where("list_id = ?", list.ID).Count(&changes).Error; err != nil {
		t.Fatal(err)
	}
	if changes != 0 {
		t.Fatalf("changes = %d", changes)
	}

	named, err := peering.CreatePrefixList(db, peering.PrefixListInput{
		Name: "DRIFTWEBSET", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE",
	})
	if err != nil {
		t.Fatal(err)
	}
	c, rec = jsonRequest(t, http.MethodPost, "/drift", nil, []string{"id"}, []string{idStr(named.ID)})
	if err := ctrl.ApiPeeringPrefixListDrift(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "drift needs an asn") {
		t.Fatalf("named %d %s", rec.Code, rec.Body.String())
	}
	c, rec = jsonRequest(t, http.MethodPost, "/drift", map[string]any{"asn": uint64(4294967296)}, []string{"id"}, []string{idStr(named.ID)})
	if err := ctrl.ApiPeeringPrefixListDrift(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "asn is invalid") {
		t.Fatalf("asn %d %s", rec.Code, rec.Body.String())
	}
}
