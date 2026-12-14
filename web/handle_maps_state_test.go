package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/abundo/factum2/internal/maps"
	"github.com/abundo/factum2/internal/providers/promql"
	"github.com/abundo/factum2/models"
)

func TestApiMapsStatePoll(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	user := models.User{Username: "viewer", Name: "Viewer", PasswordHash: "x"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	dev := models.Device{Name: "r1", PrimaryIPv4: "10.1.1.1/32"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: dev.ID, Name: "eth0"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}

	c, rec := jsonRequest(t, http.MethodPost, "/api/maps", maps.CreateInput{Name: "Live"}, nil, nil)
	c.Set("user", user)
	if err := ctrl.ApiMapsCreate(c); err != nil {
		t.Fatal(err)
	}
	var created maps.MapDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	doc := maps.EmptyDocument("Live")
	doc.Nodes = []maps.Node{
		{ID: "n1", Kind: "device", Resource: &maps.Resource{Kind: "device", ID: dev.ID}, Position: maps.Position{}, Data: maps.NodeData{DeviceID: dev.ID}},
		{ID: "n2", Kind: "device", Resource: &maps.Resource{Kind: "device", ID: dev.ID}, Position: maps.Position{X: 10}, Data: maps.NodeData{DeviceID: dev.ID}},
	}
	doc.Edges = []maps.Edge{{
		ID: "e1", Source: "n1", Target: "n2", Kind: "bidirectional-link",
		Bindings: &maps.EdgeBindSet{
			SourceToTarget: &maps.MetricBinding{ResourceID: iface.ID, Metric: "interface_tx_bps"},
		},
	}}
	id := strconv.FormatUint(uint64(created.ID), 10)
	c, rec = jsonRequest(t, http.MethodPut, "/api/maps/"+id, maps.SaveInput{
		Revision: 1, Document: doc,
	}, []string{"id"}, []string{id})
	c.Set("user", user)
	if err := ctrl.ApiMapsPut(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}

	now := time.Unix(1_700_000_000, 0).UTC()
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{
			"metric":{"instance":"10.1.1.1","ifName":"eth0"},
			"value":[1700000000,"42"]
		}]}}`))
	}))
	defer prom.Close()

	ctrl.mapLiveDepsFn = func() (maps.LiveDeps, error) {
		return maps.LiveDeps{
			PromQL: promql.New(prom.URL),
			Now:    func() time.Time { return now },
		}, nil
	}

	c, rec = jsonRequest(t, http.MethodGet, "/api/maps/"+id+"/state", nil, []string{"id"}, []string{id})
	if err := ctrl.ApiMapsState(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("state %d %s", rec.Code, rec.Body.String())
	}
	var snap maps.StateSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Revision != 2 {
		t.Fatalf("revision %d", snap.Revision)
	}
	m := snap.Edges["e1"].SourceToTarget
	if m == nil || m.Quality != maps.QualityFresh || m.Value == nil || *m.Value != 42 {
		t.Fatalf("metric %+v", m)
	}
	if snap.Providers["prometheus"].OK != true {
		t.Fatalf("providers %+v", snap.Providers)
	}
}
