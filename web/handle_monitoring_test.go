package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/models"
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
