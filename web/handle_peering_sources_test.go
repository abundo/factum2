package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestPeeringFetchSources(t *testing.T) {
	db := newTestDB(t)
	t.Cleanup(func() {
		db.Model(&models.PeeringFetchSource{}).Where("kind = ?", "arin").Update("enabled", false)
	})
	ctrl := &Controller{DB: db}

	c, rec := jsonRequest(t, http.MethodGet, "/api/peering/fetch-sources", nil, nil, nil)
	if err := ctrl.ApiPeeringFetchSourceList(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	var rows []struct {
		Kind    string `json:"kind"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 || rows[0].Kind != "ripe" || !rows[0].Enabled {
		t.Fatalf("list = %#v", rows)
	}
	if strings.Contains(rec.Body.String(), "whois.") || strings.Contains(rec.Body.String(), "http") {
		t.Fatalf("list exposed a host: %s", rec.Body.String())
	}

	on := true
	c, rec = jsonRequest(t, http.MethodPut, "/api/peering/fetch-sources", map[string]any{
		"sources": []map[string]any{{"kind": "arin", "enabled": on}},
	}, nil, nil)
	if err := ctrl.ApiPeeringFetchSourcePut(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}
	rows = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	arinOn := false
	for _, row := range rows {
		if row.Kind == "arin" {
			arinOn = row.Enabled
		}
	}
	if !arinOn {
		t.Fatalf("arin stayed off: %s", rec.Body.String())
	}

	c, rec = jsonRequest(t, http.MethodPut, "/api/peering/fetch-sources", map[string]any{
		"sources": []map[string]any{{"kind": "https://evil.example", "enabled": true}},
	}, nil, nil)
	if err := ctrl.ApiPeeringFetchSourcePut(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown irr source") {
		t.Fatalf("unknown %d %s", rec.Code, rec.Body.String())
	}
}
