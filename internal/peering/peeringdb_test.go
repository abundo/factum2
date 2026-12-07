package peering

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

func TestPeeringDBNetDoesNotCreatePrefixes(t *testing.T) {
	db := newTestDB(t)
	beforeLists, beforeEntries, beforeSessions := peeringCounts(t, db)
	const netBody = `{"data":[{"asn":65001,"name":"Example","irr_as_set":"AS-EXAMPLE","info_prefixes4":12,"info_prefixes6":3,"prefix":"1.2.3.0/24"}]}`
	const lanBody = `{"data":[{"id":9,"asn":65001,"ix_id":7,"ixlan_id":8,"ipaddr4":"192.0.2.2","ipaddr6":"","speed":10000,"operational":true},{"id":10,"asn":65000,"ixlan_id":8,"ipaddr4":"192.0.2.1","speed":10000,"operational":true}]}`
	nets, err := decodeNets([]byte(netBody))
	if err != nil {
		t.Fatal(err)
	}
	lans, err := decodeNetixlan([]byte(lanBody))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateLocalAS(db, LocalASInput{ASN: 65000, Name: "local-pdb"}); err != nil {
		t.Fatal(err)
	}
	n, err := Ingest(db, nets, lans)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("wrote %d candidates", n)
	}
	lists, entries, sessions := peeringCounts(t, db)
	if lists != beforeLists || entries != beforeEntries || sessions != beforeSessions {
		t.Fatalf("counts lists %d→%d entries %d→%d sessions %d→%d", beforeLists, lists, beforeEntries, entries, beforeSessions, sessions)
	}
	var entriesText []models.PeeringPrefixEntry
	if err := db.Find(&entriesText).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range entriesText {
		if strings.Contains(row.Prefix, "1.2.3.0/24") {
			t.Fatalf("net prefix stored: %+v", row)
		}
	}
	rows, err := ListCandidates(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ASN != 65001 || rows[0].State != "proposed" {
		t.Fatalf("candidates = %+v", rows)
	}
	if rows[0].SuggestedMaxPrefix4 != 12 || rows[0].SuggestedMaxPrefix6 != 3 {
		t.Fatalf("suggestion = %d %d", rows[0].SuggestedMaxPrefix4, rows[0].SuggestedMaxPrefix6)
	}
	var own models.PeeringCandidate
	err = db.Where("asn = ?", 65000).First(&own).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("own asn stored: %v %+v", err, own)
	}
}

func TestAcceptCandidateCreatesDisabledSession(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-pdb", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: device.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	local, err := CreateLocalAS(db, LocalASInput{ASN: 65020, Name: "local-acc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateRouter(db, RouterInput{DeviceID: device.ID, LocalASID: local.ID}); err != nil {
		t.Fatal(err)
	}
	table, err := CreateTable(db, TableInput{DeviceID: device.ID})
	if err != nil {
		t.Fatal(err)
	}
	ix, err := CreateIX(db, IXInput{Name: "NETNOD", Slug: "netnod-pdb"})
	if err != nil {
		t.Fatal(err)
	}
	pdb := int64(80)
	lan, err := CreateIXLAN(db, ix.ID, IXLANInput{Prefix4: "192.0.2.0/24", PeeringDB: &pdb})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateIXAttachment(db, lan.ID, IXAttachmentInput{
		DeviceID: device.ID, InterfaceID: iface.ID, LocalIP4: "192.0.2.1",
	}); err != nil {
		t.Fatal(err)
	}
	beforeEntries := countModel(t, db, &models.PeeringPrefixEntry{})
	nets, err := decodeNets([]byte(`{"data":[{"asn":65021,"info_prefixes4":4,"info_prefixes6":0,"prefix":"1.2.3.0/24"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	lans, err := decodeNetixlan([]byte(`{"data":[{"id":81,"asn":65021,"ixlan_id":80,"ipaddr4":"192.0.2.2","speed":1000,"operational":false}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Ingest(db, nets, lans); err != nil {
		t.Fatal(err)
	}
	var cand models.PeeringCandidate
	if err := db.Where("netixlan_id = ?", 81).First(&cand).Error; err != nil {
		t.Fatal(err)
	}
	if cand.Operational {
		t.Fatal("operational flag was rewritten")
	}
	if _, err := AcceptCandidate(db, cand.ID, AcceptInput{DeviceID: device.ID, InterfaceID: iface.ID + 9, TableID: table.ID}); err == nil || err.Error() != "ix attachment is missing" {
		t.Fatalf("missing attachment = %v", err)
	}
	sessions, err := AcceptCandidate(db, cand.ID, AcceptInput{
		DeviceID: device.ID, InterfaceID: iface.ID, TableID: table.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Enabled || sessions[0].PeerIP4 != "192.0.2.2" {
		t.Fatalf("session = %+v", sessions)
	}
	if sessions[0].PeeringDBNetixlan == nil || *sessions[0].PeeringDBNetixlan != 81 {
		t.Fatalf("netixlan = %v", sessions[0].PeeringDBNetixlan)
	}
	got, err := GetSession(db, sessions[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.PushState == "pushed" {
		t.Fatalf("stored = enabled %v push %s", got.Enabled, got.PushState)
	}
	if countModel(t, db, &models.PeeringPrefixEntry{}) != beforeEntries {
		t.Fatal("accept wrote prefix entries")
	}
	if _, err := AcceptCandidate(db, cand.ID, AcceptInput{DeviceID: device.ID, InterfaceID: iface.ID, TableID: table.ID}); err == nil || err.Error() != "candidate is not proposed" {
		t.Fatalf("second accept = %v", err)
	}
}

func TestDismissCandidateCreatesNoSession(t *testing.T) {
	db := newTestDB(t)
	lans, err := decodeNetixlan([]byte(`{"data":[{"id":82,"asn":65022,"ixlan_id":80,"ipaddr4":"192.0.2.3","speed":1000,"operational":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Ingest(db, nil, lans); err != nil {
		t.Fatal(err)
	}
	var cand models.PeeringCandidate
	if err := db.Where("netixlan_id = ?", 82).First(&cand).Error; err != nil {
		t.Fatal(err)
	}
	before := countModel(t, db, &models.PeeringSession{})
	if err := DismissCandidate(db, cand.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&cand, cand.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cand.State != "dismissed" {
		t.Fatalf("state = %s", cand.State)
	}
	if countModel(t, db, &models.PeeringSession{}) != before {
		t.Fatal("dismiss created a session")
	}
	if err := DismissCandidate(db, cand.ID); err == nil || err.Error() != "candidate is not proposed" {
		t.Fatalf("second dismiss = %v", err)
	}
}

func TestPeeringDBRequestStaysOnHost(t *testing.T) {
	req, err := peeringDBRequest(context.Background(), "planted-key", "/api/net?asn=65001")
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Host != PeeringDBHost {
		t.Fatalf("host = %s", req.URL.Host)
	}
	if req.Header.Get("Authorization") != "Api-Key planted-key" {
		t.Fatal("authorization header missing")
	}
	if _, err := peeringDBRequest(context.Background(), "planted-key", "https://evil.example/api/net"); err == nil {
		t.Fatal("absolute url was accepted")
	}
	if _, err := hostForKind("peeringdb"); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("peeringdb kind = %v", err)
	}
	empty, err := peeringDBRequest(context.Background(), "", "/api/netixlan?ixlan_id=1")
	if err != nil {
		t.Fatal(err)
	}
	if empty.Header.Get("Authorization") != "" {
		t.Fatal("empty key set a header")
	}
	if http.MethodGet != req.Method {
		t.Fatalf("method = %s", req.Method)
	}
}

func peeringCounts(t *testing.T, db *gorm.DB) (lists, entries, sessions int64) {
	t.Helper()
	return countModel(t, db, &models.PeeringPrefixList{}),
		countModel(t, db, &models.PeeringPrefixEntry{}),
		countModel(t, db, &models.PeeringSession{})
}

func countModel(t *testing.T, db *gorm.DB, model any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}
