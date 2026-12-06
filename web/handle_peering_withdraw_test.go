package web

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
)

func TestPeeringWithdrawRemoveOnly(t *testing.T) {
	db := newTestDB(t)
	first := models.Device{Name: "edge-wd-a", Platform: "eos"}
	second := models.Device{Name: "edge-wd-b", Platform: "eos"}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{first.Name, second.Name} {
		if err := db.Create(&models.DeviceSyncAuth{Name: name, Username: "ops", Password: "pw"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{Name: "WDRAWWEB", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if err := peering.ReplaceEntries(db, list.ID, []peering.EntryInput{{Prefix: "198.51.100.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{first.ID, second.ID} {
		if err := db.Create(&models.PeeringDevicePush{
			DeviceID: id, ObjectKind: peering.KindPrefixList, ObjectID: list.ID, State: "pushed",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	stub := &applyDriver{}
	ctrl := &Controller{DB: db, driverFn: func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		return stub, nil
	}}
	c, rec := jsonRequest(t, http.MethodPost, "/withdraw", nil, []string{"id"}, []string{idStr(list.ID)})
	c.Set("auth_method", "token")
	if err := ctrl.ApiPeeringPrefixListWithdraw(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "service token cannot apply") {
		t.Fatalf("token %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.calls) != 0 || stub.gets != 0 {
		t.Fatalf("token dialed calls=%d gets=%d", len(stub.calls), stub.gets)
	}

	c, rec = jsonRequest(t, http.MethodPost, "/withdraw", nil, []string{"id"}, []string{idStr(list.ID)})
	if err := ctrl.ApiPeeringPrefixListWithdraw(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"devices":2`) {
		t.Fatalf("withdraw %d %s", rec.Code, rec.Body.String())
	}
	if stub.gets != 0 || len(stub.calls) != 2 {
		t.Fatalf("gets=%d calls=%d", stub.gets, len(stub.calls))
	}
	for _, call := range stub.calls {
		if call.name != "peering-list-"+idStr(list.ID) {
			t.Fatalf("name = %s", call.name)
		}
		got := strings.Join(call.cmds, "\n")
		if got != "no ip prefix-list WDRAWWEB" || strings.Contains(got, "198.51.100") || strings.Contains(got, "permit") {
			t.Fatalf("cmds = %q", got)
		}
		if strings.Contains(logs.String(), got) {
			t.Fatal("handler logged the command list")
		}
	}
	var n int64
	if err := db.Model(&models.PeeringDevicePush{}).Where("object_id = ?", list.ID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("push rows left = %d", n)
	}
	var entries int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ?", list.ID).Count(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Fatalf("entries = %d", entries)
	}
}

func TestPeeringWithdrawReferencedDoesNotDial(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-wd-ref", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{Name: "WDRAWREFWEB", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	rm, err := peering.CreateRouteMap(db, peering.RouteMapInput{Name: "WDRAWMAPWEB", Family: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringRouteMapClause{
		RouteMapID: rm.ID, Seq: 10, Action: "permit", MatchPrefixListID: &list.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: device.ID, ObjectKind: peering.KindPrefixList, ObjectID: list.ID, State: "pushed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	stub := &applyDriver{}
	builds := 0
	ctrl := &Controller{DB: db, driverFn: func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		builds++
		return stub, nil
	}}
	c, rec := jsonRequest(t, http.MethodPost, "/withdraw", nil, []string{"id"}, []string{idStr(list.ID)})
	if err := ctrl.ApiPeeringPrefixListWithdraw(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "object is still referenced") {
		t.Fatalf("referenced %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 || len(stub.calls) != 0 {
		t.Fatalf("referenced dialed builds=%d calls=%d", builds, len(stub.calls))
	}
	var row models.PeeringDevicePush
	if err := db.Where("object_id = ?", list.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.State != "pushed" {
		t.Fatalf("state = %s", row.State)
	}
}

func TestPeeringWithdrawNoneDoesNotDial(t *testing.T) {
	db := newTestDB(t)
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{Name: "WDRAWNONEWEB", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	stub := &applyDriver{}
	builds := 0
	ctrl := &Controller{DB: db, driverFn: func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		builds++
		return stub, nil
	}}
	c, rec := jsonRequest(t, http.MethodPost, "/withdraw", nil, []string{"id"}, []string{idStr(list.ID)})
	if err := ctrl.ApiPeeringPrefixListWithdraw(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"devices":0`) {
		t.Fatalf("none %d %s", rec.Code, rec.Body.String())
	}
	if builds != 0 || len(stub.calls) != 0 {
		t.Fatalf("none dialed")
	}
}

func TestPeeringWithdrawFailureKeepsEarlierDeviceClear(t *testing.T) {
	db := newTestDB(t)
	first := models.Device{Name: "edge-wd-ok", Platform: "eos"}
	second := models.Device{Name: "edge-wd-bad", Platform: "eos"}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{first.Name, second.Name} {
		if err := db.Create(&models.DeviceSyncAuth{Name: name, Username: "ops", Password: "pw"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	list, err := peering.CreatePrefixList(db, peering.PrefixListInput{Name: "WDRAWFAIL", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{first.ID, second.ID} {
		if err := db.Create(&models.PeeringDevicePush{
			DeviceID: id, ObjectKind: peering.KindPrefixList, ObjectID: list.ID, State: "pushed",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	stub := &failSecondDriver{}
	ctrl := &Controller{DB: db, driverFn: func(*models.Device, deviceCredentialsRequest, *models.Settings) (drivers.DriverClient, error) {
		return stub, nil
	}}
	c, rec := jsonRequest(t, http.MethodPost, "/withdraw", nil, []string{"id"}, []string{idStr(list.ID)})
	if err := ctrl.ApiPeeringPrefixListWithdraw(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "s3cret") || !strings.Contains(rec.Body.String(), "password 0 ***") {
		t.Fatalf("fail %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(logs.String(), "s3cret") || strings.Contains(logs.String(), "no ip prefix-list") {
		t.Fatalf("log leaked: %s", logs.String())
	}
	if stub.gets != 0 || len(stub.calls) != 2 {
		t.Fatalf("gets=%d calls=%d", stub.gets, len(stub.calls))
	}
	var left []models.PeeringDevicePush
	if err := db.Where("object_id = ?", list.ID).Find(&left).Error; err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].DeviceID != second.ID || left[0].State != "failed" || strings.Contains(left[0].LastError, "s3cret") {
		t.Fatalf("left = %+v", left)
	}
}

type failSecondDriver struct {
	applyDriver
}

func (d *failSecondDriver) ApplyCLISession(name string, cmds []string, comment string) error {
	d.calls = append(d.calls, applyCall{name: name, comment: comment, cmds: append([]string(nil), cmds...)})
	if len(d.calls) > 1 {
		return errors.New("password 0 s3cret")
	}
	return nil
}
