package netboxtool

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestClient points a NetboxClient at a fake Netbox server, for tests
// that only need to assert on the request made / stub the response
// returned, not exercise real HTTP transport concerns.
func newTestClient(t *testing.T, handler http.HandlerFunc) *NetboxClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	nb, err := NewNetboxClient(ConfigNetbox{URL: srv.URL, Token: "test-token"})
	require.NoError(t, err)
	return nb
}

func TestRESTWriteLoggedAndCounted(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	})
	err := nb.restPost("/api/dcim/interfaces/", map[string]any{"name": "vlan777"}, nil)
	require.NoError(t, err)
	if nb.WriteCount() != 1 {
		t.Fatalf("WriteCount = %d, want 1", nb.WriteCount())
	}
	log := buf.String()
	if !strings.Contains(log, "netbox write") || !strings.Contains(log, "POST") || !strings.Contains(log, "vlan777") {
		t.Fatalf("debug log = %s", log)
	}

	nb2 := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	})
	if _, err := nb2.GetTenant("inventory", "1"); err != nil {
		t.Fatal(err)
	}
	if nb2.WriteCount() != 0 {
		t.Fatalf("GET WriteCount = %d, want 0", nb2.WriteCount())
	}
}

func TestGetTenant_Found(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/tenancy/tenants/", r.URL.Path)
		assert.Equal(t, "inventory:42", r.URL.Query().Get("cf_source"))
		assert.Empty(t, r.URL.Query().Get("cf_source_id"))
		assert.Equal(t, "Token test-token", r.Header.Get("Authorization"))

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"results": [
				{
					"id": 7,
					"name": "Acme",
					"slug": "acme",
					"custom_fields": {"source": "inventory:42"}
				}
			]
		}`))
	})

	tenant, err := nb.GetTenant("inventory", "42")
	require.NoError(t, err)
	require.NotNil(t, tenant)
	assert.Equal(t, uint(7), tenant.NetboxID)
	assert.Equal(t, "Acme", tenant.Name)
	assert.Equal(t, "acme", tenant.Slug)
	assert.Equal(t, "inventory", tenant.CfSource)
	assert.Equal(t, "42", tenant.CfSourceID)
}

func TestGetTenant_NotFound(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results": []}`))
	})

	tenant, err := nb.GetTenant("inventory", "999")
	require.NoError(t, err)
	assert.Nil(t, tenant)
}

func TestGetTenant_ServerError(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`boom`))
	})

	tenant, err := nb.GetTenant("inventory", "1")
	require.Error(t, err)
	assert.Nil(t, tenant)
}

func TestNetboxCustomFields_UnknownKeys(t *testing.T) {
	var cf NetboxCustomFields
	require.NoError(t, json.Unmarshal([]byte(`{
		"parents": "core1",
		"alarm_destination": "noc",
		"source_ref": 42
	}`), &cf))
	assert.Equal(t, "core1", cf.Parents)
	assert.Equal(t, "noc", cf.AlarmDestination)
	require.NotNil(t, cf.All)
	assert.Equal(t, float64(42), cf.All["source_ref"])
	assert.Equal(t, "core1", cf.All["parents"])
}

func TestCreateDevice(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/dcim/devices/", r.URL.Path)
		assert.Equal(t, "Token test-token", r.Header.Get("Authorization"))

		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "edge1", body["name"])
		assert.Equal(t, float64(1), body["site"])
		assert.Equal(t, float64(2), body["device_type"])
		cf, ok := body["custom_fields"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "inventory", cf["source"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 99, "name": "edge1"}`))
	})

	created, err := nb.CreateDevice("edge1", map[string]any{
		"site":        1,
		"device_type": 2,
		"custom_fields": map[string]any{
			"source": "inventory",
		},
	})
	require.NoError(t, err)
	require.NotNil(t, created)
	assert.Equal(t, uint(99), created.ID)
	assert.Equal(t, "edge1", created.Name)
}

func TestGetCustomField_ParsesMetadata(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/extras/custom-fields/", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"results": [{
				"id": 3,
				"name": "becs_oid",
				"type": {"value": "integer", "label": "Integer"},
				"label": "",
				"description": "identifies the element in becs",
				"required": false,
				"group_name": "sync",
				"object_types": ["dcim.device"],
				"choice_set": null,
				"default": "false"
			}]
		}`))
	})
	cf, err := nb.GetCustomField("becs_oid")
	require.NoError(t, err)
	require.NotNil(t, cf)
	assert.Equal(t, "integer", cf.Type)
	assert.Equal(t, "sync", cf.GroupName)
	assert.Equal(t, "identifies the element in becs", cf.Description)
	assert.False(t, cf.Required)
	assert.Equal(t, "false", cf.Default)
}

func TestGetCustomField_Found(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/extras/custom-fields/", r.URL.Path)
		assert.Equal(t, "source_id", r.URL.Query().Get("name"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"results": [{
				"id": 3,
				"name": "source_id",
				"type": {"value": "integer", "label": "Integer"},
				"object_types": ["dcim.device", "dcim.interface"]
			}]
		}`))
	})

	cf, err := nb.GetCustomField("source_id")
	require.NoError(t, err)
	require.NotNil(t, cf)
	assert.Equal(t, uint(3), cf.NetboxID)
	assert.Equal(t, "source_id", cf.Name)
	assert.Equal(t, "integer", cf.Type)
	assert.True(t, cf.AssignedTo("dcim.device"))
	assert.False(t, cf.AssignedTo("ipam.ipaddress"))
}

func TestGetCustomField_NotFound(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	})

	cf, err := nb.GetCustomField("missing")
	require.NoError(t, err)
	assert.Nil(t, cf)
}

func TestRequireCustomField(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"results": [{
				"id": 1,
				"name": "source_id",
				"type": "integer",
				"object_types": ["dcim.device"]
			}]
		}`))
	})

	require.NoError(t, nb.RequireCustomField("source_id", "dcim.device"))
	err := nb.RequireCustomField("source_id", "dcim.device", "dcim.interface")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dcim.interface")
}

func TestGetSiteByName_Found(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/dcim/sites/", r.URL.Path)
		assert.Equal(t, "Default", r.URL.Query().Get("name"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"id":1,"name":"Default","slug":"default"}]}`))
	})

	site, err := nb.GetSiteByName("Default")
	require.NoError(t, err)
	require.NotNil(t, site)
	assert.Equal(t, uint(1), site.ID)
	assert.Equal(t, "Default", site.Name)
	assert.Equal(t, "default", site.Slug)
}

func TestGetSite_Found(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/dcim/sites/4/", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":4,"name":"STO","latitude":59.3,"longitude":18.0}`))
	})
	site, err := nb.GetSite(4)
	require.NoError(t, err)
	require.NotNil(t, site)
	assert.Equal(t, uint(4), site.ID)
	assert.Equal(t, "STO", site.Name)
	require.NotNil(t, site.Latitude)
	assert.InDelta(t, 59.3, float64(*site.Latitude), 0.001)
}

func TestGetSite_NoCoordinates(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":4,"name":"STO","latitude":null,"longitude":null}`))
	})
	site, err := nb.GetSite(4)
	require.NoError(t, err)
	assert.Nil(t, site)
}

func TestGetSiteBySlug_Found(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/dcim/sites/", r.URL.Path)
		assert.Equal(t, "sto", r.URL.Query().Get("slug"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"id":4,"name":"STO","slug":"sto"}]}`))
	})
	site, err := nb.GetSiteBySlug("sto")
	require.NoError(t, err)
	require.NotNil(t, site)
	assert.Equal(t, uint(4), site.ID)
	assert.Equal(t, "sto", site.Slug)
}

func TestCreateSite(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/dcim/sites/", r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "Stockholm", body["name"])
		assert.Equal(t, "stockholm", body["slug"])
		assert.Equal(t, "active", body["status"])
		assert.Equal(t, 59.3, body["latitude"])
		assert.Equal(t, 18.0, body["longitude"])
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":9,"name":"Stockholm","slug":"stockholm","latitude":59.3,"longitude":18.0}`))
	})
	site, err := nb.CreateSite("Stockholm", "stockholm", map[string]any{
		"latitude":  59.3,
		"longitude": 18.0,
	})
	require.NoError(t, err)
	require.NotNil(t, site)
	assert.Equal(t, uint(9), site.ID)
	assert.Equal(t, "Stockholm", site.Name)
	require.NotNil(t, site.Latitude)
	assert.InDelta(t, 59.3, *site.Latitude, 0.001)
}

func TestUpdateSite(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/api/dcim/sites/4/", r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, 59.4, body["latitude"])
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":4}`))
	})
	require.NoError(t, nb.UpdateSite(4, map[string]any{"latitude": 59.4, "longitude": 18.1}))
}

func TestGetSite_NotFound(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"Not found."}`))
	})
	site, err := nb.GetSite(99)
	require.NoError(t, err)
	assert.Nil(t, site)
}

func TestGetInterfaceCable_InterfaceToInterface(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/dcim/cables/9/", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": 9,
			"label": "uplink",
			"a_terminations": [{"object_type":"dcim.interface","object_id":11}],
			"b_terminations": [{"object_type":"dcim.interface","object_id":22}]
		}`))
	})
	cable, err := nb.GetInterfaceCable(9)
	require.NoError(t, err)
	require.NotNil(t, cable)
	assert.Equal(t, uint(9), cable.NetboxID)
	assert.Equal(t, uint(11), cable.AInterface)
	assert.Equal(t, uint(22), cable.BInterface)
}

func TestGetInterfaceCable_NotInterface(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": 9,
			"a_terminations": [{"object_type":"dcim.consoleport","object_id":11}],
			"b_terminations": [{"object_type":"dcim.interface","object_id":22}]
		}`))
	})
	cable, err := nb.GetInterfaceCable(9)
	require.NoError(t, err)
	assert.Nil(t, cable)
}

func TestGetInterfaceCable_NotFound(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	cable, err := nb.GetInterfaceCable(9)
	require.NoError(t, err)
	assert.Nil(t, cable)
}

func TestGetSiteByName_NotFound(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	})

	site, err := nb.GetSiteByName("missing")
	require.NoError(t, err)
	assert.Nil(t, site)
}

func TestEnsureTag_Existing(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/api/extras/tags/", r.URL.Path)
		assert.Equal(t, "sync-source", r.URL.Query().Get("slug"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"id":5,"name":"Sync source","slug":"sync-source"}]}`))
	})

	tag, err := nb.EnsureTag("Sync source", "sync-source")
	require.NoError(t, err)
	require.NotNil(t, tag)
	assert.Equal(t, uint(5), tag.ID)
	assert.Equal(t, "sync-source", tag.Slug)
}

func TestEnsureTag_Creates(t *testing.T) {
	var sawPost bool
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"results":[]}`))
		case http.MethodPost:
			sawPost = true
			assert.Equal(t, "/api/extras/tags/", r.URL.Path)
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "Sync source", body["name"])
			assert.Equal(t, "sync-source", body["slug"])
			_, _ = w.Write([]byte(`{"id":8,"name":"Sync source","slug":"sync-source"}`))
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})

	tag, err := nb.EnsureTag("Sync source", "sync-source")
	require.NoError(t, err)
	require.NotNil(t, tag)
	assert.True(t, sawPost)
	assert.Equal(t, uint(8), tag.ID)
	assert.Equal(t, "Sync source", tag.Name)
}

func TestCreateCable_NoDefaultLabel(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/dcim/cables/", r.URL.Path)

		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		_, hasLabel := body["label"]
		assert.False(t, hasLabel, "CreateCable must not set a label")
		assert.Contains(t, body, "a_terminations")
		assert.Contains(t, body, "b_terminations")

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": 11,
			"label": "",
			"a_terminations": [{"object_type": "dcim.interface", "object_id": 100}],
			"b_terminations": [{"object_type": "dcim.interface", "object_id": 200}]
		}`))
	})

	cable, err := nb.CreateCable(100, 200)
	require.NoError(t, err)
	require.NotNil(t, cable)
	assert.Equal(t, uint(11), cable.NetboxID)
	assert.Equal(t, uint(100), cable.AInterface)
	assert.Equal(t, uint(200), cable.BInterface)
	assert.Equal(t, "", cable.Label)
}

func TestCreateCableWithOptions_SendsLabel(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/dcim/cables/", r.URL.Path)

		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "lldp", body["label"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": 12,
			"label": "lldp",
			"a_terminations": [{"object_type": "dcim.interface", "object_id": 100}],
			"b_terminations": [{"object_type": "dcim.interface", "object_id": 200}]
		}`))
	})

	cable, err := nb.CreateCableWithOptions(100, 200, map[string]any{"label": "lldp"})
	require.NoError(t, err)
	require.NotNil(t, cable)
	assert.Equal(t, "lldp", cable.Label)
}

func TestUpdateCable_PatchesTerminationsAndLabel(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/api/dcim/cables/11/", r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "uplink", body["label"])
		assert.Contains(t, body, "a_terminations")
		assert.Contains(t, body, "b_terminations")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	})
	require.NoError(t, nb.UpdateCable(11, 100, 200, map[string]any{"label": "uplink"}))
}

func TestSNMPCommunityFromContext(t *testing.T) {
	assert.Equal(t, "", SNMPCommunityFromContext(nil))
	assert.Equal(t, "", SNMPCommunityFromContext([]byte("null")))
	assert.Equal(t, "secret", SNMPCommunityFromContext([]byte(`{"snmp":{"community_ro":["","secret","other"]}}`)))
	assert.Equal(t, "only", SNMPCommunityFromContext([]byte(`{"snmp":{"community_ro":"only"}}`)))
	assert.Equal(t, "", SNMPCommunityFromContext([]byte(`{"dns":{"servers":["1.1.1.1"]}}`)))
}

func TestNetconfPortFromContext(t *testing.T) {
	assert.Equal(t, 0, NetconfPortFromContext(nil))
	assert.Equal(t, 0, NetconfPortFromContext([]byte("null")))
	assert.Equal(t, 2022, NetconfPortFromContext([]byte(`{"netconf":{"port":2022}}`)))
	assert.Equal(t, 2022, NetconfPortFromContext([]byte(`{"netconf":{"port":"2022"}}`)))
	assert.Equal(t, 0, NetconfPortFromContext([]byte(`{"netconf":{"port":0}}`)))
	assert.Equal(t, 0, NetconfPortFromContext([]byte(`{"netconf":{"port":"shelf"}}`)))
	assert.Equal(t, 0, NetconfPortFromContext([]byte(`{"snmp":{"community_ro":"only"}}`)))
}

func TestParseDevices_SNMPCommunity(t *testing.T) {
	nb := &NetboxClient{}
	devices, err := nb.parseDevices([]JSONDevice{{
		ID:            4,
		Name:          "sw1",
		ConfigContext: []byte(`{"snmp":{"community_ro":["lab-ro"]}}`),
	}}, false)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	assert.Equal(t, "lab-ro", devices[0].SNMPCommunity)
}

func TestParseDevices_VirtualChassis(t *testing.T) {
	nb := &NetboxClient{}
	pos, pri := 2, 10
	devices, err := nb.parseDevices([]JSONDevice{{
		ID:   11,
		Name: "roadm-a-deg1",
		VirtualChassis: &JSONVirtualChassis{
			ID:     7,
			Name:   "roadm-a",
			Domain: "wdm",
			Master: &struct {
				ID uint `json:"id,string"`
			}{ID: 10},
		},
		VCPosition: &pos,
		VCPriority: &pri,
	}}, false)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	got := devices[0]
	assert.Equal(t, uint(7), got.VirtualChassisID)
	assert.Equal(t, "roadm-a", got.VirtualChassisName)
	assert.Equal(t, "wdm", got.VirtualChassisDomain)
	assert.Equal(t, uint(10), got.VirtualChassisMasterID)
	assert.Equal(t, 2, got.VCPosition)
	assert.Equal(t, 10, got.VCPriority)

	vms, err := nb.parseDevices([]JSONDevice{{
		ID:   3,
		Name: "vm1",
		VirtualChassis: &JSONVirtualChassis{
			ID:   7,
			Name: "roadm-a",
		},
	}}, true)
	require.NoError(t, err)
	assert.Equal(t, uint(0), vms[0].VirtualChassisID)
}

func TestParseDevices_VLANNames(t *testing.T) {
	nb := &NetboxClient{}
	devices, err := nb.parseDevices([]JSONDevice{{
		ID:   1,
		Name: "sw1",
		Interfaces: []JSONInterface{{
			ID:           10,
			Name:         "Ethernet1",
			UntaggedVLAN: &NetboxVlanRef{ID: 1, VID: 100, Name: "MGMT"},
			TaggedVLANs: []NetboxVlanRef{
				{ID: 2, VID: 200, Name: "servers"},
				{ID: 3, VID: 300, Name: ""},
			},
		}},
	}}, false)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Len(t, devices[0].Interfaces, 1)
	iface := devices[0].Interfaces[0]
	assert.Equal(t, 100, iface.UntaggedVLAN)
	assert.Equal(t, []int{200, 300}, iface.TaggedVLANs)
	assert.Equal(t, map[int]string{100: "MGMT", 200: "servers"}, iface.VLANNames)
}

func TestVlanNamesFromRefs_Empty(t *testing.T) {
	assert.Nil(t, vlanNamesFromRefs(nil, nil, nil))
	assert.Nil(t, vlanNamesFromRefs(&NetboxVlanRef{VID: 10}, nil, nil))
}
