package peering

import (
	"testing"

	"github.com/abundo/factum2/models"
)

func TestResolveNETNOD(t *testing.T) {
	peerIn := uint(11)
	exportAggregates := uint(22)
	other := uint(33)
	hops := 1
	on := true
	asn := int64(65001)
	ix := models.PeeringIX{
		Name: "NETNOD Stockholm", Slug: "netnod-sto",
		ImportPolicyKind: KindPrefixList, ImportPolicyID: &peerIn,
	}
	ix.ID = 7
	group := models.PeeringGroup{
		Name: "PEER-IX", GTSMHops: &hops, BFDEnabled: &on, GracefulRestart: &on,
	}
	group.ID = 3
	session := models.PeeringSession{
		Kind: "ix", Family: "ipv4", PeerIP: "192.0.2.2",
		RemoteASN: &asn, GroupID: &group.ID,
		ExportPolicyKind: KindRouteMap, ExportPolicyID: &exportAggregates,
	}
	session.ID = 1
	got := Resolve(session, &group, &ix, nil)
	if got.Import.Source != "ix" || got.Import.Kind != KindPrefixList || got.Import.ID != peerIn {
		t.Fatalf("import = %+v", got.Import)
	}
	if got.Export.Source != "session" || got.Export.Kind != KindRouteMap || got.Export.ID != exportAggregates {
		t.Fatalf("export = %+v", got.Export)
	}
	if got.RemoteASN == nil || *got.RemoteASN != 65001 {
		t.Fatalf("asn = %v", got.RemoteASN)
	}
	if got.GTSMHops == nil || *got.GTSMHops != 1 || got.BFDEnabled == nil || !*got.BFDEnabled {
		t.Fatalf("knobs gtsm=%v bfd=%v", got.GTSMHops, got.BFDEnabled)
	}
	if got.GracefulRestart == nil || !*got.GracefulRestart {
		t.Fatal("graceful restart was not inherited")
	}
	if got.MD5 != "" || got.Multihop {
		t.Fatalf("md5 %q multihop %v", got.MD5, got.Multihop)
	}

	second := session
	second.ID = 2
	second.ImportPolicyKind = KindPrefixList
	second.ImportPolicyID = &other
	secondGot := Resolve(second, &group, &ix, nil)
	if secondGot.Import.ID != other || secondGot.Import.Source != "session" {
		t.Fatalf("second import = %+v", secondGot.Import)
	}
	again := Resolve(session, &group, &ix, nil)
	if again.Import.ID != peerIn || again.Import.Source != "ix" {
		t.Fatalf("first session changed: %+v", again.Import)
	}
}

func TestResolveMultihopAndMD5(t *testing.T) {
	yes := true
	group := models.PeeringGroup{MD5Secret: "group-secret", Multihop: &yes}
	session := models.PeeringSession{}
	got := Resolve(session, &group, nil, nil)
	if !got.Multihop || got.MD5 != "group-secret" {
		t.Fatalf("inherited = %+v", got)
	}
	no := false
	session.Multihop = &no
	session.MD5Clear = true
	got = Resolve(session, &group, nil, nil)
	if got.Multihop || got.MD5 != "" {
		t.Fatalf("override = multihop %v md5 %q", got.Multihop, got.MD5)
	}
	session.MD5Clear = false
	session.MD5Secret = "session-secret"
	got = Resolve(session, &group, nil, nil)
	if got.MD5 != "session-secret" {
		t.Fatalf("session secret = %q", got.MD5)
	}
}

func TestResolveRelationshipFallback(t *testing.T) {
	listID := uint(9)
	policies := []models.PeeringRelationshipPolicy{{
		Relationship: "peer", Direction: "in", ObjectKind: KindPrefixList, ObjectID: listID,
	}}
	group := models.PeeringGroup{Relationship: "peer"}
	session := models.PeeringSession{Kind: "pni"}
	got := Resolve(session, &group, nil, policies)
	if got.Relationship != "peer" || got.Import.Source != "relationship" || got.Import.ID != listID {
		t.Fatalf("got = %+v import %+v", got.Relationship, got.Import)
	}
	if got.Export.Kind != "" {
		t.Fatalf("export = %+v", got.Export)
	}
}

func TestInheritedListReferencesDevice(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-1"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: device.ID, Name: "Ethernet1"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	table, err := CreateTable(db, TableInput{DeviceID: device.ID})
	if err != nil {
		t.Fatal(err)
	}
	list, err := CreatePrefixList(db, PrefixListInput{Name: "peer-in", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := CreatePrefixList(db, PrefixListInput{Name: "peer-in-as65099", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	ix, err := CreateIX(db, IXInput{
		Name: "NETNOD Stockholm", Slug: "netnod-sto",
		ImportKind: KindPrefixList, ImportID: &list.ID,
	})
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
	hops := 1
	on := true
	group, err := CreateGroup(db, GroupInput{
		TableID: table.ID, Name: "PEER-IX", GTSMHops: &hops, BFDEnabled: &on, GracefulRestart: &on,
	})
	if err != nil {
		t.Fatal(err)
	}
	asn := int64(65001)
	session, err := CreateSession(db, SessionInput{
		TableID: table.ID, GroupID: &group.ID, Kind: "ix", IXAttachmentID: &att.ID,
		Family: "ipv4", PeerIP: "192.0.2.2", RemoteASN: &asn,
	})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := devicesReferencingList(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != device.ID {
		t.Fatalf("devices = %v", ids)
	}
	session.ImportPolicyKind = KindPrefixList
	session.ImportPolicyID = &other.ID
	if err := db.Save(session).Error; err != nil {
		t.Fatal(err)
	}
	ids, err = devicesReferencingList(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 {
		t.Fatalf("overridden session still references the ix list: %v", ids)
	}
	ids, err = devicesReferencingList(db, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != device.ID {
		t.Fatalf("override devices = %v", ids)
	}
}
