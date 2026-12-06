package peering

import (
	"strings"
	"testing"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return db
}

func TestSeedCLIIdempotentAndEditable(t *testing.T) {
	db := newTestDB(t)
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}

	obj, err := LookupCLI(db, ObjectPrefixList, PlatformEOS)
	if err != nil {
		t.Fatal(err)
	}
	if obj.ServiceTypeID != nil {
		t.Fatalf("peering CLI got a service type %d", *obj.ServiceTypeID)
	}
	feats, err := cfgmgmt.ListCLIFeatures(db, obj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(feats) != 1 || feats[0].Name != featureBody {
		t.Fatalf("features = %+v", feats)
	}
	shipped := feats[0].AddCommands

	feats[0].AddCommands = "operator edit\n"
	if err := db.Save(&feats[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}
	again, err := cfgmgmt.ListCLIFeatures(db, obj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again[0].AddCommands != "operator edit\n" {
		t.Fatalf("operator edit was overwritten: %q", again[0].AddCommands)
	}

	sum := cfgmgmt.CLIObjectChecksum(obj.Platform, obj.PayloadKind, obj.Payload.Context, again)
	if err := db.Model(&models.ConfigScope{}).Where("id = ?", obj.ID).Update("seed_checksum", sum).Error; err != nil {
		t.Fatal(err)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}
	restored, err := cfgmgmt.ListCLIFeatures(db, obj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored[0].AddCommands != shipped {
		t.Fatalf("checksum match did not restore the shipped add blob")
	}

	restored[0].AddCommands = "hand made\n"
	if err := db.Save(&restored[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.ConfigScope{}).Where("id = ?", obj.ID).Update("seed_checksum", "").Error; err != nil {
		t.Fatal(err)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}
	hand, err := cfgmgmt.ListCLIFeatures(db, obj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if hand[0].AddCommands != "hand made\n" {
		t.Fatalf("empty checksum was overwritten: %q", hand[0].AddCommands)
	}

	var n int64
	if err := db.Model(&models.PeeringFetchSource{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Fatalf("fetch sources = %d", n)
	}
	if err := SeedCLI(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.PeeringFetchSource{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Fatalf("fetch sources after reseed = %d", n)
	}
}

func TestLookupMissingPlatform(t *testing.T) {
	db := newTestDB(t)
	_, err := LookupCLI(db, ObjectBGP, "vrp")
	if err == nil || err.Error() != "no CLI object for peering-bgp/vrp" {
		t.Fatalf("err = %v", err)
	}
}

func TestRenderShippedEOS(t *testing.T) {
	db := newTestDB(t)

	v4, err := RenderCLI(db, ObjectPrefixList, PlatformEOS, PrefixList{
		Name:   "CUSTOMERS",
		Family: "ipv4",
		Entries: []PrefixEntry{
			{Seq: 10, Action: "deny", Prefix: "192.0.2.0/24", LE: 32},
			{Seq: 20, Action: "permit", Prefix: "198.51.100.0/24"},
		},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	wantV4 := []string{
		"ip prefix-list CUSTOMERS seq 10 deny 192.0.2.0/24 le 32",
		"ip prefix-list CUSTOMERS seq 20 permit 198.51.100.0/24",
	}
	if strings.Join(v4, "\n") != strings.Join(wantV4, "\n") {
		t.Fatalf("ipv4 list:\n%s", strings.Join(v4, "\n"))
	}
	for _, line := range v4 {
		if strings.Contains(line, "ipv6") || strings.HasPrefix(line, "no ") {
			t.Fatalf("unexpected line %q", line)
		}
	}

	v6, err := RenderCLI(db, ObjectPrefixList, PlatformEOS, PrefixList{
		Name:   "CUSTOMERS6",
		Family: "ipv6",
		Entries: []PrefixEntry{
			{Seq: 10, Action: "deny", Prefix: "2001:db8::/32", LE: 128},
			{Seq: 20, Action: "permit", Prefix: "2001:db8:1::/48", GE: 48},
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantV6 := []string{
		"no ipv6 prefix-list CUSTOMERS6",
		"ipv6 prefix-list CUSTOMERS6 seq 10 deny 2001:db8::/32 le 128",
		"ipv6 prefix-list CUSTOMERS6 seq 20 permit 2001:db8:1::/48 ge 48",
	}
	if strings.Join(v6, "\n") != strings.Join(wantV6, "\n") {
		t.Fatalf("ipv6 list:\n%s", strings.Join(v6, "\n"))
	}

	empty, err := RenderCLI(db, ObjectPrefixList, PlatformEOS, PrefixList{Name: "EMPTY", Family: "ipv4"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty permit set rendered %v", empty)
	}

	rm, err := RenderCLI(db, ObjectRouteMap, PlatformEOS, RouteMap{
		Name: "PEER-IN",
		Clauses: []RouteMapClause{
			{Seq: 10, Action: "permit", Family: "ipv4", MatchPrefixList: "CUSTOMERS"},
			{Seq: 20, Action: "deny", Family: "ipv6", MatchPrefixList: "CUSTOMERS6"},
			{Seq: 30, Action: "permit"},
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantRM := []string{
		"no route-map PEER-IN",
		"route-map PEER-IN permit 10",
		"match ip address prefix-list CUSTOMERS",
		"exit",
		"route-map PEER-IN deny 20",
		"match ipv6 address prefix-list CUSTOMERS6",
		"exit",
		"route-map PEER-IN permit 30",
		"exit",
	}
	if strings.Join(rm, "\n") != strings.Join(wantRM, "\n") {
		t.Fatalf("route-map:\n%s", strings.Join(rm, "\n"))
	}

	acl4, err := RenderCLI(db, ObjectEdgeACL, PlatformEOS, EdgeACL{
		Name:      "PNI-IN",
		Family:    "ipv4",
		Endpoint:  "192.0.2.1",
		Interface: "Ethernet1",
		Sources:   []ACLSource{{Source: "198.51.100.0/24"}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	wantACL := []string{
		"ip access-list PNI-IN",
		"permit ip 198.51.100.0/24 any",
		"permit ip host 192.0.2.1 any",
		"deny ip any any",
	}
	if strings.Join(acl4, "\n") != strings.Join(wantACL, "\n") {
		t.Fatalf("edge acl:\n%s", strings.Join(acl4, "\n"))
	}
	for _, line := range acl4 {
		if strings.Contains(line, "access-group") {
			t.Fatalf("shipped ACL binds the interface: %q", line)
		}
	}

	acl6, err := RenderCLI(db, ObjectEdgeACL, PlatformEOS, EdgeACL{
		Name:     "PNI-IN6",
		Family:   "ipv6",
		Endpoint: "2001:db8::1",
		Sources:  []ACLSource{{Source: "2001:db8:1::/48"}},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	wantACL6 := []string{
		"no ipv6 access-list PNI-IN6",
		"ipv6 access-list PNI-IN6",
		"permit ipv6 2001:db8:1::/48 any",
		"permit ipv6 host 2001:db8::1 any",
		"deny ipv6 any any",
	}
	if strings.Join(acl6, "\n") != strings.Join(wantACL6, "\n") {
		t.Fatalf("ipv6 acl:\n%s", strings.Join(acl6, "\n"))
	}

	plan := BGPPlan{
		ProcessASN: 65000,
		VRF:        "cust",
		Groups: []BGPGroup{{
			Name:            "PEER",
			RemoteAS:        65001,
			MD5:             "secret",
			MaxPrefix:       100,
			GTSM:            true,
			BFD:             true,
			GracefulRestart: true,
		}},
		Neighbors: []BGPNeighbor{{
			ID:       "192.0.2.2",
			Group:    "PEER",
			RemoteAS: 65001,
		}},
	}
	bgp, err := RenderCLI(db, ObjectBGP, PlatformEOS, plan, false)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(bgp, "\n")
	wantBGP := []string{
		"router bgp 65000",
		"neighbor PEER peer group",
		"neighbor PEER remote-as 65001",
		"neighbor PEER password 0 secret",
		"neighbor PEER maximum-routes 100",
		"neighbor 192.0.2.2 peer group PEER",
		"neighbor 192.0.2.2 remote-as 65001",
		"exit",
	}
	if text != strings.Join(wantBGP, "\n") {
		t.Fatalf("bgp:\n%s", text)
	}
	for _, bad := range []string{"no neighbor", "no router bgp", "ttl", "bfd", "graceful-restart", "vrf"} {
		if strings.Contains(text, bad) {
			t.Fatalf("bgp contains %q:\n%s", bad, text)
		}
	}

	plan.DeletedNeighbors = []BGPDeleted{{ID: "192.0.2.9"}}
	deleted, err := RenderCLI(db, ObjectBGP, PlatformEOS, plan, true)
	if err != nil {
		t.Fatal(err)
	}
	delText := strings.Join(deleted, "\n")
	if !strings.Contains(delText, "router bgp 65000\nno neighbor 192.0.2.9\nneighbor PEER peer group") {
		t.Fatalf("delete plan:\n%s", delText)
	}
	if strings.Contains(delText, "no router bgp") {
		t.Fatalf("delete removed the process:\n%s", delText)
	}
}
