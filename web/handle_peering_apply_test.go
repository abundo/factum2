package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// eosConfigureSessionPrefix is what eosELINESession adds to the name the
// handler passes. The device session is factum-eline-peering-<id> or
// factum-eline-peering-table-<id>. See internal/drivers/driver_arista_eos_eline.go.
const eosConfigureSessionPrefix = "factum-eline-"

func TestPeeringApplyEmptyDoesNotDial(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-empty", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	local, err := peering.CreateLocalAS(db, peering.LocalASInput{ASN: 65010, Name: "local-empty"})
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
	pending := models.PeeringDevicePush{DeviceID: device.ID, ObjectKind: peering.KindPrefixList, ObjectID: 1, State: "pending"}
	if err := db.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	stub := &applyDriver{config: "router bgp 65000\n"}
	builds := 0
	ctrl := &Controller{DB: db, driverFn: func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		builds++
		return stub, nil
	}}
	c, rec := jsonRequest(t, http.MethodPost, "/api/peering/tables/1/apply", map[string]any{}, []string{"id"}, []string{idStr(table.ID)})
	if err := ctrl.ApiPeeringTableApply(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "empty command list") {
		t.Fatalf("empty %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 || stub.gets != 0 || len(stub.calls) != 0 {
		t.Fatalf("empty dialed builds=%d gets=%d calls=%d", builds, stub.gets, len(stub.calls))
	}
	var row models.PeeringDevicePush
	if err := db.First(&row, pending.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.State != "pending" {
		t.Fatalf("push state = %s", row.State)
	}
}

func TestPeeringApplyVRPDoesNotDial(t *testing.T) {
	db, ctrl, lab := newApplyLab(t, "vrp", 65011)
	if err := db.Model(&models.Device{}).Where("id = ?", lab.device.ID).Update("platform", "vrp").Error; err != nil {
		t.Fatal(err)
	}
	stub := &applyDriver{config: "router bgp 65000\n"}
	builds := 0
	ctrl.driverFn = func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		builds++
		return stub, nil
	}
	rec := postApply(t, ctrl, lab.session.ID, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no CLI object for peering-bgp/vrp") {
		t.Fatalf("vrp %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 || len(stub.calls) != 0 {
		t.Fatalf("vrp dialed builds=%d calls=%d", builds, len(stub.calls))
	}
}

func TestPeeringApplyPushesAndRedacts(t *testing.T) {
	db, ctrl, lab := newApplyLab(t, "apply", 65012)
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	stub := &applyDriver{config: "router bgp 65012\n"}
	builds := 0
	plain := &previewConfigDriver{config: "router bgp 65012\n"}
	mode := "plain"
	ctrl.driverFn = func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		builds++
		if mode == "plain" {
			return plain, nil
		}
		return stub, nil
	}

	c, rec := jsonRequest(t, http.MethodPost, "/apply", map[string]any{}, []string{"id"}, []string{idStr(lab.session.ID)})
	c.Set("auth_method", "token")
	if err := ctrl.ApiPeeringSessionApply(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("token %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 {
		t.Fatalf("token dialed %d", builds)
	}

	if err := db.Where("name = ?", lab.device.Name).Delete(&models.DeviceSyncAuth{}).Error; err != nil {
		t.Fatal(err)
	}
	rec = postApply(t, ctrl, lab.session.ID, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bgp asn check unavailable") {
		t.Fatalf("creds %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 {
		t.Fatalf("missing creds dialed %d", builds)
	}
	if err := db.Create(&models.DeviceSyncAuth{Name: lab.device.Name, Username: "ops", Password: "pw"}).Error; err != nil {
		t.Fatal(err)
	}

	otherID := lab.table.ID + 99
	rec = postApply(t, ctrl, lab.session.ID, map[string]any{"table_id": otherID})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "table does not match the session") {
		t.Fatalf("table %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 {
		t.Fatalf("mismatch dialed %d", builds)
	}

	rec = postApply(t, ctrl, lab.session.ID, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "device does not apply CLI sessions") {
		t.Fatalf("applier %d %s", rec.Code, rec.Body.String())
	}
	if builds != 1 || plain.gets != 0 || len(stub.calls) != 0 {
		t.Fatalf("applier dialed builds=%d gets=%d", builds, plain.gets)
	}
	mode = "apply"

	stub.config = "router bgp 65013\n"
	rec = postApply(t, ctrl, lab.session.ID, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bgp process asn mismatch") {
		t.Fatalf("mismatch %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.calls) != 0 || stub.gets != 1 {
		t.Fatalf("asn check calls=%d gets=%d", len(stub.calls), stub.gets)
	}
	if state := pushRowState(t, db, lab.device.ID, lab.list.ID); state != "pending" {
		t.Fatalf("asn failure moved the row to %s", state)
	}
	stub.config = "router bgp 65012\n"

	stub.err = errors.New("configure failed password 0 s3cret")
	rec = postApplyUser(t, ctrl, lab.session.ID, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("fail %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cret") || strings.Contains(logs.String(), "s3cret") {
		t.Fatalf("secret leaked body=%s log=%s", rec.Body.String(), logs.String())
	}
	if !strings.Contains(logs.String(), "password 0 ***") {
		t.Fatalf("log was not redacted: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "device=edge-apply") || !strings.Contains(logs.String(), "session=peering-"+idStr(lab.session.ID)) || !strings.Contains(logs.String(), "vrf=") || !strings.Contains(logs.String(), "commands=") {
		t.Fatalf("apply log missing fields: %s", logs.String())
	}
	if strings.Contains(logs.String(), "203.0.113.0/24") || strings.Contains(rec.Body.String(), "203.0.113.0/24") {
		t.Fatalf("handler logged the slice: %s", logs.String())
	}
	if len(stub.calls) != 1 {
		t.Fatalf("failed apply calls=%d", len(stub.calls))
	}
	if state := pushRowState(t, db, lab.device.ID, lab.list.ID); state != "failed" {
		t.Fatalf("targeted row = %s", state)
	}
	if state := pushRowState(t, db, lab.other.ID, lab.list.ID); state != "pending" {
		t.Fatalf("other device row = %s", state)
	}
	failed, err := peering.GetSession(db, lab.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.PushState != "failed" || strings.Contains(failed.LastError, "s3cret") {
		t.Fatalf("session after error = %s %q", failed.PushState, failed.LastError)
	}
	stub.calls = nil
	stub.err = nil

	c, rec = jsonRequest(t, http.MethodPost, "/preview", map[string]any{}, []string{"id"}, []string{idStr(lab.session.ID)})
	if err := ctrl.ApiPeeringSessionPreview(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Commands []string `json:"commands"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	rec = postApplyUser(t, ctrl, lab.session.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply %d %s", rec.Code, rec.Body.String())
	}
	var applied map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied["push_state"] != "pushed" {
		t.Fatalf("apply body = %#v", applied)
	}
	if len(stub.calls) != 1 {
		t.Fatalf("session apply calls=%d", len(stub.calls))
	}
	call := stub.calls[0]
	if call.name != "peering-"+idStr(lab.session.ID) {
		t.Fatalf("session name = %s", call.name)
	}
	if eosConfigureSessionPrefix+call.name != "factum-eline-peering-"+idStr(lab.session.ID) {
		t.Fatalf("device session = %s", eosConfigureSessionPrefix+call.name)
	}
	if call.comment != "factum peering by Alice Andersson" {
		t.Fatalf("comment = %q", call.comment)
	}
	if !reflect.DeepEqual(preview.Commands, call.cmds) {
		t.Fatalf("preview != apply\npreview %v\napply %v", preview.Commands, call.cmds)
	}
	text := strings.Join(call.cmds, "\n")
	if !strings.Contains(text, "password 0") || !strings.Contains(text, "s3cret") {
		t.Fatalf("slice missing password: %s", text)
	}
	if strings.Contains(text, "no ip prefix-list") || strings.Contains(text, "no neighbor") || strings.Contains(text, "no router bgp") {
		t.Fatalf("first push rendered a remove: %s", text)
	}
	if strings.Contains(logs.String(), "s3cret") || strings.Contains(logs.String(), "203.0.113.0/24") {
		t.Fatalf("success log leaked the slice: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "level=INFO") {
		t.Fatalf("apply was not logged at info: %s", logs.String())
	}
	if state := pushRowState(t, db, lab.device.ID, lab.list.ID); state != "pushed" {
		t.Fatalf("pushed row = %s", state)
	}
	pushed, err := peering.GetSession(db, lab.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pushed.PushState != "pushed" || pushed.LastError != "" {
		t.Fatalf("session = %s %q", pushed.PushState, pushed.LastError)
	}
	stub.calls = nil

	second := lab.mustSession(t, "192.0.2.3")
	c, rec = jsonRequest(t, http.MethodPost, "/table-apply", map[string]any{}, []string{"id"}, []string{idStr(lab.table.ID)})
	c.Set("user", models.User{Name: "Alice Andersson"})
	if err := ctrl.ApiPeeringTableApply(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("table apply %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.calls) != 1 {
		t.Fatalf("table apply calls=%d", len(stub.calls))
	}
	call = stub.calls[0]
	if call.name != "peering-table-"+idStr(lab.table.ID) {
		t.Fatalf("table name = %s", call.name)
	}
	if !strings.Contains(logs.String(), "session=peering-table-"+idStr(lab.table.ID)) {
		t.Fatalf("table apply log: %s", logs.String())
	}
	if eosConfigureSessionPrefix+call.name != "factum-eline-peering-table-"+idStr(lab.table.ID) {
		t.Fatalf("device table session = %s", eosConfigureSessionPrefix+call.name)
	}
	text = strings.Join(call.cmds, "\n")
	if strings.Count(text, "no ip prefix-list "+lab.list.Name) != 1 {
		t.Fatalf("remove blob count in %s", text)
	}
	if strings.Contains(text, "no neighbor") || strings.Contains(text, "no router bgp") {
		t.Fatalf("table apply removed a neighbor: %s", text)
	}
	if state := pushRowState(t, db, lab.other.ID, lab.list.ID); state != "pending" {
		t.Fatalf("other device after table apply = %s", state)
	}
	stub.calls = nil

	rec = putSession(t, ctrl, lab, second, false, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "session is pushed") {
		t.Fatalf("disable %d %s", rec.Code, rec.Body.String())
	}
	c, rec = jsonRequest(t, http.MethodDelete, "/delete", nil, []string{"id"}, []string{idStr(second.ID)})
	if err := ctrl.ApiPeeringSessionDelete(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "session is pushed") {
		t.Fatalf("delete %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.calls) != 0 {
		t.Fatalf("rejected delete dialed %#v", stub.calls)
	}

	c, rec = jsonRequest(t, http.MethodDelete, "/delete?push=true", nil, []string{"id"}, []string{idStr(second.ID)})
	c.Set("user", models.User{Name: "Alice Andersson"})
	if err := ctrl.ApiPeeringSessionDelete(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("push delete %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.calls) != 1 {
		t.Fatalf("push delete calls=%d", len(stub.calls))
	}
	text = strings.Join(stub.calls[0].cmds, "\n")
	if strings.Count(text, "no neighbor 192.0.2.3") != 1 || strings.Contains(text, "no router bgp") {
		t.Fatalf("delete slice = %s", text)
	}
	if strings.Contains(text, "no ip prefix-list") {
		t.Fatalf("delete removed a shared list: %s", text)
	}
	var gone models.PeeringSession
	err = db.First(&gone, second.ID).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted session err=%v row=%+v", err, gone)
	}
	if state := pushRowState(t, db, lab.device.ID, lab.list.ID); state != "pushed" {
		t.Fatalf("shared list after delete = %s", state)
	}
	kept, err := peering.GetSession(db, lab.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if kept.PushState != "pushed" {
		t.Fatalf("remaining session = %s", kept.PushState)
	}
	before := len(stub.calls)
	c, rec = jsonRequest(t, http.MethodDelete, "/delete?force=true", nil, []string{"id"}, []string{idStr(lab.session.ID)})
	if err := ctrl.ApiPeeringSessionDelete(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("force %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.calls) != before {
		t.Fatalf("force dialed")
	}
	if !strings.Contains(logs.String(), peering.ForgottenWithoutPush) {
		t.Fatalf("force was not audited: %s", logs.String())
	}
	err = db.First(&gone, lab.session.ID).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("forced session err=%v", err)
	}
}

type applyLab struct {
	device  models.Device
	other   models.Device
	table   *models.PeeringTable
	list    *models.PeeringPrefixList
	group   *models.PeeringGroup
	att     *models.PeeringIXAttachment
	session *models.PeeringSession
	asn     int64
	db      *gorm.DB
}

func newApplyLab(t *testing.T, slug string, localASN int64) (*gorm.DB, *Controller, *applyLab) {
	t.Helper()
	db := newTestDB(t)
	lab := &applyLab{db: db, asn: 65001}
	lab.device = models.Device{Name: "edge-" + slug, Platform: "eos"}
	if err := db.Create(&lab.device).Error; err != nil {
		t.Fatal(err)
	}
	lab.other = models.Device{Name: "other-" + slug, Platform: "eos"}
	if err := db.Create(&lab.other).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: lab.device.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	local, err := peering.CreateLocalAS(db, peering.LocalASInput{ASN: localASN, Name: "local-" + slug})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peering.CreateRouter(db, peering.RouterInput{DeviceID: lab.device.ID, LocalASID: local.ID}); err != nil {
		t.Fatal(err)
	}
	lab.table, err = peering.CreateTable(db, peering.TableInput{DeviceID: lab.device.ID})
	if err != nil {
		t.Fatal(err)
	}
	ix, err := peering.CreateIX(db, peering.IXInput{Name: "NETNOD", Slug: "netnod-" + slug})
	if err != nil {
		t.Fatal(err)
	}
	lan, err := peering.CreateIXLAN(db, ix.ID, peering.IXLANInput{Prefix4: "192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	lab.att, err = peering.CreateIXAttachment(db, lan.ID, peering.IXAttachmentInput{
		DeviceID: lab.device.ID, InterfaceID: iface.ID, LocalIP4: "192.0.2.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	lab.list, err = peering.CreatePrefixList(db, peering.PrefixListInput{Name: "CUST" + strings.ToUpper(slug), Family: "ipv4", Origin: "manual", MaxLen: 32})
	if err != nil {
		t.Fatal(err)
	}
	if err := peering.ReplaceEntries(db, lab.list.ID, []peering.EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	lab.group, err = peering.CreateGroup(db, peering.GroupInput{
		TableID: lab.table.ID, Name: "PEER", RemoteASN: &lab.asn, MD5Present: true, MD5Secret: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	lab.session = lab.mustSession(t, "192.0.2.2")
	if err := db.Create(&models.DeviceSyncAuth{Name: lab.device.Name, Username: "ops", Password: "pw"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: lab.device.ID, ObjectKind: peering.KindPrefixList, ObjectID: lab.list.ID, State: "pending",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: lab.other.ID, ObjectKind: peering.KindPrefixList, ObjectID: lab.list.ID, State: "pending",
	}).Error; err != nil {
		t.Fatal(err)
	}
	return db, &Controller{DB: db}, lab
}

func (lab *applyLab) mustSession(t *testing.T, peer string) *models.PeeringSession {
	t.Helper()
	row, err := peering.CreateSession(lab.db, peering.SessionInput{
		TableID: lab.table.ID, GroupID: &lab.group.ID, Kind: "ix", IXAttachmentID: &lab.att.ID,
		Family: "ipv4", PeerIP: peer, RemoteASN: &lab.asn, Relationship: "peer",
		ImportKind: peering.KindPrefixList, ImportID: &lab.list.ID,
		ExportKind: peering.KindPrefixList, ExportID: &lab.list.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func postApply(t *testing.T, ctrl *Controller, sessionID uint, body any) *httptest.ResponseRecorder {
	t.Helper()
	return postApplyUser(t, ctrl, sessionID, body)
}

func postApplyUser(t *testing.T, ctrl *Controller, sessionID uint, body any) *httptest.ResponseRecorder {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	c, rec := jsonRequest(t, http.MethodPost, "/apply", body, []string{"id"}, []string{idStr(sessionID)})
	c.Set("user", models.User{Name: "Alice Andersson"})
	if err := ctrl.ApiPeeringSessionApply(c); err != nil {
		t.Fatal(err)
	}
	return rec
}

func putSession(t *testing.T, ctrl *Controller, lab *applyLab, session *models.PeeringSession, enabled bool, query string) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{
		"table_id": lab.table.ID, "group_id": lab.group.ID, "kind": "ix",
		"ix_attachment_id": lab.att.ID, "family": "ipv4", "peer_ip": session.PeerIP,
		"remote_asn": lab.asn, "relationship": "peer",
		"import_policy_kind": peering.KindPrefixList, "import_policy_id": lab.list.ID,
		"export_policy_kind": peering.KindPrefixList, "export_policy_id": lab.list.ID,
		"enabled": enabled,
	}
	c, rec := jsonRequest(t, http.MethodPut, "/session"+query, body, []string{"id"}, []string{idStr(session.ID)})
	if err := ctrl.ApiPeeringSessionUpdate(c); err != nil {
		t.Fatal(err)
	}
	return rec
}

func pushRowState(t *testing.T, db *gorm.DB, deviceID, listID uint) string {
	t.Helper()
	var row models.PeeringDevicePush
	err := db.Where("device_id = ? AND object_kind = ? AND object_id = ?", deviceID, peering.KindPrefixList, listID).First(&row).Error
	if err != nil {
		t.Fatal(err)
	}
	return row.State
}

func idStr(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}

type applyCall struct {
	name    string
	comment string
	cmds    []string
}

type applyDriver struct {
	config string
	err    error
	gets   int
	calls  []applyCall
}

func (d *applyDriver) ApplyCLISession(name string, cmds []string, comment string) error {
	d.calls = append(d.calls, applyCall{name: name, comment: comment, cmds: append([]string(nil), cmds...)})
	return d.err
}
func (d *applyDriver) RunningConfigGet(bool) (*drivers.RunningConfigModel, error) {
	d.gets++
	return &drivers.RunningConfigModel{ConfigStr: d.config}, nil
}
func (d *applyDriver) Exec(string) (*drivers.ExecModel, error) { return nil, errors.New("exec") }
func (d *applyDriver) RunningConfigSave() error                { return errors.New("save") }
func (d *applyDriver) GetInterfacesStatus() ([]*netboxtool.NBInterface, error) {
	return nil, errors.New("interfaces")
}
func (d *applyDriver) SetInterfaceDescription(*netboxtool.NBInterface) error {
	return errors.New("desc")
}
func (d *applyDriver) SetInterfaceDescriptions([]string, []*netboxtool.NBInterface) error {
	return errors.New("descs")
}
func (d *applyDriver) SetInterfaceVLANs([]string, []*drivers.VLANConfig) error {
	return errors.New("vlans")
}
func (d *applyDriver) Version() (*drivers.VersionModel, error) {
	return nil, errors.New("version")
}
func (d *applyDriver) GetDeviceConfig() (*drivers.DeviceConfig, error) {
	return nil, errors.New("config")
}
func (d *applyDriver) GetNeighbors() ([]*drivers.Neighbor, error) {
	return nil, errors.New("neighbors")
}
