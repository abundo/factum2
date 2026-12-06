package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
)

func TestPeeringPreviewDoesNotLogSecret(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-prev", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: device.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	local, err := peering.CreateLocalAS(db, peering.LocalASInput{ASN: 65000, Name: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peering.CreateRouter(db, peering.RouterInput{DeviceID: device.ID, LocalASID: local.ID}); err != nil {
		t.Fatal(err)
	}
	table, err := peering.CreateTable(db, peering.TableInput{DeviceID: device.ID})
	if err != nil {
		t.Fatal(err)
	}
	ix, err := peering.CreateIX(db, peering.IXInput{Name: "NETNOD", Slug: "netnod-prev"})
	if err != nil {
		t.Fatal(err)
	}
	lan, err := peering.CreateIXLAN(db, ix.ID, peering.IXLANInput{Prefix4: "192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	att, err := peering.CreateIXAttachment(db, lan.ID, peering.IXAttachmentInput{
		DeviceID: device.ID, InterfaceID: iface.ID, LocalIP4: "192.0.2.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{Name: "CUSTPREV", Family: "ipv4", Origin: "manual", MaxLen: 32})
	if err != nil {
		t.Fatal(err)
	}
	if err := peering.ReplaceEntries(db, list.ID, []peering.EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	asn := int64(65001)
	group, err := peering.CreateGroup(db, peering.GroupInput{
		TableID: table.ID, Name: "PEER", RemoteASN: &asn, MD5Present: true, MD5Secret: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := peering.CreateSession(db, peering.SessionInput{
		TableID: table.ID, GroupID: &group.ID, Kind: "ix", IXAttachmentID: &att.ID,
		Family: "ipv4", PeerIP: "192.0.2.2", RemoteASN: &asn, Relationship: "peer",
		ImportKind: peering.KindPrefixList, ImportID: &list.ID,
		ExportKind: peering.KindPrefixList, ExportID: &list.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.DeviceSyncAuth{Name: device.Name, Username: "ops", Password: "pw"}).Error; err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	stub := &previewConfigDriver{config: "router bgp 65000\n"}
	ctrl := &Controller{DB: db, driverFn: func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		stub.calls++
		return stub, nil
	}}
	id := strconv.FormatUint(uint64(session.ID), 10)
	c, rec := jsonRequest(t, http.MethodPost, "/api/peering/sessions/1/preview", map[string]any{}, []string{"id"}, []string{id})
	if err := ctrl.ApiPeeringSessionPreview(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if stub.calls != 0 {
		t.Fatalf("default preview dialed %d times", stub.calls)
	}
	body := rec.Body.String()
	if strings.Contains(body, "redacted") {
		t.Fatalf("preview has a redacted field: %s", body)
	}
	if !strings.Contains(body, "password 0") || !strings.Contains(body, "s3cret") {
		t.Fatalf("commands missing the password line: %s", body)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["redacted"]; ok {
		t.Fatal("redacted key present")
	}
	if decoded["asn_check"] != "skipped" {
		t.Fatalf("asn_check = %v", decoded["asn_check"])
	}
	if strings.Contains(logs.String(), "s3cret") || strings.Contains(logs.String(), "password 0") {
		t.Fatalf("preview logged the slice: %s", logs.String())
	}

	c, rec = jsonRequest(t, http.MethodPost, "/api/peering/sessions/1/preview", map[string]any{"check_asn": true}, []string{"id"}, []string{id})
	if err := ctrl.ApiPeeringSessionPreview(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("check status %d %s", rec.Code, rec.Body.String())
	}
	if stub.calls != 1 || stub.gets != 1 {
		t.Fatalf("asn check calls=%d gets=%d", stub.calls, stub.gets)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["asn_check"] != "ok" {
		t.Fatalf("asn_check = %v", decoded["asn_check"])
	}
	if strings.Contains(logs.String(), "s3cret") {
		t.Fatalf("asn check logged the secret: %s", logs.String())
	}

	stub.config = "router bgp 65001\n"
	c, rec = jsonRequest(t, http.MethodPost, "/api/peering/sessions/1/preview", map[string]any{"check_asn": true}, []string{"id"}, []string{id})
	if err := ctrl.ApiPeeringSessionPreview(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bgp process asn mismatch") {
		t.Fatalf("mismatch %d %s", rec.Code, rec.Body.String())
	}
}

type previewConfigDriver struct {
	config string
	calls  int
	gets   int
}

func (d *previewConfigDriver) RunningConfigGet(bool) (*drivers.RunningConfigModel, error) {
	d.gets++
	return &drivers.RunningConfigModel{ConfigStr: d.config}, nil
}
func (d *previewConfigDriver) Exec(string) (*drivers.ExecModel, error) {
	return nil, errors.New("exec")
}
func (d *previewConfigDriver) RunningConfigSave() error { return errors.New("save") }
func (d *previewConfigDriver) GetInterfacesStatus() ([]*netboxtool.NBInterface, error) {
	return nil, errors.New("interfaces")
}
func (d *previewConfigDriver) SetInterfaceDescription(*netboxtool.NBInterface) error {
	return errors.New("desc")
}
func (d *previewConfigDriver) SetInterfaceDescriptions([]string, []*netboxtool.NBInterface) error {
	return errors.New("descs")
}
func (d *previewConfigDriver) SetInterfaceVLANs([]string, []*drivers.VLANConfig) error {
	return errors.New("vlans")
}
func (d *previewConfigDriver) Version() (*drivers.VersionModel, error) {
	return nil, errors.New("version")
}
func (d *previewConfigDriver) GetDeviceConfig() (*drivers.DeviceConfig, error) {
	return nil, errors.New("config")
}
func (d *previewConfigDriver) GetNeighbors() ([]*drivers.Neighbor, error) {
	return nil, errors.New("neighbors")
}
