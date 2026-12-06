package peering

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

func TestBogonSeedOnceAndKeepsEdits(t *testing.T) {
	db := newTestDB(t)
	for _, name := range []string{"bogon-v4", "bogon-v6"} {
		var n int64
		if err := db.Model(&models.PeeringPrefixList{}).Where("name = ?", name).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("%s count = %d", name, n)
		}
	}
	var row models.PeeringPrefixList
	if err := db.Where("name = ?", "bogon-v4").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.AcceptedHash == "" || row.AcceptedCount != len(bogonV4) || row.Origin != "manual" {
		t.Fatalf("bogon-v4 = %+v", row)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&models.PeeringPrefixList{}).Where("name = ?", "bogon-v4").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("second seed count = %d", n)
	}

	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ? AND prefix = ?", row.ID, "10.0.0.0/8").
		Update("prefix", "192.0.2.0/25").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&row).Update("accepted_hash", "").Error; err != nil {
		t.Fatal(err)
	}
	if err := EnsureBogons(db); err != nil {
		t.Fatal(err)
	}
	var edited int64
	if err := db.Model(&models.PeeringPrefixEntry{}).Where("list_id = ? AND prefix = ?", row.ID, "192.0.2.0/25").Count(&edited).Error; err != nil {
		t.Fatal(err)
	}
	if edited != 1 {
		t.Fatal("operator edit was overwritten")
	}

	if err := db.Where("list_id = ?", row.ID).Delete(&models.PeeringPrefixEntry{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&models.PeeringPrefixList{}, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}
	var restored models.PeeringPrefixList
	if err := db.Where("name = ?", "bogon-v4").First(&restored).Error; err != nil {
		t.Fatal(err)
	}
	if restored.AcceptedCount != len(bogonV4) || restored.AcceptedHash == "" {
		t.Fatalf("restored = %+v", restored)
	}
}

func TestBogonPrefixesCanonical(t *testing.T) {
	for _, raw := range BogonPrefixes() {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if p.String() != raw {
			t.Fatalf("canonical %s != %s", p.String(), raw)
		}
		if p.Bits() == 0 {
			t.Fatalf("default route in bogon set: %s", raw)
		}
	}
}

func TestCanonicalHashOrderAndEmpty(t *testing.T) {
	if CanonicalHash(nil) != "" {
		t.Fatal("empty hash must be empty")
	}
	a := CanonicalHash([]CanonEntry{{Prefix: "198.51.100.0/24"}, {Prefix: "192.0.2.0/24"}})
	b := CanonicalHash([]CanonEntry{{Prefix: "192.0.2.0/24"}, {Prefix: "198.51.100.0/24"}})
	if a == "" || a != b {
		t.Fatalf("hash a=%s b=%s", a, b)
	}
}

func TestPrefixListValidation(t *testing.T) {
	db := newTestDB(t)
	if _, err := CreatePrefixList(db, PrefixListInput{Name: "9no", Family: "ipv4", Origin: "manual"}); err == nil {
		t.Fatal("bad name accepted")
	} else {
		wantStatus(t, err, 400, "name must match")
	}

	list, err := CreatePrefixList(db, PrefixListInput{Name: "cust4", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	ge, le := 30, 28
	cases := []struct {
		entries []EntryInput
		part    string
	}{
		{[]EntryInput{{Prefix: "192.0.2.1/24", Seq: 10}}, "host bits"},
		{[]EntryInput{{Prefix: "not-a-prefix", Seq: 10}}, "not a masked prefix"},
		{[]EntryInput{{Prefix: "192.0.2.0/24", Seq: 1000000}}, "seq must be 1..999999"},
		{[]EntryInput{{Prefix: "0.0.0.0/0", Seq: 10}}, "default route"},
		{[]EntryInput{{Prefix: "192.0.2.0/24", GE: &ge, LE: &le, Seq: 10}}, "ge is greater than le"},
		{[]EntryInput{{Prefix: "192.0.2.0/24", Seq: 10}, {Prefix: "192.0.2.0/24", Seq: 20}}, "duplicate prefix"},
	}
	wide, err := CreatePrefixList(db, PrefixListInput{Name: "wide4", Family: "ipv4", Origin: "manual", MaxLen: 32})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		target := list.ID
		if tc.part == "ge is greater than le" {
			target = wide.ID
		}
		err := ReplaceEntries(db, target, tc.entries)
		wantStatus(t, err, 400, tc.part)
	}

	irr, err := CreatePrefixList(db, PrefixListInput{Name: "fromirr", Family: "ipv4", Origin: "irr", ASSet: "AS-EXAMPLE"})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, ReplaceEntries(db, irr.ID, []EntryInput{{Prefix: "192.0.2.0/24", Seq: 10}}), 400, "irr lists are not replaced")

	if err := ReplaceEntries(db, list.ID, []EntryInput{{Prefix: "192.0.2.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	var stored models.PeeringPrefixList
	if err := db.First(&stored, list.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AcceptedCount != 1 || stored.AcceptedHash == "" {
		t.Fatalf("accepted = %+v", stored)
	}
	if err := ReplaceEntries(db, list.ID, nil); err != nil {
		t.Fatal(err)
	}
}

func TestInboundShapes(t *testing.T) {
	db := newTestDB(t)
	list := mustList(t, db, "cust4", "ipv4", "manual", 0)
	if err := ReplaceEntries(db, list.ID, []EntryInput{{Prefix: "192.0.2.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	if err := PutRelationshipPolicies(db, []PolicyCell{{
		Relationship: "customer", Direction: "in", ObjectKind: KindPrefixList, ObjectID: list.ID,
	}}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, ReplaceEntries(db, list.ID, nil), 400, "prefix-list has no permit")
	if err := PutRelationshipPolicies(db, nil); err != nil {
		t.Fatal(err)
	}

	transit := mustList(t, db, "trans4", "ipv4", "manual", 24)
	if err := ReplaceEntries(db, transit.ID, []EntryInput{{Prefix: "198.51.100.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, PutRelationshipPolicies(db, []PolicyCell{{
		Relationship: "transit", Direction: "in", ObjectKind: KindPrefixList, ObjectID: transit.ID,
	}}), 400, "transit inbound must be a route-map")
	if err := PutRelationshipPolicies(db, []PolicyCell{{
		Relationship: "transit", Direction: "in", ObjectKind: KindPrefixList, ObjectID: transit.ID,
		AcknowledgeTransitFilter: true,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceEntries(db, transit.ID, []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}

	rm, err := CreateRouteMap(db, RouteMapInput{Name: "trans-in", Family: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	permitAll := []ClauseInput{{Seq: 10, Action: "permit"}}
	if err := ReplaceClauses(db, rm.ID, permitAll); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, PutRelationshipPolicies(db, []PolicyCell{{
		Relationship: "customer", Direction: "in", ObjectKind: KindRouteMap, ObjectID: rm.ID,
	}}), 400, "permit all is not legal")
	if err := PutRelationshipPolicies(db, []PolicyCell{{
		Relationship: "transit", Direction: "in", ObjectKind: KindRouteMap, ObjectID: rm.ID,
	}}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, ReplaceClauses(db, rm.ID, []ClauseInput{
		{Seq: 10, Action: "permit"},
		{Seq: 20, Action: "permit"},
	}), 400, "permit all is only legal as the last")
	wantStatus(t, ReplaceClauses(db, rm.ID, []ClauseInput{
		{Seq: 10, Action: "deny", MatchPrefixListID: &list.ID},
	}), 400, "must end in permit all")

	v6, err := CreatePrefixList(db, PrefixListInput{Name: "v6only", Family: "ipv6", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, ReplaceClauses(db, rm.ID, []ClauseInput{
		{Seq: 20, Action: "permit", MatchPrefixListID: &v6.ID},
	}), 400, "family does not match")
}

func TestDeleteReferenced(t *testing.T) {
	db := newTestDB(t)
	list := mustList(t, db, "edge4", "ipv4", "manual", 24)
	if err := ReplaceEntries(db, list.ID, []EntryInput{{Prefix: "192.0.2.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	rm, err := CreateRouteMap(db, RouteMapInput{Name: "out4", Family: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceClauses(db, rm.ID, []ClauseInput{{Seq: 10, Action: "permit", MatchPrefixListID: &list.ID}}); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, DeletePrefixList(db, list.ID), 409, "still referenced")

	id := list.ID
	sess := models.PeeringSession{
		TableID: 1, Kind: "pni", Family: "ipv4", PeerIP: "192.0.2.1",
		ImportPolicyKind: KindRouteMap, ImportPolicyID: &rm.ID,
	}
	if err := db.Create(&sess).Error; err != nil {
		t.Fatal(err)
	}
	wantStatus(t, DeleteRouteMap(db, rm.ID), 409, "still referenced")
	if err := db.Delete(&sess).Error; err != nil {
		t.Fatal(err)
	}
	if err := DeleteRouteMap(db, rm.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeletePrefixList(db, id); err != nil {
		t.Fatal(err)
	}
}

func mustList(t *testing.T, db *gorm.DB, name, family, origin string, maxLen int) *models.PeeringPrefixList {
	t.Helper()
	row, err := CreatePrefixList(db, PrefixListInput{Name: name, Family: family, Origin: origin, MaxLen: maxLen})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func wantStatus(t *testing.T, err error, status int, part string) {
	t.Helper()
	var se *StatusError
	if !errors.As(err, &se) {
		t.Fatalf("got %v, want %d %q", err, status, part)
	}
	if se.Status != status || (part != "" && !strings.Contains(se.Message, part)) {
		t.Fatalf("status %d message %q, want %d %q", se.Status, se.Message, status, part)
	}
}
