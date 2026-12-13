package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/internal/monitor/sla"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

func TestApiMonitoringChecksAndStatus(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}

	dev := models.Device{Name: "mon-api", PrimaryIPv4: "10.9.9.9/32", SNMPCommunity: "public"}
	if err := ctrl.DB.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	target := models.MonitorTarget{ResourceKind: "device", ResourceID: dev.ID, Address: "10.9.9.9", Enabled: true}
	if err := ctrl.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	check := models.MonitorCheck{TargetID: target.ID, CheckType: active.TypeTCP, Enabled: true, Config: `{"host":"10.9.9.9","port":22}`}
	if err := ctrl.DB.Create(&check).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := ctrl.DB.Create(&models.MonitorCheckState{
		CheckID: check.ID, PerspectiveID: "local", State: active.StateOK, HardState: active.StateOK, LastObserved: &now, Message: "open",
	}).Error; err != nil {
		t.Fatal(err)
	}

	c, rec := jsonRequest(t, http.MethodGet, "/api/monitoring/checks?active=1", nil, nil, nil)
	if err := ctrl.ApiMonitoringChecks(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Checks []map[string]any `json:"checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Checks) != 1 {
		t.Fatalf("%+v", list)
	}

	idStr := strconv.FormatUint(uint64(dev.ID), 10)
	c, rec = jsonRequest(t, http.MethodGet, "/api/monitoring/resources/device/"+idStr+"/status", nil, []string{"kind", "id"}, []string{"device", idStr})
	if err := ctrl.ApiMonitoringResourceStatus(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	sum, _ := st["summary"].(map[string]any)
	if sum["worst_state"] != active.StateOK {
		t.Fatalf("%+v", st)
	}
}

func TestApiMonitoringIncidentAckAndSilence(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	now := time.Now().UTC()
	inc := models.MonitorIncident{
		Fingerprint: "c1|icmp|device|1|local", CheckID: 1, CheckType: "icmp",
		ResourceKind: "device", ResourceID: 1, PerspectiveID: "local",
		Severity: "critical", Status: models.IncidentOpen, OpenedAt: now, Message: "down",
		NotificationOwner: models.NotificationOwnerNative,
	}
	if err := ctrl.DB.Create(&inc).Error; err != nil {
		t.Fatal(err)
	}

	body := map[string]any{"reason": "investigating"}
	c, rec := jsonRequest(t, http.MethodPost, "/api/monitoring/incidents/"+strconv.FormatUint(uint64(inc.ID), 10)+"/ack", body, []string{"id"}, []string{strconv.FormatUint(uint64(inc.ID), 10)})
	c.Set("user", models.User{Username: "ops", Name: "Ops User"})
	if err := ctrl.ApiMonitoringIncidentAck(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Incident models.MonitorIncident `json:"incident"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Incident.Status != models.IncidentAcked || got.Incident.AckReason != "investigating" {
		t.Fatalf("%+v", got.Incident)
	}

	silBody := map[string]any{
		"scope_kind":    "resource",
		"resource_kind": "device",
		"resource_id":   1,
		"starts_at":     now.Add(-time.Hour).Format(time.RFC3339),
		"ends_at":       now.Add(time.Hour).Format(time.RFC3339),
		"reason":        "lab window",
	}
	c, rec = jsonRequest(t, http.MethodPost, "/api/monitoring/silences", silBody, nil, nil)
	c.Set("user", models.User{Username: "ops", Name: "Ops User"})
	if err := ctrl.ApiMonitoringSilencesCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestApiMonitoringDashboardsAndSLA(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	on := true
	s, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	s.NativeDashboardsEnabled = &on
	s.SLAHistoryStartsAt = "2026-12-01T00:00:00Z"
	if err := db.Save(s).Error; err != nil {
		t.Fatal(err)
	}

	user := models.User{FactumModel: models.FactumModel{ID: 1}, Username: "admin", Name: "Admin"}
	c, rec := jsonRequest(t, http.MethodPost, "/api/monitoring/dashboards", map[string]any{
		"name": "Lab",
		"document": map[string]any{
			"schemaVersion": 1,
			"title":         "Lab",
			"panels": []map[string]any{{
				"id": "p1", "type": "timeseries", "title": "TX",
				"grid":  map[string]any{"x": 0, "y": 0, "w": 12, "h": 8},
				"query": map[string]any{"source": "native", "metric": "interface_tx_bps", "resourceKind": "interface", "resourceId": 3},
			}},
		},
	}, nil, nil)
	c.Set("user", user)
	if err := ctrl.ApiMonitoringDashboardsCreate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id := uint(created["id"].(float64))

	c, rec = jsonRequest(t, http.MethodGet, "/api/monitoring/dashboards/"+strconv.FormatUint(uint64(id), 10), nil, []string{"id"}, []string{strconv.FormatUint(uint64(id), 10)})
	if err := ctrl.ApiMonitoringDashboardsGet(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}

	c, rec = jsonRequest(t, http.MethodGet, "/api/monitoring/resources/device/42/dashboard", nil, []string{"kind", "id"}, []string{"device", "42"})
	if err := ctrl.ApiMonitoringResourceDashboard(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("builtin %d %s", rec.Code, rec.Body.String())
	}

	cutover := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()
	if err := sla.RecordChange(ctx, db, 9, "local", "device", 42, "ok", cutover.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := sla.RecordChange(ctx, db, 9, "local", "device", 42, "critical", cutover.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c, rec = jsonRequest(t, http.MethodGet, "/api/monitoring/resources/device/42/sla?start=2026-12-01T00:00:00Z&end=2026-12-01T04:00:00Z&raw=1", nil, []string{"kind", "id"}, []string{"device", "42"})
	if err := ctrl.ApiMonitoringSLA(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("sla %d %s", rec.Code, rec.Body.String())
	}
	var rep map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep["up_seconds"].(float64) <= 0 {
		t.Fatalf("sla %+v", rep)
	}

	// Flag off → 404
	off := false
	s.NativeDashboardsEnabled = &off
	if err := db.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	c, _ = jsonRequest(t, http.MethodGet, "/api/monitoring/dashboards", nil, nil, nil)
	err = ctrl.ApiMonitoringDashboardsList(c)
	he, ok := err.(*echo.HTTPError)
	if !ok || he.Code != http.StatusNotFound {
		t.Fatalf("expected 404 disabled, got %v", err)
	}
}
