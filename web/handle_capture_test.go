package web

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/models"
)

func TestCaptureSlotsRestartWaitsForTeardown(t *testing.T) {
	slots := newCaptureSlots()
	release, err := slots.acquire(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() {
		rel, err := slots.acquire(context.Background(), 7)
		if err != nil {
			errc <- err
			return
		}
		rel()
		errc <- nil
	}()
	select {
	case err := <-errc:
		t.Fatalf("second acquire finished while the first capture was still held: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second acquire did not proceed after the first capture was released")
	}
}

func TestCaptureSlotsCancelWhileWaiting(t *testing.T) {
	slots := newCaptureSlots()
	release, err := slots.acquire(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := slots.acquire(ctx, 7)
		errc <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("acquire did not return when the request was cancelled")
	}
	other, err := slots.acquire(context.Background(), 8)
	if err != nil {
		t.Fatal(err)
	}
	other()
}

func TestCaptureSlotsCapDoesNotWait(t *testing.T) {
	slots := newCaptureSlots()
	var rels []func()
	for id := uint(1); id <= captureMaxSessions; id++ {
		rel, err := slots.acquire(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		rels = append(rels, rel)
	}
	t.Cleanup(func() {
		for _, rel := range rels {
			rel()
		}
	})
	_, err := slots.acquire(context.Background(), 99)
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("err = %v, want the session cap", err)
	}
}

func TestApiCaptureRejectsFilter(t *testing.T) {
	ctrl := &Controller{}
	c, rec := jsonRequest(t, http.MethodPost, "/api/capture", captureStartRequest{
		DeviceID: 1, InterfaceID: 2, Filter: "host 192.0.2.1; reboot",
	}, nil, nil)
	if err := ctrl.ApiCapture(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestApiCaptureRejectsUnsupportedPlatform(t *testing.T) {
	db := newTestDB(t)
	dev := models.Device{Name: "lab-sw", Platform: "sros"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: dev.ID, Name: "1/1/1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	ctrl := &Controller{DB: db}
	called := false
	ctrl.driverFn = func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		called = true
		return nil, nil
	}
	c, rec := jsonRequest(t, http.MethodPost, "/api/capture", captureStartRequest{
		DeviceID: dev.ID, InterfaceID: iface.ID,
	}, nil, nil)
	if err := ctrl.ApiCapture(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("driver was built for an unsupported platform")
	}
}

type captureDriverStub struct {
	elinePackStub
	packets  []byte
	tornDown bool
}

func (s *captureDriverStub) SetupPortMirror(context.Context, drivers.PortMirrorRequest) (*drivers.PortMirrorSession, error) {
	return &drivers.PortMirrorSession{
		Name:      "factum2",
		Interface: "mirror0",
		Packets:   io.NopCloser(bytes.NewReader(s.packets)),
	}, nil
}

func (s *captureDriverStub) TeardownPortMirror(context.Context, *drivers.PortMirrorSession) error {
	s.tornDown = true
	return nil
}

func TestApiCaptureStreamsPcapAndTearsDown(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&models.DeviceSyncAuth{
		Name: "default", Username: "sync", Password: "secret",
	}).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "lab-eos.example", Platform: "EOS"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: dev.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	header := make([]byte, 24)
	binary.LittleEndian.PutUint32(header, 0xa1b2c3d4)
	stub := &captureDriverStub{packets: append(header, 0x01, 0x02, 0x03, 0x04)}
	ctrl := &Controller{DB: db}
	ctrl.driverFn = func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		return stub, nil
	}
	c, rec := jsonRequest(t, http.MethodPost, "/api/capture", captureStartRequest{
		DeviceID: dev.ID, InterfaceID: iface.ID, Filter: "udp port 4789", MaxPackets: 10, MaxSeconds: 30,
	}, nil, nil)
	if err := ctrl.ApiCapture(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), stub.packets) {
		t.Fatalf("body = %d bytes, want %d", rec.Body.Len(), len(stub.packets))
	}
	if !stub.tornDown {
		t.Fatal("mirror was not torn down")
	}
}

func TestApiCapturePlatforms(t *testing.T) {
	ctrl := &Controller{}
	c, rec := jsonRequest(t, http.MethodGet, "/api/capture/platforms", nil, nil, nil)
	if err := ctrl.ApiCapturePlatforms(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`"platform":"eos"`, `"Ethernet"`, `"Port-Channel"`, `"Recirc-Channel"`} {
		if !bytes.Contains(rec.Body.Bytes(), []byte(want)) {
			t.Fatalf("body = %s, missing %s", body, want)
		}
	}
}

func TestApiCaptureRejectsUnsupportedInterface(t *testing.T) {
	db := newTestDB(t)
	dev := models.Device{Name: "lab-eos.example", Platform: "EOS"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: dev.ID, Name: "Vlan100"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	called := false
	ctrl := &Controller{DB: db}
	ctrl.driverFn = func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		called = true
		return nil, nil
	}
	c, rec := jsonRequest(t, http.MethodPost, "/api/capture", captureStartRequest{
		DeviceID: dev.ID, InterfaceID: iface.ID,
	}, nil, nil)
	if err := ctrl.ApiCapture(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("driver was built for an interface EOS cannot mirror")
	}
}

func TestHandleWiregasm(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wiregasm.js"), []byte("/* wiregasm */"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctrl := &Controller{WiregasmDir: dir}
	c, rec := jsonRequest(t, http.MethodGet, "/wiregasm/wiregasm.js", nil, []string{"name"}, []string{"wiregasm.js"})
	if err := ctrl.handleWiregasm(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("wiregasm")) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	c, rec = jsonRequest(t, http.MethodGet, "/wiregasm/other.js", nil, []string{"name"}, []string{"other.js"})
	if err := ctrl.handleWiregasm(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleWiregasmUsesBundleWhenDiskMisses(t *testing.T) {
	orig := openBundledWiregasm
	t.Cleanup(func() { openBundledWiregasm = orig })
	openBundledWiregasm = func(name string) (fs.File, error) {
		return fstest.MapFS{
			"wiregasm.js": &fstest.MapFile{Data: []byte("/* bundled */")},
		}.Open(name)
	}
	ctrl := &Controller{WiregasmDir: t.TempDir()}
	c, rec := jsonRequest(t, http.MethodGet, "/wiregasm/wiregasm.js", nil, []string{"name"}, []string{"wiregasm.js"})
	if err := ctrl.handleWiregasm(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("bundled")) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleWiregasmDiskWinsOverBundle(t *testing.T) {
	orig := openBundledWiregasm
	t.Cleanup(func() { openBundledWiregasm = orig })
	openBundledWiregasm = func(name string) (fs.File, error) {
		return fstest.MapFS{
			"wiregasm.js": &fstest.MapFile{Data: []byte("/* bundled */")},
		}.Open(name)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wiregasm.js"), []byte("/* disk */"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctrl := &Controller{WiregasmDir: dir}
	c, rec := jsonRequest(t, http.MethodGet, "/wiregasm/wiregasm.js", nil, []string{"name"}, []string{"wiregasm.js"})
	if err := ctrl.handleWiregasm(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("disk")) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("bundled")) {
		t.Fatalf("served the bundle: %s", rec.Body.String())
	}
}

func TestHandleWiregasmMissing(t *testing.T) {
	orig := openBundledWiregasm
	t.Cleanup(func() { openBundledWiregasm = orig })
	openBundledWiregasm = func(string) (fs.File, error) {
		return nil, fs.ErrNotExist
	}
	dir := t.TempDir()
	ctrl := &Controller{WiregasmDir: dir}
	c, rec := jsonRequest(t, http.MethodGet, "/wiregasm/wiregasm.js", nil, []string{"name"}, []string{"wiregasm.js"})
	if err := ctrl.handleWiregasm(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotFound || !bytes.Contains(rec.Body.Bytes(), []byte("make wiregasm")) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
