package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

func TestPeeringSettingsStayOffFactumForm(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.PeeringDBAPIKey = "planted-key"
	settings.PeeringNotifyTo = "ops@example.com"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}

	c, rec := jsonRequest(t, http.MethodGet, "/api/admin/settings", nil, nil, nil)
	if err := ctrl.ApiSettingsGet(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "planted-key") {
		t.Fatalf("settings GET returned the key: %s", rec.Body.String())
	}

	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	body["peering_notify_to"] = "other@example.com"
	body["peeringdb_api_key"] = "rotated-key"
	c, rec = jsonRequest(t, http.MethodPut, "/api/admin/settings", body, nil, nil)
	if err := ctrl.ApiSettingsUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}
	got, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeeringNotifyTo != "ops@example.com" || got.PeeringDBAPIKey != "planted-key" {
		t.Fatalf("factum form changed peering settings notify=%q key=%q", got.PeeringNotifyTo, got.PeeringDBAPIKey)
	}

	c, rec = jsonRequest(t, http.MethodGet, "/api/admin/peering-settings", nil, nil, nil)
	if err := ctrl.ApiPeeringSettingsGet(c); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), "planted-key") || !strings.Contains(rec.Body.String(), `"peeringdb_api_key_set":true`) {
		t.Fatalf("peering settings get = %s", rec.Body.String())
	}
	c, rec = jsonRequest(t, http.MethodPut, "/api/admin/peering-settings", map[string]any{
		"peeringdb_api_key": "",
		"peering_notify_to": "  noc@example.com, noc@example.com\nops@example.net ",
	}, nil, nil)
	if err := ctrl.ApiPeeringSettingsPut(c); err != nil {
		t.Fatal(err)
	}
	got, err = util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeeringDBAPIKey != "planted-key" || got.PeeringNotifyTo != "noc@example.com\nops@example.net" {
		t.Fatalf("empty key keep = %q notify %q", got.PeeringDBAPIKey, got.PeeringNotifyTo)
	}
	c, rec = jsonRequest(t, http.MethodPut, "/api/admin/peering-settings", map[string]any{
		"peeringdb_api_key_clear": true,
	}, nil, nil)
	if err := ctrl.ApiPeeringSettingsPut(c); err != nil {
		t.Fatal(err)
	}
	got, err = util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeeringDBAPIKey != "" || got.PeeringNotifyTo != "noc@example.com\nops@example.net" {
		t.Fatalf("clear = %q notify %q", got.PeeringDBAPIKey, got.PeeringNotifyTo)
	}
}

func TestPeeringDBRefreshDoesNotWritePrefixes(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.PeeringDBAPIKey = "supersecretkey"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}
	ix, err := peering.CreateIX(db, peering.IXInput{Name: "NETNOD", Slug: "netnod-pdb-web"})
	if err != nil {
		t.Fatal(err)
	}
	pdb := int64(90)
	if _, err := peering.CreateIXLAN(db, ix.ID, peering.IXLANInput{Prefix4: "192.0.2.0/24", PeeringDB: &pdb}); err != nil {
		t.Fatal(err)
	}
	var beforeEntries, beforeSessions int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Count(&beforeEntries).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.PeeringSession{}).Count(&beforeSessions).Error; err != nil {
		t.Fatal(err)
	}
	peering.SetPeeringDBFetch(func(_ context.Context, path string) ([]byte, error) {
		switch {
		case strings.Contains(path, "/api/netixlan"):
			return []byte(`{"data":[{"id":91,"asn":65031,"ix_id":9,"ixlan_id":90,"ipaddr4":"192.0.2.9","ipaddr6":"","speed":10000,"operational":true}]}`), nil
		case strings.Contains(path, "/api/net"):
			return []byte(`{"data":[{"asn":65031,"name":"Example","irr_as_set":"AS-EXAMPLE","info_prefixes4":8,"info_prefixes6":1,"prefix":"1.2.3.0/24"}]}`), nil
		default:
			return nil, errors.New("unexpected path " + path)
		}
	})
	t.Cleanup(func() { peering.SetPeeringDBFetch(nil) })

	c, rec := jsonRequest(t, http.MethodPost, "/api/peering/peeringdb/refresh", map[string]any{}, nil, nil)
	if err := ctrl.ApiPeeringDBRefresh(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"candidates":1`) {
		t.Fatalf("refresh %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "supersecretkey") || strings.Contains(rec.Body.String(), "job_id") {
		t.Fatalf("refresh leaked %s", rec.Body.String())
	}
	var afterEntries, afterSessions int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Count(&afterEntries).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.PeeringSession{}).Count(&afterSessions).Error; err != nil {
		t.Fatal(err)
	}
	if afterEntries != beforeEntries || afterSessions != beforeSessions {
		t.Fatalf("entries %d→%d sessions %d→%d", beforeEntries, afterEntries, beforeSessions, afterSessions)
	}
	var stored []models.PeeringPrefixEntry
	if err := db.Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range stored {
		if strings.Contains(row.Prefix, "1.2.3.0/24") {
			t.Fatalf("net prefix stored: %+v", row)
		}
	}
	var cand models.PeeringCandidate
	if err := db.Where("netixlan_id = ?", 91).First(&cand).Error; err != nil {
		t.Fatal(err)
	}
	if cand.State != "proposed" || cand.ASN != 65031 {
		t.Fatalf("candidate = %+v", cand)
	}

	c, rec = jsonRequest(t, http.MethodPost, "/api/peering/candidates/1/dismiss", nil, []string{"id"}, []string{strconv.FormatUint(uint64(cand.ID), 10)})
	if err := ctrl.ApiPeeringCandidateDismiss(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("dismiss %d %s", rec.Code, rec.Body.String())
	}
	if err := db.First(&cand, cand.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cand.State != "dismissed" {
		t.Fatalf("state = %s", cand.State)
	}
	if err := db.Model(&models.PeeringSession{}).Count(&afterSessions).Error; err != nil {
		t.Fatal(err)
	}
	if afterSessions != beforeSessions {
		t.Fatalf("dismiss created a session")
	}

	peering.SetPeeringDBFetch(func(context.Context, string) ([]byte, error) {
		return nil, errors.New("dial supersecretkey")
	})
	c, rec = jsonRequest(t, http.MethodPost, "/api/peering/peeringdb/refresh", map[string]any{}, nil, nil)
	if err := ctrl.ApiPeeringDBRefresh(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "supersecretkey") || !strings.Contains(rec.Body.String(), "peeringdb fetch failed") {
		t.Fatalf("redact %d %s", rec.Code, rec.Body.String())
	}
}
