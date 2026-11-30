package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

func TestDeviceTypeUpdateSetsNetboxDefaultPlatform(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	mfr := models.Manufacturer{Name: "Acme", Slug: "acme", Source: "netbox", NetboxID: 7}
	plat := models.Platform{Name: "EOS", Slug: "eos", Source: "netbox", NetboxID: 9}
	if err := db.Create(&mfr).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&plat).Error; err != nil {
		t.Fatal(err)
	}
	row := models.DeviceType{
		ManufacturerID: mfr.ID, Model: "7050", Slug: "7050", Source: "netbox", NetboxID: 3,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	fake := &deviceTypeNetboxFake{}
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.NetboxApiURL = srv.URL
	settings.NetboxApiToken = "t"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}

	c, rec := jsonRequest(t, http.MethodPut, "/api/dcim/device-types/"+strconv.FormatUint(uint64(row.ID), 10), models.DeviceTypeDTO{
		ManufacturerID: mfr.ID, Model: "7050", Slug: "7050", PlatformID: plat.ID,
	}, []string{"id"}, []string{strconv.FormatUint(uint64(row.ID), 10)})
	if err := ctrl.ApiDeviceTypeUpdateChecked(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("update %d %s", rec.Code, rec.Body.String())
	}
	if got := fake.patch["default_platform"]; got != float64(9) {
		t.Fatalf("default_platform = %#v, want 9", got)
	}

	c, rec = jsonRequest(t, http.MethodPut, "/api/dcim/device-types/"+strconv.FormatUint(uint64(row.ID), 10), models.DeviceTypeDTO{
		ManufacturerID: mfr.ID, Model: "7050", Slug: "7050", PlatformID: 0,
	}, []string{"id"}, []string{strconv.FormatUint(uint64(row.ID), 10)})
	if err := ctrl.ApiDeviceTypeUpdateChecked(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("clear %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := fake.patch["default_platform"]; !ok || fake.patch["default_platform"] != nil {
		t.Fatalf("cleared default_platform = %#v, want null", fake.patch["default_platform"])
	}
}

type deviceTypeNetboxFake struct {
	mu    sync.Mutex
	patch map[string]any
}

func (f *deviceTypeNetboxFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/dcim/device-types/") {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.patch = body
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 3})
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
