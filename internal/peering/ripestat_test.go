package peering

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestDriftPrefixListCompare(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{
		Name: "DRIFT", Family: "ipv4", Origin: "manual", ASSet: "AS65001", MaxLen: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	le := 32
	if err := ReplaceEntries(db, list.ID, []EntryInput{
		{Prefix: "192.0.2.0/24", LE: &le, Seq: 10},
		{Prefix: "203.0.113.0/24", Seq: 20},
	}); err != nil {
		t.Fatal(err)
	}
	var gotPath string
	SetRIPEStatFetch(func(_ context.Context, path string) ([]byte, error) {
		gotPath = path
		return []byte(`{
			"data": {"prefixes": [
				{"prefix": "192.0.2.0/24", "timelines": []},
				{"prefix": "192.0.2.128/25"},
				{"prefix": "198.51.100.0/24"},
				{"prefix": "2001:db8::/32"},
				{"prefix": "not-a-prefix"}
			], "resource": "65001"},
			"status": "ok",
			"prefix": "1.2.3.0/24"
		}`), nil
	})
	t.Cleanup(func() { SetRIPEStatFetch(nil) })

	report, err := DriftPrefixList(context.Background(), db, list.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/data/announced-prefixes/data.json?resource=AS65001" {
		t.Fatalf("path = %s", gotPath)
	}
	if report.ASN != 65001 {
		t.Fatalf("asn = %d", report.ASN)
	}
	if strings.Join(report.AnnouncedNotInIRR, ",") != "192.0.2.128/25,198.51.100.0/24" {
		t.Fatalf("announced = %v", report.AnnouncedNotInIRR)
	}
	if strings.Join(report.IRRNotAnnounced, ",") != "203.0.113.0/24" {
		t.Fatalf("stored = %v", report.IRRNotAnnounced)
	}
	var n int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ?", list.ID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("entries = %d", n)
	}
	var noise int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("prefix = ?", "1.2.3.0/24").Count(&noise).Error; err != nil {
		t.Fatal(err)
	}
	if noise != 0 {
		t.Fatal("top-level prefix was stored")
	}
	var changes int64
	if err := db.Model(&models.PeeringListChange{}).Where("list_id = ?", list.ID).Count(&changes).Error; err != nil {
		t.Fatal(err)
	}
	if changes != 0 {
		t.Fatalf("changes = %d", changes)
	}
}

func TestDriftNeedsASN(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{
		Name: "DRIFTSET", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE",
	})
	if err != nil {
		t.Fatal(err)
	}
	SetRIPEStatFetch(func(context.Context, string) ([]byte, error) {
		t.Fatal("fetch called")
		return nil, nil
	})
	t.Cleanup(func() { SetRIPEStatFetch(nil) })
	_, err = DriftPrefixList(context.Background(), db, list.ID, nil)
	if err == nil || err.Error() != "drift needs an asn" {
		t.Fatalf("err = %v", err)
	}
	zero := uint64(0)
	_, err = DriftPrefixList(context.Background(), db, list.ID, &zero)
	if err == nil || err.Error() != "drift needs an asn" {
		t.Fatalf("zero err = %v", err)
	}
}

func TestDriftASNOverride(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{
		Name: "DRIFTOVR", Family: "ipv4", Origin: "manual", ASSet: "AS-EXAMPLE",
	})
	if err != nil {
		t.Fatal(err)
	}
	var gotPath string
	SetRIPEStatFetch(func(_ context.Context, path string) ([]byte, error) {
		gotPath = path
		return []byte(`{"data":{"prefixes":[{"prefix":"198.51.100.0/24"}]}}`), nil
	})
	t.Cleanup(func() { SetRIPEStatFetch(nil) })
	asn := uint64(65001)
	report, err := DriftPrefixList(context.Background(), db, list.ID, &asn)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/data/announced-prefixes/data.json?resource=AS65001" || report.ASN != 65001 {
		t.Fatalf("path %s asn %d", gotPath, report.ASN)
	}
	if strings.Join(report.AnnouncedNotInIRR, ",") != "198.51.100.0/24" || len(report.IRRNotAnnounced) != 0 {
		t.Fatalf("report = %+v", report)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Fatalf("null slice: %s", raw)
	}
}

func TestDriftIPv6IgnoresV4(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{
		Name: "DRIFT6", Family: "ipv6", Origin: "manual", ASSet: "AS65002",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceEntries(db, list.ID, []EntryInput{{Prefix: "2001:db8::/32", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	SetRIPEStatFetch(func(context.Context, string) ([]byte, error) {
		return []byte(`{"data":{"prefixes":[{"prefix":"192.0.2.0/24"},{"prefix":"2001:0db8::/32"}]}}`), nil
	})
	t.Cleanup(func() { SetRIPEStatFetch(nil) })
	report, err := DriftPrefixList(context.Background(), db, list.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.AnnouncedNotInIRR) != 0 || len(report.IRRNotAnnounced) != 0 {
		t.Fatalf("report = %+v", report)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Fatalf("null slice: %s", raw)
	}
}

func TestDriftFetchErrors(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{
		Name: "DRIFTERR", Family: "ipv4", Origin: "manual", ASSet: "AS65001",
	})
	if err != nil {
		t.Fatal(err)
	}
	SetRIPEStatFetch(func(context.Context, string) ([]byte, error) {
		return nil, errors.New("dial https://10.1.1.1/secret")
	})
	t.Cleanup(func() { SetRIPEStatFetch(nil) })
	_, err = DriftPrefixList(context.Background(), db, list.ID, nil)
	if err == nil || err.Error() != "ripestat fetch failed" || strings.Contains(err.Error(), "10.1.1.1") {
		t.Fatalf("dial err = %v", err)
	}
	SetRIPEStatFetch(func(context.Context, string) ([]byte, error) {
		return nil, statusErr(502, "ripestat status 503")
	})
	_, err = DriftPrefixList(context.Background(), db, list.ID, nil)
	if err == nil || err.Error() != "ripestat status 503" {
		t.Fatalf("status err = %v", err)
	}
	SetRIPEStatFetch(func(context.Context, string) ([]byte, error) {
		return []byte(`{`), nil
	})
	_, err = DriftPrefixList(context.Background(), db, list.ID, nil)
	if err == nil || err.Error() != "ripestat payload is invalid" {
		t.Fatalf("json err = %v", err)
	}
	tooBig := uint64(mathMaxUint32) + 1
	_, err = DriftPrefixList(context.Background(), db, list.ID, &tooBig)
	if err == nil || err.Error() != "asn is invalid" {
		t.Fatalf("asn err = %v", err)
	}
}

func TestRIPEStatRequest(t *testing.T) {
	req, err := ripeStatRequest(context.Background(), announcedPath(65001))
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Host != "stat.ripe.net" {
		t.Fatalf("host = %s", req.URL.Host)
	}
	if req.URL.Path != "/data/announced-prefixes/data.json" || req.URL.RawQuery != "resource=AS65001" {
		t.Fatalf("url = %s", req.URL.String())
	}
	if req.URL.Scheme != "https" {
		t.Fatalf("scheme = %s", req.URL.Scheme)
	}
	for _, path := range []string{
		"https://stat.ripe.net/data/announced-prefixes/data.json?resource=AS65001",
		"/data/announced-prefixes/data.json?resource=AS65001/../secret",
		"/data/announced-prefixes/data.json?resource=AS65001&other=1",
		"/data/announced-prefixes/data.json?resource=AS0",
		"/other",
	} {
		if err := checkRIPEStatPath(path); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
	if _, err := hostForKind("ripestat"); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("hostForKind = %v", err)
	}
}

const mathMaxUint32 = 4294967295
