package peering

import (
	"strings"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestPlanPrefixListWithdrawRemoveOnly(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-wd", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	list, err := CreatePrefixList(db, PrefixListInput{Name: "WDRAW", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceEntries(db, list.ID, []EntryInput{{Prefix: "198.51.100.0/24", Seq: 10}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: device.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, State: "pushed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: device.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, State: "pending", ChangeID: u64(1),
	}).Error; err != nil {
		t.Fatal(err)
	}
	plans, err := PlanPrefixListWithdraw(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].DeviceID != device.ID {
		t.Fatalf("plans = %+v", plans)
	}
	got := strings.Join(plans[0].Commands, "\n")
	if got != "no ip prefix-list WDRAW" {
		t.Fatalf("commands = %q", got)
	}
	if strings.Contains(got, "198.51.100") || strings.Contains(got, "permit") {
		t.Fatalf("add blob in withdraw: %q", got)
	}
}

func TestPlanPrefixListWithdrawIPv6(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-wd6", Platform: "eos"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	list, err := CreatePrefixList(db, PrefixListInput{Name: "WDRAW6", Family: "ipv6", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: device.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, State: "failed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	plans, err := PlanPrefixListWithdraw(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || strings.Join(plans[0].Commands, "\n") != "no ipv6 prefix-list WDRAW6" {
		t.Fatalf("plans = %+v", plans)
	}
}

func TestPlanPrefixListWithdrawReferencedDoesNotRender(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{Name: "WDRAWREF", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	rm, err := CreateRouteMap(db, RouteMapInput{Name: "WDRAWMAP", Family: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringRouteMapClause{
		RouteMapID: rm.ID, Seq: 10, Action: "permit", MatchPrefixListID: &list.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := PlanPrefixListWithdraw(db, list.ID); err == nil || err.Error() != "object is still referenced" {
		t.Fatalf("referenced = %v", err)
	}
}

func TestPlanPrefixListWithdrawMissingPlatform(t *testing.T) {
	db := newTestDB(t)
	device := models.Device{Name: "edge-wd-vrp", Platform: "vrp"}
	if err := db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	list, err := CreatePrefixList(db, PrefixListInput{Name: "WDRAWVRP", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.PeeringDevicePush{
		DeviceID: device.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, State: "pushed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := PlanPrefixListWithdraw(db, list.ID); err == nil || err.Error() != "no CLI object for peering-prefix-list/vrp" {
		t.Fatalf("vrp = %v", err)
	}
}

func TestPlanPrefixListWithdrawNoRows(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{Name: "WDRAWNONE", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	plans, err := PlanPrefixListWithdraw(db, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 0 {
		t.Fatalf("plans = %+v", plans)
	}
}

func u64(n uint) *uint { return &n }
