package peering

import (
	"testing"

	"github.com/abundo/factum2/models"
)

func TestListChangesPushCounts(t *testing.T) {
	db := newTestDB(t)
	list, err := CreatePrefixList(db, PrefixListInput{Name: "CHGPUSH", Family: "ipv4", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	pending := models.PeeringListChange{ListID: list.ID, State: "pending", NotifyStatus: "skipped"}
	if err := db.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	accepted := models.PeeringListChange{ListID: list.ID, State: "accepted", NotifyStatus: "sent"}
	if err := db.Create(&accepted).Error; err != nil {
		t.Fatal(err)
	}
	first := models.Device{Name: "edge-chg-a", Platform: "eos"}
	second := models.Device{Name: "edge-chg-b", Platform: "eos"}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	rows := []models.PeeringDevicePush{
		{DeviceID: first.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, ChangeID: &accepted.ID, State: "pushed"},
		{DeviceID: second.ID, ObjectKind: KindPrefixList, ObjectID: list.ID, ChangeID: &accepted.ID, State: "failed"},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := ListChanges(db, &list.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("changes = %d", len(got))
	}
	byState := map[string]ChangeView{}
	for _, row := range got {
		byState[row.State] = row
	}
	if byState["pending"].Pushed != 0 || byState["pending"].Devices != 0 || byState["pending"].NotifyStatus != "skipped" {
		t.Fatalf("pending = %+v", byState["pending"])
	}
	if byState["accepted"].Pushed != 1 || byState["accepted"].Devices != 2 {
		t.Fatalf("accepted = %+v", byState["accepted"])
	}
}
