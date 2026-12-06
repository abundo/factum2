package peering

import (
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestTopologyValidation(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-1"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	iface := models.Interface{DeviceID: device.ID, Name: "Ethernet1"}
	other := models.Interface{DeviceID: device.ID, Name: "Ethernet2"}
	if err := db.Create(&iface).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	table, err := CreateTable(db, TableInput{DeviceID: device.ID, VRFName: "1:cust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateTable(db, TableInput{DeviceID: device.ID, VRFName: "bad\"vrf"}); err == nil || !strings.Contains(err.Error(), "vrf name") {
		t.Fatalf("vrf err = %v", err)
	}
	ix, err := CreateIX(db, IXInput{Name: "NETNOD Stockholm", Slug: "netnod-sto"})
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
	if _, err := CreatePNI(db, PNIInput{
		Name: "same-port", DeviceID: device.ID, InterfaceID: iface.ID,
		LocalIP: "192.0.2.1", PeerIP: "192.0.2.2", Family: "ipv4",
	}); err == nil || err.Error() != "interface already used as an ix attachment" {
		t.Fatalf("pni on ix port = %v", err)
	}
	asn := int64(65001)
	pni, err := CreatePNI(db, PNIInput{
		Name: "cust-1", DeviceID: device.ID, InterfaceID: other.ID,
		LocalIP: "198.51.100.1", PeerIP: "198.51.100.2", Family: "ipv4", RemoteASN: &asn,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateIXAttachment(db, lan.ID, IXAttachmentInput{
		DeviceID: device.ID, InterfaceID: other.ID, LocalIP4: "192.0.2.3",
	}); err == nil || err.Error() != "interface already used as a pni" {
		t.Fatalf("ix on pni port = %v", err)
	}
	off := false
	disabled, err := CreatePNI(db, PNIInput{
		Name: "down", DeviceID: device.ID, InterfaceID: other.ID,
		LocalIP: "198.51.100.1", PeerIP: "198.51.100.2", Family: "ipv4", Enabled: &off,
	})
	if err == nil {
		t.Fatal("second pni on the same interface should be refused")
	}
	_ = disabled
	if _, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "ix", IXAttachmentID: &att.ID, Family: "ipv4", PeerIP: "198.51.100.9",
	}); err == nil || err.Error() != "peer address is outside the ix lan" {
		t.Fatalf("outside = %v", err)
	}
	if _, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "ix", IXAttachmentID: &att.ID, Family: "ipv4", PeerIP: "192.0.2.1",
	}); err == nil || err.Error() != "peer address equals the local address" {
		t.Fatalf("local = %v", err)
	}
	if _, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.9",
	}); err == nil || err.Error() != "peer address does not match the pni" {
		t.Fatalf("peer = %v", err)
	}
	otherASN := int64(65002)
	if _, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.2", RemoteASN: &otherASN,
	}); err == nil || err.Error() != "remote asn does not match the pni" {
		t.Fatalf("asn = %v", err)
	}
	v6, err := CreatePrefixList(db, PrefixListInput{Name: "v6only", Family: "ipv6", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.2",
		ImportKind: KindPrefixList, ImportID: &v6.ID,
	}); err == nil || err.Error() != "policy family does not match" {
		t.Fatalf("family = %v", err)
	}
	if _, err := CreateSpoofACL(db, SpoofACLInput{Name: "IX-ACL", Kind: "ix", PNIID: pni.ID, Family: "ipv4", PrefixListID: v6.ID}); err == nil || err.Error() != "ix data-plane acl is not generated in v1" {
		t.Fatalf("ix acl = %v", err)
	}
	list, err := CreatePrefixList(db, PrefixListInput{Name: "cust-src", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateIX(db, IXInput{Name: "Uses list", Slug: "uses-list", ImportKind: KindPrefixList, ImportID: &list.ID}); err != nil {
		t.Fatal(err)
	}
	if err := DeletePrefixList(db, list.ID); err == nil || err.Error() != "object is still referenced" {
		t.Fatalf("delete list = %v", err)
	}
	hops := 0
	if _, err := CreateGroup(db, GroupInput{TableID: table.ID, Name: "BAD", GTSMHops: &hops}); err == nil || !strings.Contains(err.Error(), "gtsm_hops") {
		t.Fatalf("gtsm = %v", err)
	}
	yes := true
	session, err := CreateSession(db, SessionInput{
		TableID: table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.2",
		RemoteASN: &asn, Multihop: &yes, Enabled: &off, Description: strings.Repeat("d", 80),
		MD5Present: true, MD5Secret: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err = GetSession(db, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if session.Enabled {
		t.Fatal("enabled false was stored as true")
	}
	if session.Multihop == nil || !*session.Multihop {
		t.Fatal("multihop true was not stored")
	}
	if len([]rune(session.Description)) != 64 {
		t.Fatalf("description len = %d", len([]rune(session.Description)))
	}
	if _, err := UpdateSession(db, session.ID, SessionInput{
		TableID: table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.2",
		RemoteASN: &asn, Enabled: &off,
	}); err != nil {
		t.Fatal(err)
	}
	again, err := GetSession(db, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.MD5Secret != "s3cret" || again.MD5Clear {
		t.Fatalf("omitted secret = %q clear %v", again.MD5Secret, again.MD5Clear)
	}
	if _, err := UpdateSession(db, session.ID, SessionInput{
		TableID: table.ID, Kind: "pni", PNIID: &pni.ID, Family: "ipv4", PeerIP: "198.51.100.2",
		RemoteASN: &asn, MD5Present: true, MD5Secret: "", MD5Clear: &yes, Enabled: &off,
	}); err != nil {
		t.Fatal(err)
	}
	cleared, err := GetSession(db, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.MD5Secret != "" || !cleared.MD5Clear {
		t.Fatalf("cleared = %q %v", cleared.MD5Secret, cleared.MD5Clear)
	}
	session.PushState = "pushed"
	if err := db.Model(session).Update("push_state", "pushed").Error; err != nil {
		t.Fatal(err)
	}
	if err := DeleteSession(db, session.ID); err == nil || err.Error() != "session is pushed" {
		t.Fatalf("delete pushed = %v", err)
	}
}
