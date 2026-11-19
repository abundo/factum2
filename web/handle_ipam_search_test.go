package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/abundo/factum2/internal/ipam"
)

func TestForestSearchMatchesPrefixAndDescription(t *testing.T) {
	ctrl := setupIPAM(t)
	ns, err := ipam.CreateNamespace(ctrl.DB, "lab", "lab space")
	if err != nil {
		t.Fatal(err)
	}
	def := ns.VRFs[0].ID
	if _, err := ipam.Allocate(ctrl.DB, ns.ID, def, "172.25.0.0/16", "aggregate", ipam.PrefixDHCP{}); err != nil {
		t.Fatal(err)
	}
	if _, err := ipam.Allocate(ctrl.DB, ns.ID, def, "172.25.250.0/24", "loopback range", ipam.PrefixDHCP{}); err != nil {
		t.Fatal(err)
	}
	if _, err := ipam.Allocate(ctrl.DB, ns.ID, def, "10.0.0.0/8", "other", ipam.PrefixDHCP{}); err != nil {
		t.Fatal(err)
	}
	loop, err := ipam.CreateVRF(ctrl.DB, ns.ID, ipam.VRFWrite{Name: "loopbacks", Description: "device loopbacks"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ipam.Allocate(ctrl.DB, ns.ID, loop.ID, "192.168.5.0/24", "links", ipam.PrefixDHCP{}); err != nil {
		t.Fatal(err)
	}

	byPrefix := forestSearchTitles(t, ctrl, "172.25.250", nil)
	if !byPrefix["172.25.250.0/24"] || !byPrefix["172.25.0.0/16"] {
		t.Fatalf("prefix search = %v", byPrefix)
	}
	if byPrefix["10.0.0.0/8"] || byPrefix["192.168.5.0/24"] {
		t.Fatalf("prefix search included unrelated rows: %v", byPrefix)
	}

	byText := forestSearchTitles(t, ctrl, "loopback", nil)
	if !byText["172.25.250.0/24"] || !byText["loopbacks"] {
		t.Fatalf("text search = %v", byText)
	}
	if byText["10.0.0.0/8"] {
		t.Fatalf("text search included 10.0.0.0/8: %v", byText)
	}

	vrf := "loopbacks"
	only := forestSearchTitles(t, ctrl, "192.168", &vrf)
	if !only["192.168.5.0/24"] || only["172.25.250.0/24"] {
		t.Fatalf("vrf search = %v", only)
	}

	c, rec := jsonRequest(t, http.MethodGet, "/api/ipam/tree/search?q=loopback", nil, nil, nil)
	if err := ctrl.ApiIpamForestSearch(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	c, rec = jsonRequest(t, http.MethodGet, "/api/ipam/tree/search", nil, nil, nil)
	if err := ctrl.ApiIpamForestSearch(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty q status = %d", rec.Code)
	}
}

func forestSearchTitles(t *testing.T, ctrl *Controller, q string, vrf *string) map[string]bool {
	t.Helper()
	nodes, err := ipam.ForestSearch(ctrl.DB, q, vrf)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	var walk func([]ipam.TreeNode)
	walk = func(rows []ipam.TreeNode) {
		for _, n := range rows {
			out[n.Title] = true
			walk(n.Children)
		}
	}
	walk(nodes)
	return out
}

func TestApiIpamForestSearchDecodes(t *testing.T) {
	ctrl := setupIPAM(t)
	ns, err := ipam.CreateNamespace(ctrl.DB, "lab", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ipam.Allocate(ctrl.DB, ns.ID, ns.VRFs[0].ID, "172.25.250.0/24", "loopback", ipam.PrefixDHCP{}); err != nil {
		t.Fatal(err)
	}
	c, rec := jsonRequest(t, http.MethodGet, "/api/ipam/tree/search?q=172.25.250", nil, nil, nil)
	if err := ctrl.ApiIpamForestSearch(c); err != nil {
		t.Fatal(err)
	}
	var nodes []ipam.TreeNode
	if err := json.Unmarshal(rec.Body.Bytes(), &nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes) == 0 {
		t.Fatal("empty search result")
	}
}
