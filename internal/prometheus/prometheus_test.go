package prometheus

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

func testClient(dest string) *FactumPrometheusClient {
	cfg := &util.ConfigPrometheus{
		CommonConfig: util.CommonConfig{DefaultDomain: "example.com"},
		DestFile:     dest,
		Module:       "if_mib",
		Auth:         "public_v2",
	}
	return &FactumPrometheusClient{
		PrometheusConfig: cfg,
		Prometheus:       NewPrometheusClient(*cfg),
	}
}

func TestFilterDevices(t *testing.T) {
	fpc := testClient("/tmp/snmp.json")
	fpc.PrometheusConfig.IgnoreDevices = "skip-me"
	fpc.PrometheusConfig.IgnorePlatforms = "windows"

	all := []*models.Device{
		{Name: "ok", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/24"},
		{Name: "disabled", Enabled: false, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.2/24"},
		{Name: "no-flag", Enabled: true, CfMonitorGrafana: false, PrimaryIPv4: "10.0.0.3/24"},
		{Name: "skip-me", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.4/24"},
		{Name: "win", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.5/24", Platform: "windows"},
		{Name: "no-ip", Enabled: true, CfMonitorGrafana: true},
	}
	got, counts := fpc.filterDevices(all)
	if len(got) != 1 || got[0].Name != "ok" {
		t.Fatalf("devices = %v, want [ok]", names(got))
	}
	if counts.notEnabled != 1 || counts.notMonitorGrafana != 1 || counts.ignoreDevice != 1 ||
		counts.ignorePlatform != 1 || counts.noPrimaryIP != 1 {
		t.Fatalf("counts = %+v", counts)
	}
}

func TestSaveTargetsJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snmp.json")
	fpc := testClient(path)

	devices := []*models.Device{
		{Name: "b-sw", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.2/24", Site: "dc1", Role: "access"},
		{Name: "a-sw", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/32"},
	}
	n, err := fpc.Prometheus.SaveTargets(path, devices)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("n = %d, want 2", n)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []fileSDTarget
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("json: %v\n%s", err, raw)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Targets[0] != "10.0.0.1" || got[0].Labels["device"] != "a-sw.example.com" {
		t.Fatalf("first = %+v, want a-sw.example.com at 10.0.0.1 (sorted)", got[0])
	}
	if got[1].Labels["site"] != "dc1" || got[1].Labels["role"] != "access" {
		t.Fatalf("second labels = %+v", got[1].Labels)
	}
	if got[0].Labels["module"] != "if_mib" || got[0].Labels["auth"] != "public_v2" {
		t.Fatalf("defaults missing: %+v", got[0].Labels)
	}
	if _, ok := got[0].Labels["vm"]; ok {
		t.Fatalf("physical device should omit vm label: %+v", got[0].Labels)
	}
}

func TestSaveTargetsDeviceCommunityAuth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snmp.json")
	auths := filepath.Join(dir, "communities.yml")
	fpc := testClient(path)
	devices := []*models.Device{
		{Name: "a", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/32"},
		{Name: "b", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.2/32", SNMPCommunity: "other"},
		{Name: "c", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.3/32", SNMPCommunity: "other"},
	}
	if _, err := fpc.Prometheus.SaveTargets(path, devices); err != nil {
		t.Fatal(err)
	}
	if err := fpc.Prometheus.SaveAuths(auths, devices); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []fileSDTarget
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got[0].Labels["auth"] != "public_v2" {
		t.Fatalf("default auth = %q", got[0].Labels["auth"])
	}
	if got[1].Labels["auth"] == "public_v2" || got[1].Labels["auth"] != got[2].Labels["auth"] {
		t.Fatalf("shared community auths = %q %q", got[1].Labels["auth"], got[2].Labels["auth"])
	}
	if strings.Contains(got[1].Labels["auth"], "other") {
		t.Fatalf("auth label contains the community: %q", got[1].Labels["auth"])
	}
	body, err := os.ReadFile(auths)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "community: \"other\"") || !strings.Contains(text, got[1].Labels["auth"]+":") {
		t.Fatalf("auths file:\n%s", text)
	}
	if strings.Contains(text, "public_v2") {
		t.Fatalf("generated auths must not redefine public_v2:\n%s", text)
	}
}

func TestSaveTargetsVMAndInventoryLabels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snmp.json")
	fpc := testClient(path)

	devices := []*models.Device{
		{
			Name: "sw1", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/32",
			Manufacturer: "Arista", ModelName: "7020R", Platform: "EOS",
		},
		{
			Name: "vm1", VM: true, Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.9/32",
			Site: "dc1", Role: "compute", Platform: "linux",
		},
	}
	if _, err := fpc.Prometheus.SaveTargets(path, devices); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []fileSDTarget
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("json: %v\n%s", err, raw)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Labels["device"] != "sw1.example.com" {
		t.Fatalf("first = %+v, want sw1.example.com (sorted)", got[0])
	}
	if got[0].Labels["manufacturer"] != "Arista" || got[0].Labels["model"] != "7020R" || got[0].Labels["platform"] != "EOS" {
		t.Fatalf("sw1 inventory labels = %+v", got[0].Labels)
	}
	if _, ok := got[0].Labels["vm"]; ok {
		t.Fatalf("sw1 should omit vm: %+v", got[0].Labels)
	}
	if got[1].Labels["device"] != "vm1.example.com" || got[1].Labels["vm"] != "true" {
		t.Fatalf("vm1 labels = %+v", got[1].Labels)
	}
}

func TestSaveTargetsDeviceName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snmp.json")

	qualified := testClient(path)
	devices := []*models.Device{
		{Name: "jok-ce2", PrimaryIPv4: "10.1.0.2/32"},
		{Name: "already.other.net", PrimaryIPv4: "10.1.0.3/32"},
	}
	if _, err := qualified.Prometheus.SaveTargets(path, devices); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []fileSDTarget
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("json: %v\n%s", err, raw)
	}
	if got[0].Labels["device"] != "already.other.net" || got[0].Targets[0] != "10.1.0.3" {
		t.Fatalf("qualified = %+v", got[0])
	}
	if got[1].Labels["device"] != "jok-ce2.example.com" || got[1].Targets[0] != "10.1.0.2" {
		t.Fatalf("short = %+v", got[1])
	}

	bare := &util.ConfigPrometheus{DestFile: path, Module: "if_mib", Auth: "public_v2"}
	client := &FactumPrometheusClient{
		PrometheusConfig: bare,
		Prometheus:       NewPrometheusClient(*bare),
	}
	if _, err := client.Prometheus.SaveTargets(path, devices[:1]); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("json: %v\n%s", err, raw)
	}
	if got[0].Labels["device"] != "jok-ce2" {
		t.Fatalf("empty domain device = %q", got[0].Labels["device"])
	}
}

func TestSaveTargetsEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snmp.json")
	fpc := testClient(path)
	n, err := fpc.Prometheus.SaveTargets(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("n = %d, want 0", n)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("body = %q, want []", raw)
	}
}

func TestSyncDevicesUnchangedSkipsReload(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "snmp.json")
	fpc := testClient(dest)
	reloads := 0
	fpc.PrometheusConfig.ReloadURL = "http://example.invalid/-/reload"
	fpc.Prometheus.c.ReloadURL = fpc.PrometheusConfig.ReloadURL
	fpc.Prometheus.reload = func() error {
		reloads++
		return nil
	}

	devices := []*models.Device{
		{Name: "r1", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/24"},
	}
	reporter := jobevent.NewConsoleReporter(os.Stdout)
	if err := fpc.syncDevices(reporter, devices); err != nil {
		t.Fatal(err)
	}
	if reloads != 1 {
		t.Fatalf("first run reloads = %d, want 1", reloads)
	}
	if err := fpc.syncDevices(reporter, devices); err != nil {
		t.Fatal(err)
	}
	if reloads != 1 {
		t.Fatalf("second run reloads = %d, want 1 (unchanged)", reloads)
	}
}

func TestSyncDevicesIgnoreRulesReload(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "snmp.json")
	cfg := filepath.Join(dir, "runtime.yml")
	initial := "job:\n  # factum-if-ignore:begin\n  - source_labels: [ifName]\n    regex: \"a^\"\n    action: drop\n  - source_labels: [ifDescr]\n    regex: \"a^\"\n    action: drop\n  - source_labels: [ifAlias]\n    regex: \"a^\"\n    action: drop\n  # factum-if-ignore:end\n"
	if err := os.WriteFile(cfg, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	fpc := testClient(dest)
	fpc.PrometheusConfig.IgnoreInterfaces = "Vlan.*"
	fpc.PrometheusConfig.ReloadURL = "http://example.invalid/-/reload"
	fpc.Prometheus.c.ReloadURL = fpc.PrometheusConfig.ReloadURL
	reloads := 0
	fpc.Prometheus.reload = func() error {
		reloads++
		return nil
	}
	devices := []*models.Device{
		{Name: "r1", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/24"},
	}
	if err := fpc.syncDevices(jobevent.NewConsoleReporter(os.Stdout), devices); err != nil {
		t.Fatal(err)
	}
	if reloads != 1 {
		t.Fatalf("reloads = %d, want 1", reloads)
	}
	raw, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"(?:Vlan.*)"`) {
		t.Fatalf("runtime.yml = %s", raw)
	}
	if err := fpc.syncDevices(jobevent.NewConsoleReporter(os.Stdout), devices); err != nil {
		t.Fatal(err)
	}
	if reloads != 1 {
		t.Fatalf("second reloads = %d, want 1", reloads)
	}

	fpc.PrometheusConfig.IgnoreInterfaces = "["
	if err := fpc.syncDevices(jobevent.NewConsoleReporter(os.Stdout), devices); err == nil {
		t.Fatal("invalid regexp should fail the sync")
	}
}

func TestSyncDevicesNoReloadURL(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "snmp.json")
	fpc := testClient(dest)
	fpc.Prometheus.reload = func() error {
		t.Fatal("reload should not be called when ReloadURL is empty")
		return nil
	}
	devices := []*models.Device{
		{Name: "r1", Enabled: true, CfMonitorGrafana: true, PrimaryIPv4: "10.0.0.1/24"},
	}
	if err := fpc.syncDevices(jobevent.NewConsoleReporter(os.Stdout), devices); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal(err)
	}
}

func TestValidate(t *testing.T) {
	fpc := &FactumPrometheusClient{PrometheusConfig: &util.ConfigPrometheus{}}
	if err := fpc.validate(); err == nil {
		t.Fatal("expected dest_file error")
	}
}

func TestInstallConfFileBindMountFallback(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "targets.json")
	tmp := dst + ".tmp"
	if err := os.WriteFile(dst, []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []byte("[\n  {\"targets\": [\"10.0.0.1\"]}\n]\n")
	if err := os.WriteFile(tmp, want, 0o644); err != nil {
		t.Fatal(err)
	}

	orig := renameFile
	renameFile = func(oldpath, newpath string) error {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EBUSY}
	}
	t.Cleanup(func() { renameFile = orig })

	changed, err := installConfFile(tmp, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("want changed")
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, want) {
		t.Fatalf("dst = %q, want %q", raw, want)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("tmp still present, stat err=%v", err)
	}
}

func names(devices []*models.Device) []string {
	out := make([]string, len(devices))
	for i, d := range devices {
		out[i] = d.Name
	}
	return out
}
