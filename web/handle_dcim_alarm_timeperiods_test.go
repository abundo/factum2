package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

func TestAlarmTimeperiodCRUD(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}

	c, rec := jsonRequest(t, http.MethodGet, "/api/dcim/alarm-timeperiods", nil, nil, nil)
	if err := ctrl.ApiGetAlarmTimeperiods(c); err != nil {
		t.Fatal(err)
	}
	var empty []models.AlarmTimeperiodChoice
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty == nil {
		t.Fatal("want [] not null")
	}

	c, rec = jsonRequest(t, http.MethodPost, "/api/dcim/alarm-timeperiods", models.AlarmTimeperiodChoiceDTO{
		Value: "sla0", Label: "SLA 0",
	}, nil, nil)
	if err := ctrl.ApiCreateAlarmTimeperiod(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created models.AlarmTimeperiodChoice
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Source != "factum" || created.Value != "sla0" || created.Label != "SLA 0" {
		t.Fatalf("created = %+v", created)
	}

	c, rec = jsonRequest(t, http.MethodPost, "/api/dcim/alarm-timeperiods", models.AlarmTimeperiodChoiceDTO{
		Value: "sla0", Label: "dup",
	}, nil, nil)
	if err := ctrl.ApiCreateAlarmTimeperiod(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("dup status = %d, want 400", rec.Code)
	}

	id := strconv.FormatUint(uint64(created.ID), 10)
	c, rec = jsonRequest(t, http.MethodPut, "/api/dcim/alarm-timeperiods/"+id, models.AlarmTimeperiodChoiceDTO{
		Value: "sla1", Label: "SLA 1",
	}, []string{"id"}, []string{id})
	if err := ctrl.ApiUpdateAlarmTimeperiod(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}

	c, rec = jsonRequest(t, http.MethodDelete, "/api/dcim/alarm-timeperiods/"+id, nil, []string{"id"}, []string{id})
	if err := ctrl.ApiDeleteAlarmTimeperiod(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAlarmTimeperiodRenameCascadesAndDeleteInUse(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}

	row := models.AlarmTimeperiodChoice{Value: "sla0", Label: "SLA 0", Source: "factum"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "sw1", CfSource: "factum", CfAlarmTimeperiod: "sla0"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Interface{DeviceID: dev.ID, Name: "Eth1", CfAlarmTimeperiod: "sla0"}).Error; err != nil {
		t.Fatal(err)
	}
	dt := models.DeviceType{Model: "m", Slug: "m"}
	if err := db.Create(&dt).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InterfaceTemplate{DeviceTypeID: dt.ID, Name: "Eth1", AlarmTimeperiod: "sla0"}).Error; err != nil {
		t.Fatal(err)
	}

	id := strconv.FormatUint(uint64(row.ID), 10)
	c, rec := jsonRequest(t, http.MethodPut, "/api/dcim/alarm-timeperiods/"+id, models.AlarmTimeperiodChoiceDTO{
		Value: "sla1", Label: "SLA 1",
	}, []string{"id"}, []string{id})
	if err := ctrl.ApiUpdateAlarmTimeperiod(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("rename status = %d body=%s", rec.Code, rec.Body.String())
	}
	var gotDev models.Device
	if err := db.First(&gotDev, dev.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotDev.CfAlarmTimeperiod != "sla1" {
		t.Fatalf("device sla = %q", gotDev.CfAlarmTimeperiod)
	}
	var iface models.Interface
	if err := db.First(&iface, "name = ?", "Eth1").Error; err != nil {
		t.Fatal(err)
	}
	if iface.CfAlarmTimeperiod != "sla1" {
		t.Fatalf("interface sla = %q", iface.CfAlarmTimeperiod)
	}
	var tmpl models.InterfaceTemplate
	if err := db.First(&tmpl, "name = ?", "Eth1").Error; err != nil {
		t.Fatal(err)
	}
	if tmpl.AlarmTimeperiod != "sla1" {
		t.Fatalf("template sla = %q", tmpl.AlarmTimeperiod)
	}

	c, rec = jsonRequest(t, http.MethodDelete, "/api/dcim/alarm-timeperiods/"+id, nil, []string{"id"}, []string{id})
	if err := ctrl.ApiDeleteAlarmTimeperiod(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete in use status = %d, want 409 body=%s", rec.Code, rec.Body.String())
	}
}

func TestAlarmTimeperiodWritesRequireNetboxOff(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	s, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	s.NetboxApiURL = "http://netbox.test"
	s.NetboxApiToken = "tok"
	if err := db.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	handler := ctrl.requireNetboxOff(ctrl.ApiCreateAlarmTimeperiod)
	c, rec := jsonRequest(t, http.MethodPost, "/api/dcim/alarm-timeperiods", models.AlarmTimeperiodChoiceDTO{
		Value: "sla0", Label: "SLA 0",
	}, nil, nil)
	if err := handler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 body=%s", rec.Code, rec.Body.String())
	}
}

func TestGuardFactumCatalogAlarmTimeperiod(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	row := models.AlarmTimeperiodChoice{Value: "sla2", Label: "SLA 2", Source: "netbox"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatUint(uint64(row.ID), 10)
	next := func(c *echo.Context) error { return c.NoContent(http.StatusOK) }
	handler := ctrl.guardFactumCatalog("alarm timeperiod", next)

	c, rec := jsonRequest(t, http.MethodPut, "/api/dcim/alarm-timeperiods/"+id, nil, []string{"id"}, []string{id})
	if err := handler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 body=%s", rec.Code, rec.Body.String())
	}
}
