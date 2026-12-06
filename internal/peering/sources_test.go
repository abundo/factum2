package peering

import (
	"strings"
	"testing"
)

func TestUpdateFetchSources(t *testing.T) {
	db := newTestDB(t)
	rows, err := ListFetchSources(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 {
		t.Fatalf("sources = %d", len(rows))
	}
	enabled := map[string]bool{}
	for _, row := range rows {
		enabled[row.Kind] = row.Enabled
	}
	if !enabled["ripe"] || !enabled["radb"] || enabled["arin"] || enabled["apnic"] {
		t.Fatalf("seed enabled = %#v", enabled)
	}

	on := true
	off := false
	if err := UpdateFetchSources(db, []FetchSourceInput{{Kind: "ARIN", Enabled: &on}}); err != nil {
		t.Fatal(err)
	}
	rows, err = ListFetchSources(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Kind == "arin" && !row.Enabled {
			t.Fatal("arin stayed disabled")
		}
		if row.Kind == "ripe" && !row.Enabled {
			t.Fatal("ripe was cleared")
		}
	}

	if err := UpdateFetchSources(db, []FetchSourceInput{{Kind: "arin", Enabled: &off}}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateFetchSources(db, nil); err == nil || !strings.Contains(err.Error(), "no irr source") {
		t.Fatalf("empty = %v", err)
	}
	if err := UpdateFetchSources(db, []FetchSourceInput{{Kind: "evil.example", Enabled: &on}}); err == nil || !strings.Contains(err.Error(), "unknown irr source") {
		t.Fatalf("unknown = %v", err)
	}
	if err := UpdateFetchSources(db, []FetchSourceInput{{Kind: "arin"}}); err == nil || !strings.Contains(err.Error(), "enabled is required") {
		t.Fatalf("missing enabled = %v", err)
	}
	if err := UpdateFetchSources(db, []FetchSourceInput{{Kind: "arin", Enabled: &on}, {Kind: "arin", Enabled: &off}}); err == nil || !strings.Contains(err.Error(), "duplicate irr source") {
		t.Fatalf("duplicate = %v", err)
	}
	rows, err = ListFetchSources(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Kind == "arin" && row.Enabled {
			t.Fatal("failed update enabled arin")
		}
	}
}
