package dbmigrate

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/peering"
)

func TestMigrationsIncludeDNSZoneEditor(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var found string
	for _, e := range entries {
		names = append(names, e.Name())
		if strings.HasPrefix(e.Name(), "00002_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatalf("missing 00002_*.sql (adopted AutoMigrate DBs are stamped at version 1; dns_zones_enabled must not live only in 00001), have %v", names)
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"dns_zones_enabled",
		"dhcp_enabled",
		"dns_db_file",
		"dns_zones",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeDnsDbFile(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var found string
	for _, e := range entries {
		names = append(names, e.Name())
		if strings.HasPrefix(e.Name(), "00003_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatalf("missing 00003_*.sql (v1.0.8 applied 00002 without dns_db_file; adopted DBs stay broken without a later file), have %v", names)
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"dns_db_file",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeCerts(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "00010_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatal("missing 00010_*.sql for certificate tables")
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"certs_enabled",
		"cert_accounts",
		"cert_challenges",
		"certificates",
		"certificate_domains",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludePeering(t *testing.T) {
	body, err := fs.ReadFile(migrationFS, "sql/00058_peering.sql")
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"-- +goose Up",
		"-- +goose Down",
		"IF NOT EXISTS",
		"peeringdb_api_key",
		"peering_notify_to",
		"idx_peering_prefix_entry_canon",
		"idx_peering_device_push_canon",
		"COALESCE(ge, -1)",
		"COALESCE(change_id, 0)",
		"('ripe', true, 1)",
		"('radb', true, 2)",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("00058_peering.sql: missing %q", want)
		}
	}
}

func TestMigrationsIncludePeeringBogons(t *testing.T) {
	body, err := fs.ReadFile(migrationFS, "sql/00059_peering_bogons.sql")
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"-- +goose Up",
		"-- +goose Down",
		"bogon-v4",
		"bogon-v6",
		"DELETE FROM public.peering_prefix_list WHERE name IN ('bogon-v4', 'bogon-v6')",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("00059_peering_bogons.sql: missing %q", want)
		}
	}
	hashFix, err := fs.ReadFile(migrationFS, "sql/00060_peering_hash_varchar.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hashFix), "character varying(64)") {
		t.Fatal("00060 must store accepted_hash as varchar")
	}
	for _, prefix := range peering.BogonPrefixes() {
		if !strings.Contains(s, "'"+prefix+"'") {
			t.Errorf("00059_peering_bogons.sql: missing prefix %s", prefix)
		}
	}
}

func TestMigrationsIncludeServiceDefinitions(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var found string
	for _, e := range entries {
		names = append(names, e.Name())
		if strings.HasPrefix(e.Name(), "00004_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatalf("missing 00004_*.sql, have %v", names)
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"interfaces",
		"DROP COLUMN IF EXISTS endpoint_roles",
		"service_connection_types",
		"idx_svc_ct_type_name",
		"DEFERRABLE",
		"applied_device_id",
		"connection_type_id",
		"DELETE FROM public.services",
		"maintenance_notifications",
		"cli_tree",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeBranding(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "00021_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatal("missing 00021_*.sql for settings.brand_logo / brand_text")
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"brand_logo",
		"brand_text",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeIcingaCertChecks(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "00020_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatal("missing 00020_*.sql for icinga cert checks")
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"icinga_certs_file",
		"icinga_cert_template",
		"certificates",
		"host",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeIcingaInterfaces(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "00035_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatal("missing 00035_*.sql for icinga interface monitoring")
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"icinga_monitor_interfaces",
		"icinga_interfaces_file",
		"icinga_snmp_communities",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeDhcpPrefixesFile(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "00019_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatal("missing 00019_*.sql for settings.dhcp_prefixes_file")
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"dhcp_prefixes_file",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}

func TestMigrationsIncludeDnsZonesFile(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "00018_") {
			found = e.Name()
		}
	}
	if found == "" {
		t.Fatal("missing 00018_*.sql for settings.dns_zones_file")
	}
	body, err := fs.ReadFile(migrationFS, "sql/"+found)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"dns_zones_file",
		"IF NOT EXISTS",
		"-- +goose Up",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%s: missing %q", found, want)
		}
	}
}
