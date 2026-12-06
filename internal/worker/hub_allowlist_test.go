package worker

import (
	"net/http"
	"testing"
)

func TestAllowHubAPI(t *testing.T) {
	t.Parallel()
	cases := []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/api/common-config", true},
		{http.MethodGet, "/api/librenms-config", true},
		{http.MethodGet, "/api/icinga-config", true},
		{http.MethodGet, "/api/icinga/elines", true},
		{http.MethodGet, "/api/dns-config", true},
		{http.MethodGet, "/api/certs-config", true},
		{http.MethodGet, "/api/oxidized-config", true},
		{http.MethodGet, "/api/prometheus-config", true},
		{http.MethodGet, "/api/netbox-config", true},
		{http.MethodGet, "/api/device-sync-config", true},
		{http.MethodGet, "/api/storage-config", true},
		{http.MethodPost, "/api/storage-config", false},
		{http.MethodGet, "/api/device", true},
		{http.MethodGet, "/api/device/name/core-sw1", true},
		{http.MethodGet, "/api/device/name/core-sw1.example.com/impact", true},
		{http.MethodGet, "/api/device/name/core-sw1/impact", true},
		{http.MethodGet, "/api/librenms/pending-deletes", true},
		{http.MethodPut, "/api/librenms/pending-deletes/7", true},
		{http.MethodDelete, "/api/librenms/pending-deletes/7", true},
		{http.MethodGet, "/api/sites", true},
		{http.MethodGet, "/api/sites/tree", false},
		{http.MethodGet, "/api/sites/1", false},
		{http.MethodPost, "/api/sites", false},
		{http.MethodGet, "/api/sync/targets", true},
		{http.MethodPost, "/api/sync/all", true},
		{http.MethodPost, "/api/sync/dns", true},
		{http.MethodGet, "/api/jobs", true},
		{http.MethodPost, "/api/librenms-config", false},
		{http.MethodGet, "/api/librenms-config/extra", false},
		{http.MethodGet, "/api/dns-config/extra", false},
		{http.MethodGet, "/api/certs-config/extra", false},
		{http.MethodGet, "/api/admin/settings", false},
		{http.MethodPost, "/api/worker/run", false},
		{http.MethodGet, "/api/device/1", false},
		{http.MethodGet, "/api/device/1/impact", false},
		{http.MethodGet, "/api/jobs/1", false},
		{http.MethodGet, "/api/jobs/1/tasks/2/events", false},
		{http.MethodPost, "/api/device/1/interfaces/refresh", false},
		{http.MethodPost, "/api/librenms/pending-deletes/7/delete-next-sync", false},
		{http.MethodPost, "/api/netbox-webhook", false},
		{http.MethodGet, "/api/device/name/core-sw1/extra", false},
	}
	for _, tc := range cases {
		got := AllowHubAPI(tc.method, tc.path)
		if got != tc.want {
			t.Errorf("AllowHubAPI(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestNormalizeHubPath(t *testing.T) {
	t.Parallel()
	ok := []struct {
		raw, cleaned, withQuery string
	}{
		{"/api/librenms-config", "/api/librenms-config", "/api/librenms-config"},
		{"/api/librenms-config?x=1", "/api/librenms-config", "/api/librenms-config?x=1"},
		{"/api/device?include=interfaces", "/api/device", "/api/device?include=interfaces"},
	}
	for _, tc := range ok {
		cleaned, withQuery, err := normalizeHubPath(tc.raw)
		if err != nil {
			t.Errorf("normalizeHubPath(%q) unexpected err %v", tc.raw, err)
			continue
		}
		if cleaned != tc.cleaned || withQuery != tc.withQuery {
			t.Errorf("normalizeHubPath(%q) = %q, %q; want %q, %q", tc.raw, cleaned, withQuery, tc.cleaned, tc.withQuery)
		}
	}

	bad := []string{
		"",
		"api/librenms-config",
		"/api/librenms-config#frag",
		"http://evil/api/librenms-config",
		"https://evil/api/librenms-config",
		"//evil/api/librenms-config",
		"/api/foo/../librenms-config",
		"/api//librenms-config",
		"/api/./librenms-config",
		"/api/librenms-config/%2e%2e/admin/settings",
		"/notapi/librenms-config",
		"/api",
	}
	for _, raw := range bad {
		if _, _, err := normalizeHubPath(raw); err == nil {
			t.Errorf("normalizeHubPath(%q) = nil, want error", raw)
		}
	}
}

func TestAllowHubAPIForRoles(t *testing.T) {
	t.Parallel()
	if !AllowHubAPIForRoles(http.MethodGet, "/api/dns-config", []string{"dns"}) {
		t.Fatal("dns role should read dns-config")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/device-sync-config", []string{"dns", "icinga"}) {
		t.Fatal("dns/icinga must not read device-sync credentials")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/device-sync-config", []string{"storage"}) {
		t.Fatal("storage copy needs device-sync credentials")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/netbox-config", []string{"librenms"}) {
		t.Fatal("librenms sync reads the netbox token")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/sites", []string{"librenms"}) {
		t.Fatal("librenms sync reads sites to shorten location codes")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/sites", []string{"dns"}) {
		t.Fatal("dns must not read the site list")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/icinga-config", nil) {
		t.Fatal("icinga-config requires the icinga role")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/icinga/elines", []string{"icinga"}) {
		t.Fatal("icinga poll needs the eline inventory")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/icinga/elines", []string{"dns"}) {
		t.Fatal("dns must not read the eline inventory")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/common-config", []string{"dns"}) {
		t.Fatal("common-config stays available to every worker")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/device/name/r1/impact", []string{"icinga"}) {
		t.Fatal("icinga notifications need name impact")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/device/name/r1/impact", []string{"dns"}) {
		t.Fatal("dns must not read device impact")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/radius-config", []string{"radius"}) {
		t.Fatal("radius workers fetch radius-config")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/radius-config", []string{"dns"}) {
		t.Fatal("dns must not read radius secrets")
	}
	if !AllowHubAPIForRoles(http.MethodPost, "/api/radius-events", []string{"radius"}) {
		t.Fatal("radius workers ship the login log")
	}
	if !AllowHubAPIForRoles(http.MethodGet, "/api/ldap-config", []string{"ldap"}) {
		t.Fatal("ldap workers fetch ldap-config")
	}
	if AllowHubAPIForRoles(http.MethodGet, "/api/ldap-config", []string{"radius"}) {
		t.Fatal("radius must not read directory password hashes")
	}
}

func TestHubAPISyncAllRegisteredBeforeTarget(t *testing.T) {
	t.Parallel()
	allIdx, targetIdx := -1, -1
	for i, p := range hubAPIPatterns {
		if p.method == http.MethodPost && p.pattern == `/api/sync/all` {
			allIdx = i
		}
		if p.method == http.MethodPost && p.pattern == `/api/sync/[^/]+` {
			targetIdx = i
		}
	}
	if allIdx < 0 || targetIdx < 0 {
		t.Fatalf("missing sync rows: all=%d target=%d", allIdx, targetIdx)
	}
	if allIdx >= targetIdx {
		t.Fatalf("/api/sync/all at %d must be registered before /api/sync/[^/]+ at %d", allIdx, targetIdx)
	}
}
