package maps

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/metrics"
	"github.com/abundo/factum2/internal/providers/icingastatus"
	"github.com/abundo/factum2/internal/providers/promql"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
)

func TestStateLiveMetricsAndProviderFailure(t *testing.T) {
	db := newTestDB(t)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.DefaultDomain = "example.com"
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}

	devA := models.Device{Name: "sw1", PrimaryIPv4: "10.0.0.1/32", CfMonitorGrafana: true, CfMonitorIcinga: true}
	devB := models.Device{Name: "sw2", PrimaryIPv4: "10.0.0.2/32", CfMonitorGrafana: true}
	if err := db.Create(&devA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&devB).Error; err != nil {
		t.Fatal(err)
	}
	ifaceA := models.Interface{DeviceID: devA.ID, Name: "Ethernet1", Enabled: true}
	ifaceB := models.Interface{DeviceID: devB.ID, Name: "Ethernet2", Enabled: true}
	if err := db.Create(&ifaceA).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ifaceB).Error; err != nil {
		t.Fatal(err)
	}

	now := time.Unix(1_700_000_000, 0).UTC()
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case containsAll(q, "ifHCOutOctets", "10.0.0.1", "Ethernet1"):
			_, _ = w.Write([]byte(vectorJSON(now, 1_000_000_000, `{"instance":"10.0.0.1","ifName":"Ethernet1"}`)))
		case containsAll(q, "ifHCInOctets", "10.0.0.2", "Ethernet2"):
			_, _ = w.Write([]byte(vectorJSON(now, 500_000_000, `{"instance":"10.0.0.2","ifName":"Ethernet2"}`)))
		case containsAll(q, "ifHighSpeed"):
			_, _ = w.Write([]byte(vectorJSON(now, 10_000_000_000, `{"instance":"10.0.0.1","ifName":"Ethernet1"}`)))
		default:
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
		}
	}))
	defer prom.Close()

	icinga := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"results":[{
				"name":"sw1.example.com",
				"attrs":{
					"state":0,
					"address":"10.0.0.1",
					"last_hard_state":0,
					"last_hard_state_change":1700000000,
					"acknowledgement":0,
					"last_check_result":{"output":"PING OK"}
				}
			}]
		}`))
	}))
	defer icinga.Close()

	doc := EmptyDocument("Core")
	doc.Nodes = []Node{
		{ID: "n1", Kind: "device", Resource: &Resource{Kind: "device", ID: devA.ID}, Position: Position{X: 0, Y: 0}, Data: NodeData{DeviceID: devA.ID, DeviceName: "sw1"}},
		{ID: "n2", Kind: "device", Resource: &Resource{Kind: "device", ID: devB.ID}, Position: Position{X: 100, Y: 0}, Data: NodeData{DeviceID: devB.ID, DeviceName: "sw2"}},
	}
	doc.Edges = []Edge{{
		ID: "e1", Source: "n1", Target: "n2", Kind: "bidirectional-link",
		Bindings: &EdgeBindSet{
			SourceToTarget: &MetricBinding{ResourceID: ifaceA.ID, Metric: "interface_tx_bps"},
			TargetToSource: &MetricBinding{ResourceID: ifaceB.ID, Metric: "interface_rx_bps"},
		},
	}}
	created, err := Create(db, 1, CreateInput{Name: "Core"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Save(db, created.ID, 1, SaveInput{Revision: 1, Name: "Core", Document: doc})
	if err != nil {
		t.Fatal(err)
	}

	snap, err := State(context.Background(), db, saved.ID, LiveDeps{
		PromQL: promql.New(prom.URL),
		Icinga: icingastatus.New(icinga.URL, "u", "p"),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Providers["prometheus"].OK || !snap.Providers["icinga"].OK {
		t.Fatalf("providers %+v", snap.Providers)
	}
	edge := snap.Edges["e1"]
	if edge.SourceToTarget == nil || edge.SourceToTarget.Quality != QualityFresh || edge.SourceToTarget.Value == nil || *edge.SourceToTarget.Value != 1_000_000_000 {
		t.Fatalf("fwd %+v", edge.SourceToTarget)
	}
	if edge.SourceToTarget.UtilizationPct == nil || *edge.SourceToTarget.UtilizationPct != 10 {
		t.Fatalf("util %+v", edge.SourceToTarget.UtilizationPct)
	}
	if snap.Nodes["n1"].Status == nil || snap.Nodes["n1"].Status.State != "ok" {
		t.Fatalf("node1 %+v", snap.Nodes["n1"])
	}
	if snap.Nodes["n2"].Status == nil || snap.Nodes["n2"].Status.Quality != QualityMissing {
		t.Fatalf("node2 missing host should be missing not down: %+v", snap.Nodes["n2"])
	}

	// Persist layout again and confirm live values are not in the document.
	reloaded, err := Get(db, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(reloaded.Document)
	if containsAll(string(raw), "utilization_pct", "1000000000") {
		t.Fatalf("layout stored live metrics: %s", raw)
	}
}

func TestStatePrefersNativeOverPrometheus(t *testing.T) {
	db := newTestDB(t)
	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	on := true
	settings.NativeMonitorEnabled = &on
	if err := db.Save(settings).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "sw1", PrimaryIPv4: "10.0.0.1/32"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: dev.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0).UTC()
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(q, "factum_interface_transmit_bytes_total") && strings.Contains(q, metrics.ResourceLabel(iface.ID)) {
			_, _ = w.Write([]byte(vectorJSON(now, 42, `{"resource_id":"`+metrics.ResourceLabel(iface.ID)+`"}`)))
			return
		}
		if strings.Contains(q, "factum_interface_speed") {
			_, _ = w.Write([]byte(vectorJSON(now, 100, `{"resource_id":"`+metrics.ResourceLabel(iface.ID)+`"}`)))
			return
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer native.Close()
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(vectorJSON(now, 999, `{"instance":"10.0.0.1","ifName":"Ethernet1"}`)))
	}))
	defer prom.Close()

	doc := EmptyDocument("n")
	doc.Nodes = []Node{
		{ID: "n1", Kind: "device", Resource: &Resource{Kind: "device", ID: dev.ID}, Position: Position{}, Data: NodeData{DeviceID: dev.ID}},
		{ID: "n2", Kind: "device", Resource: &Resource{Kind: "device", ID: dev.ID}, Position: Position{X: 1}, Data: NodeData{DeviceID: dev.ID}},
	}
	doc.Edges = []Edge{{
		ID: "e1", Source: "n1", Target: "n2", Kind: "bidirectional-link",
		Bindings: &EdgeBindSet{SourceToTarget: &MetricBinding{ResourceID: iface.ID, Metric: "interface_tx_bps"}},
	}}
	created, err := Create(db, 1, CreateInput{Name: "n"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Save(db, created.ID, 1, SaveInput{Revision: 1, Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := State(context.Background(), db, saved.ID, LiveDeps{
		PromQL: promql.New(prom.URL),
		Native: promql.New(native.URL),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	m := snap.Edges["e1"].SourceToTarget
	if m == nil || m.Provider != "native" || m.Value == nil || *m.Value != 42 {
		t.Fatalf("want native 42, got %+v", m)
	}
	if !snap.Providers["native"].OK {
		t.Fatalf("native health %+v", snap.Providers["native"])
	}
}

func TestStateProviderFailureNotZero(t *testing.T) {
	db := newTestDB(t)
	dev := models.Device{Name: "sw1", PrimaryIPv4: "10.0.0.1/32"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: dev.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	doc := EmptyDocument("x")
	doc.Nodes = []Node{{ID: "n1", Kind: "device", Resource: &Resource{Kind: "device", ID: dev.ID}, Position: Position{}, Data: NodeData{DeviceID: dev.ID}}}
	doc.Edges = []Edge{{
		ID: "e1", Source: "n1", Target: "n1", Kind: "bidirectional-link",
		Bindings: &EdgeBindSet{SourceToTarget: &MetricBinding{ResourceID: iface.ID, Metric: "interface_tx_bps"}},
	}}
	// Allow self-edge only after normalize — use two nodes for validity.
	doc.Nodes = append(doc.Nodes, Node{ID: "n2", Kind: "device", Resource: &Resource{Kind: "device", ID: dev.ID}, Position: Position{X: 1}, Data: NodeData{DeviceID: dev.ID}})
	doc.Edges[0].Target = "n2"

	created, err := Create(db, 1, CreateInput{Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Save(db, created.ID, 1, SaveInput{Revision: 1, Document: doc})
	if err != nil {
		t.Fatal(err)
	}

	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("nope"))
	}))
	defer down.Close()

	snap, err := State(context.Background(), db, saved.ID, LiveDeps{
		PromQL: promql.New(down.URL),
		Icinga: icingastatus.New(down.URL, "u", "p"),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := snap.Edges["e1"].SourceToTarget
	if m == nil || m.Quality != QualityError || m.Value != nil {
		t.Fatalf("want error with null value, got %+v", m)
	}
	if snap.Providers["prometheus"].OK {
		t.Fatalf("prometheus should be unhealthy: %+v", snap.Providers["prometheus"])
	}
}

func vectorJSON(ts time.Time, value float64, metric string) string {
	return `{"status":"success","data":{"resultType":"vector","result":[{` +
		`"metric":` + metric + `,` +
		`"value":[` + jsonFloat(float64(ts.Unix())) + `,"` + jsonFloat(value) + `"]}]}}`
}

func jsonFloat(v float64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
