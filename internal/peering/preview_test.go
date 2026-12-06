package peering

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

func TestGuardCoversLan(t *testing.T) {
	lan := netip.MustParsePrefix("192.0.2.0/24")
	le := 32
	ge := 25
	if guardCoversLan([]parsedEntry{{prefix: "192.0.2.0/24", bits: 24}}, lan) {
		t.Fatal("exact permit covers longer prefixes")
	}
	if !guardCoversLan([]parsedEntry{{prefix: "192.0.2.0/24", bits: 24, le: &le}}, lan) {
		t.Fatal("le 32 does not cover the lan")
	}
	if guardCoversLan([]parsedEntry{{prefix: "192.0.2.0/24", bits: 24, ge: &ge, le: &le}}, lan) {
		t.Fatal("ge 25 covers the lan length")
	}
	if !guardCoversLan([]parsedEntry{
		{prefix: "192.0.2.0/24", bits: 24},
		{prefix: "192.0.2.0/24", bits: 24, ge: &ge, le: &le},
	}, lan) {
		t.Fatal("exact plus longer range does not cover")
	}
	if !guardCoversLan([]parsedEntry{{prefix: "192.0.2.0/16", bits: 16, le: &le}}, lan) {
		t.Fatal("covering aggregate does not cover")
	}
	p16 := netip.MustParsePrefix("192.0.2.0/16")
	if PermitAcceptsLanNLRI(p16, nil, nil, lan) {
		t.Fatal("exact aggregate accepts a more-specific")
	}
	if !PermitAcceptsLanNLRI(p16, nil, &le, lan) {
		t.Fatal("aggregate le 32 does not accept the lan")
	}
}

func TestClassifyBGPConfig(t *testing.T) {
	status, err := ClassifyBGPConfig(65000, "hostname edge\n")
	if err != nil || status != "ok" {
		t.Fatalf("zero blocks = %s %v", status, err)
	}
	status, err = ClassifyBGPConfig(65000, "router bgp 65000\n   neighbor 192.0.2.2 remote-as 65001\n")
	if err != nil || status != "ok" {
		t.Fatalf("match = %s %v", status, err)
	}
	if _, err := ClassifyBGPConfig(65000, "router bgp 65001\n"); err == nil || err.Error() != "bgp process asn mismatch" {
		t.Fatalf("mismatch = %v", err)
	}
	if _, err := ClassifyBGPConfig(65000, "router bgp 65000\nrouter bgp 65001\n"); err == nil || err.Error() != "multiple bgp processes" {
		t.Fatalf("multiple = %v", err)
	}
}

func TestPreviewDropsCoveringPermit(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	le := 32
	list := lab.mustList(t, "CUST", []EntryInput{
		{Prefix: "192.0.2.0/24", LE: &le, Seq: 10},
		{Prefix: "203.0.113.0/24", Seq: 20},
	})
	session := lab.mustIXSession(t, "192.0.2.2", list.ID, list.ID, "peer")
	view, err := PreviewSession(db, session.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	if view.ASNCheck != "skipped" {
		t.Fatalf("asn check = %s", view.ASNCheck)
	}
	text := strings.Join(view.Commands, "\n")
	if !strings.Contains(text, "ip prefix-list CUST seq 10 deny 192.0.2.0/24 le 32") {
		t.Fatalf("deny missing:\n%s", text)
	}
	if !strings.Contains(text, "ip prefix-list CUST seq 20 permit 203.0.113.0/24") {
		t.Fatalf("kept permit missing:\n%s", text)
	}
	if strings.Contains(text, "permit 192.0.2.0/24") {
		t.Fatalf("covering permit was rendered:\n%s", text)
	}
	if strings.Contains(text, "access-group") || strings.Contains(text, "deny ip any any") || strings.Contains(text, "access-list") {
		t.Fatalf("ix plan selected an edge acl:\n%s", text)
	}
	if strings.Contains(text, "no neighbor") || strings.Contains(text, "no router bgp") || strings.Contains(text, "no ip prefix-list") {
		t.Fatalf("normal preview removes state:\n%s", text)
	}
	if len(view.IXLanPermitsDropped) != 1 || view.IXLanPermitsDropped[0] != "192.0.2.0/24" {
		t.Fatalf("dropped = %v", view.IXLanPermitsDropped)
	}
	if len(view.IXLanDenies) != 1 || view.IXLanDenies[0] != "192.0.2.0/24" {
		t.Fatalf("denies = %v", view.IXLanDenies)
	}
	denyAt := strings.Index(text, "seq 10 deny")
	permitAt := strings.Index(text, "seq 20 permit")
	if denyAt < 0 || permitAt < 0 || denyAt > permitAt {
		t.Fatalf("deny seq is not lower:\n%s", text)
	}
}

func TestPreviewUnionsTwoIXLans(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	list := lab.mustList(t, "CUST", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	first := lab.mustIXSession(t, "192.0.2.2", list.ID, list.ID, "peer")
	lab.mustSecondIX(t, "198.51.100.2", list.ID)
	view, err := PreviewSession(db, first.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if !strings.Contains(text, "seq 10 deny 192.0.2.0/24 le 32") || !strings.Contains(text, "seq 20 deny 198.51.100.0/24 le 32") {
		t.Fatalf("union denies:\n%s", text)
	}
	if !strings.Contains(text, "seq 30 permit 203.0.113.0/24") {
		t.Fatalf("kept permit:\n%s", text)
	}
	if strings.Contains(text, "neighbor 198.51.100.2") {
		t.Fatalf("session preview included the other neighbor:\n%s", text)
	}
	tableView, err := PreviewTable(db, lab.table.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	tableText := strings.Join(tableView.Commands, "\n")
	if strings.Count(tableText, "ip prefix-list CUST seq 10 deny") != 1 {
		t.Fatalf("list rendered more than once:\n%s", tableText)
	}
	if !strings.Contains(tableText, "neighbor 198.51.100.2") || !strings.Contains(tableText, "neighbor 192.0.2.2") {
		t.Fatalf("table plan neighbors:\n%s", tableText)
	}
}

func TestPreviewRemoveBlobOnce(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	list := lab.mustList(t, "CUST", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	lab.mustIXSession(t, "192.0.2.2", list.ID, list.ID, "peer")
	lab.mustSecondIX(t, "198.51.100.2", list.ID)
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: lab.device.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, State: "pushed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	view, err := PreviewTable(db, lab.table.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if strings.Count(text, "no ip prefix-list CUST") != 1 {
		t.Fatalf("remove count:\n%s", text)
	}
	if strings.Contains(text, "no neighbor") || strings.Contains(text, "no router bgp") {
		t.Fatalf("bgp remove:\n%s", text)
	}
}

func TestPreviewPasswordOnOwner(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	list := lab.mustList(t, "CUST", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	asn := int64(65001)
	group, err := CreateGroup(db, GroupInput{
		TableID: lab.table.ID, Name: "PEER", RemoteASN: &asn, MD5Present: true, MD5Secret: "groupsecret",
	})
	if err != nil {
		t.Fatal(err)
	}
	inherited := lab.sessionOn(t, "192.0.2.2", &group.ID, list.ID, "peer", "")
	view, err := PreviewSession(db, inherited.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if !strings.Contains(text, "neighbor PEER password 0 groupsecret") {
		t.Fatalf("group password missing:\n%s", text)
	}
	if strings.Contains(text, "neighbor 192.0.2.2 password") {
		t.Fatalf("inherited secret was copied onto the neighbor:\n%s", text)
	}
	owned := lab.sessionOn(t, "192.0.2.3", &group.ID, list.ID, "peer", "neighsecret")
	ownedView, err := PreviewSession(db, owned.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	ownedText := strings.Join(ownedView.Commands, "\n")
	if !strings.Contains(ownedText, "neighbor 192.0.2.3 password 0 neighsecret") {
		t.Fatalf("neighbor password missing:\n%s", ownedText)
	}
	if strings.Contains(ownedText, "neighbor 192.0.2.3 password 0 groupsecret") {
		t.Fatalf("neighbor also got the group secret:\n%s", ownedText)
	}
}

func TestPreviewTransitGuard(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	export := lab.mustList(t, "OUT", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	open, err := CreateRouteMap(db, RouteMapInput{Name: "TRANSIT-IN", Family: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceClauses(db, open.ID, []ClauseInput{{Seq: 10, Action: "permit"}}); err != nil {
		t.Fatal(err)
	}
	session := lab.mustPolicy(t, "192.0.2.2", nil, KindRouteMap, open.ID, KindPrefixList, export.ID, "transit", "")
	_, err = PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "ix lan deny missing")

	exact := lab.mustList(t, "GUARD", []EntryInput{{Prefix: "192.0.2.0/24", Seq: 10}})
	if err := ReplaceClauses(db, open.ID, []ClauseInput{
		{Seq: 10, Action: "deny", MatchPrefixListID: &exact.ID},
		{Seq: 20, Action: "permit"},
	}); err != nil {
		t.Fatal(err)
	}
	_, err = PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "ix lan deny missing")

	le := 32
	covering := lab.mustList(t, "GUARD-LE", []EntryInput{{Prefix: "192.0.2.0/24", LE: &le, Seq: 10}})
	if err := ReplaceClauses(db, open.ID, []ClauseInput{
		{Seq: 10, Action: "deny", MatchPrefixListID: &covering.ID},
		{Seq: 20, Action: "permit"},
	}); err != nil {
		t.Fatal(err)
	}
	view, err := PreviewSession(db, session.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(view.Commands, "\n"), "permit 192.0.2.0/24 le 32") {
		t.Fatalf("guard body:\n%s", strings.Join(view.Commands, "\n"))
	}

	inbound := lab.mustList(t, "ALSO-IN", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	_ = inbound
	filterSession := lab.sessionOn(t, "192.0.2.3", nil, covering.ID, "customer", "")
	if filterSession.ID == 0 {
		t.Fatal("filter session")
	}
	_, err = PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "ix lan guard list is also an inbound filter")
}

func TestPreviewTransitPrefixList(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	list := lab.mustList(t, "TRANSIT", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	session := lab.mustIXSession(t, "192.0.2.2", list.ID, list.ID, "transit")
	_, err := PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "transit inbound must be a route-map")
	view, err := PreviewSession(db, session.ID, PreviewInput{AcknowledgeTransitFilter: true})
	if err != nil {
		t.Fatal(err)
	}
	if !view.ImplicitDeny || view.ImplicitDenyNote == "" {
		t.Fatalf("implicit = %v %q", view.ImplicitDeny, view.ImplicitDenyNote)
	}
	if strings.Contains(strings.Join(view.Commands, "\n"), "!") {
		t.Fatalf("note leaked into commands:\n%s", strings.Join(view.Commands, "\n"))
	}
}

func TestPreviewSkipsEmptyPermitSet(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	empty := lab.mustList(t, "EMPTY", nil)
	matched := lab.mustList(t, "KEPT", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	rm, err := CreateRouteMap(db, RouteMapInput{Name: "PEER-IN", Family: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceClauses(db, rm.ID, []ClauseInput{
		{Seq: 10, Action: "permit", MatchPrefixListID: &empty.ID},
		{Seq: 20, Action: "permit", MatchPrefixListID: &matched.ID},
	}); err != nil {
		t.Fatal(err)
	}
	session := lab.mustPolicy(t, "192.0.2.2", nil, KindRouteMap, rm.ID, KindPrefixList, matched.ID, "peer", "")
	view, err := PreviewSession(db, session.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if strings.Contains(text, "ip prefix-list EMPTY") {
		t.Fatalf("empty permit set was selected:\n%s", text)
	}
	if !strings.Contains(text, "prefix-list KEPT") {
		t.Fatalf("kept list missing:\n%s", text)
	}
}

func TestPreviewRejects(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	list := lab.mustList(t, "CUST", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	session := lab.mustIXSession(t, "192.0.2.2", list.ID, list.ID, "peer")
	base := SessionInput{
		TableID: lab.table.ID, Kind: "ix", IXAttachmentID: &lab.att.ID, Family: "ipv4",
		PeerIP: "192.0.2.2", RemoteASN: lab.asn, Relationship: "peer",
		ImportKind: KindPrefixList, ImportID: &list.ID, ExportKind: KindPrefixList, ExportID: &list.ID,
	}
	yes := true
	base.Multihop = &yes
	if _, err := UpdateSession(db, session.ID, base); err != nil {
		t.Fatal(err)
	}
	_, err := PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "multihop is not rendered in v1")

	empty, err := CreateTable(db, TableInput{DeviceID: lab.device.ID, VRFName: "other"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = PreviewTable(db, empty.ID, PreviewInput{})
	wantStatus(t, err, 400, "empty command list")

	off := false
	base.Multihop = nil
	base.Enabled = &off
	if _, err := UpdateSession(db, session.ID, base); err != nil {
		t.Fatal(err)
	}
	_, err = PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "session is disabled")

	if err := db.Model(&lab.device).Update("platform", "vrp").Error; err != nil {
		t.Fatal(err)
	}
	on := true
	base.Enabled = &on
	if _, err := UpdateSession(db, session.ID, base); err != nil {
		t.Fatal(err)
	}
	_, err = PreviewSession(db, session.ID, PreviewInput{})
	wantStatus(t, err, 400, "no CLI object for peering-bgp/vrp")
}

func TestPreviewDeleteNeighbor(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	list := lab.mustList(t, "CUST", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	session := lab.mustIXSession(t, "192.0.2.2", list.ID, list.ID, "peer")
	view, err := PreviewSession(db, session.ID, PreviewInput{DeletedNeighbors: []string{session.PeerIP}})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if strings.Count(text, "no neighbor 192.0.2.2") != 1 || strings.Contains(text, "no router bgp") {
		t.Fatalf("delete plan:\n%s", text)
	}
	if strings.Contains(text, "neighbor 192.0.2.2 remote-as") {
		t.Fatalf("deleted neighbor was also added:\n%s", text)
	}
}

func TestPreviewIPv6Deny(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-6", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: device.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	local, err := CreateLocalAS(db, LocalASInput{ASN: 65000, Name: "local6"})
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
	ix, err := CreateIX(db, IXInput{Name: "V6IX", Slug: "v6ix"})
	if err != nil {
		t.Fatal(err)
	}
	lan, err := CreateIXLAN(db, ix.ID, IXLANInput{Prefix6: "2001:db8:1::/64"})
	if err != nil {
		t.Fatal(err)
	}
	att, err := CreateIXAttachment(db, lan.ID, IXAttachmentInput{
		DeviceID: device.ID, InterfaceID: iface.ID, LocalIP6: "2001:db8:1::1",
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := CreatePrefixList(db, PrefixListInput{Name: "CUST6", Family: "ipv6", Origin: "manual", MaxLen: 128})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceEntries(db, list.ID, []EntryInput{{Prefix: "2001:db8:2::/64", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	asn := int64(65001)
	session, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "ix", IXAttachmentID: &att.ID, Family: "ipv6", PeerIP: "2001:db8:1::2",
		RemoteASN: &asn, Relationship: "peer",
		ImportKind: KindPrefixList, ImportID: &list.ID, ExportKind: KindPrefixList, ExportID: &list.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := PreviewSession(db, session.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if !strings.Contains(text, "ipv6 prefix-list CUST6 seq 10 deny 2001:db8:1::/64 le 128") {
		t.Fatalf("ipv6 deny:\n%s", text)
	}
	if strings.Contains(text, "ip prefix-list") || strings.Contains(text, "access-group") {
		t.Fatalf("ipv6 plan:\n%s", text)
	}
}

func TestPreviewEdgeACL(t *testing.T) {
	db := newTestDB(t)
	lab := newPreviewLab(t, db)
	sources := lab.mustList(t, "SRC", []EntryInput{{Prefix: "198.51.100.0/24", Seq: 10}})
	policy := lab.mustList(t, "CUST", []EntryInput{{Prefix: "203.0.113.0/24", Seq: 10}})
	asn := int64(65001)
	pni, err := CreatePNI(db, PNIInput{
		Name: "cust", DeviceID: lab.device.ID, InterfaceID: lab.iface2.ID,
		LocalIP: "198.51.100.1", PeerIP: "198.51.100.2", Family: "ipv4", RemoteASN: &asn,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSpoofACL(db, SpoofACLInput{
		Name: "PNI-IN", Kind: "edge", PNIID: pni.ID, Family: "ipv4", PrefixListID: sources.ID,
	}); err != nil {
		t.Fatal(err)
	}
	session, err := CreateSession(db, SessionInput{
		TableID: lab.table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.2",
		RemoteASN: &asn, Relationship: "customer",
		ImportKind: KindPrefixList, ImportID: &policy.ID, ExportKind: KindPrefixList, ExportID: &policy.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := PreviewSession(db, session.ID, PreviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(view.Commands, "\n")
	if !strings.Contains(text, "ip access-list PNI-IN") || !strings.Contains(text, "permit ip 198.51.100.0/24 any") || !strings.Contains(text, "deny ip any any") {
		t.Fatalf("edge acl:\n%s", text)
	}
	if strings.Contains(text, "access-group") {
		t.Fatalf("acl binds the interface:\n%s", text)
	}
}

type previewLab struct {
	db     *gorm.DB
	device models.Device
	table  *models.PeeringTable
	att    *models.PeeringIXAttachment
	iface2 models.Interface
	ix2    *models.PeeringIX
	lan2   *models.PeeringIXLAN
	asn    *int64
}

func newPreviewLab(t *testing.T, db *gorm.DB) *previewLab {
	t.Helper()
	device := models.Device{Name: "edge-1", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: device.ID, Name: "Ethernet1"}
	iface2 := models.Interface{DeviceID: device.ID, Name: "Ethernet2"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&iface2).Error; err != nil {
		t.Fatal(err)
	}
	local, err := CreateLocalAS(db, LocalASInput{ASN: 65000, Name: "local"})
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
	ix, err := CreateIX(db, IXInput{Name: "NETNOD", Slug: "netnod"})
	if err != nil {
		t.Fatal(err)
	}
	lan, err := CreateIXLAN(db, ix.ID, IXLANInput{Prefix4: "192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	att, err := CreateIXAttachment(db, lan.ID, IXAttachmentInput{
		DeviceID: device.ID, InterfaceID: iface.ID, LocalIP4: "192.0.2.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	asn := int64(65001)
	return &previewLab{db: db, device: device, table: table, att: att, iface2: iface2, asn: &asn}
}

func (lab *previewLab) mustList(t *testing.T, name string, entries []EntryInput) *models.PeeringPrefixList {
	t.Helper()
	row, err := CreatePrefixList(lab.db, PrefixListInput{Name: name, Family: "ipv4", Origin: "manual", MaxLen: 32})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceEntries(lab.db, row.ID, entries); err != nil {
		t.Fatal(err)
	}
	return row
}

func (lab *previewLab) mustIXSession(t *testing.T, peer string, importID, exportID uint, relationship string) *models.PeeringSession {
	t.Helper()
	return lab.mustPolicy(t, peer, nil, KindPrefixList, importID, KindPrefixList, exportID, relationship, "")
}

func (lab *previewLab) sessionOn(t *testing.T, peer string, groupID *uint, policyID uint, relationship, secret string) *models.PeeringSession {
	t.Helper()
	return lab.mustPolicy(t, peer, groupID, KindPrefixList, policyID, KindPrefixList, policyID, relationship, secret)
}

func (lab *previewLab) mustPolicy(t *testing.T, peer string, groupID *uint, importKind string, importID uint, exportKind string, exportID uint, relationship, secret string) *models.PeeringSession {
	t.Helper()
	in := SessionInput{
		TableID: lab.table.ID, GroupID: groupID, Kind: "ix", IXAttachmentID: &lab.att.ID,
		Family: "ipv4", PeerIP: peer, RemoteASN: lab.asn, Relationship: relationship,
		ImportKind: importKind, ImportID: &importID, ExportKind: exportKind, ExportID: &exportID,
	}
	if secret != "" {
		in.MD5Present = true
		in.MD5Secret = secret
	}
	row, err := CreateSession(lab.db, in)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func (lab *previewLab) mustSecondIX(t *testing.T, peer string, policyID uint) {
	t.Helper()
	iface := models.Interface{DeviceID: lab.device.ID, Name: "Ethernet3"}
	if err := lab.db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	ix, err := CreateIX(lab.db, IXInput{Name: "STHIX", Slug: "sthix"})
	if err != nil {
		t.Fatal(err)
	}
	lan, err := CreateIXLAN(lab.db, ix.ID, IXLANInput{Prefix4: "198.51.100.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	att, err := CreateIXAttachment(lab.db, lan.ID, IXAttachmentInput{
		DeviceID: lab.device.ID, InterfaceID: iface.ID, LocalIP4: "198.51.100.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSession(lab.db, SessionInput{
		TableID: lab.table.ID, Kind: "ix", IXAttachmentID: &att.ID, Family: "ipv4", PeerIP: peer,
		RemoteASN: lab.asn, Relationship: "peer",
		ImportKind: KindPrefixList, ImportID: &policyID, ExportKind: KindPrefixList, ExportID: &policyID,
	}); err != nil {
		t.Fatal(err)
	}
}
