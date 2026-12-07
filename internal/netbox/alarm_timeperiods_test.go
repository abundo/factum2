package netbox

import (
	"errors"
	"testing"

	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
)

type fakeAlarmTimeperiods struct {
	choices []netboxtool.NamedChoice
	err     error
}

func (f fakeAlarmTimeperiods) GetAlarmTimeperiodChoices() ([]netboxtool.NamedChoice, error) {
	return f.choices, f.err
}

func TestUpsertAlarmTimeperiodsAdoptsFactumValue(t *testing.T) {
	db := newImportTestDB(t)
	local := models.AlarmTimeperiodChoice{Value: "sla0", Label: "old", Source: "factum", SortOrder: 9}
	if err := db.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	n, err := upsertAlarmTimeperiods(db, []netboxtool.NamedChoice{
		{Value: "sla2", Label: "SLA 2"},
		{Value: "sla0", Label: "SLA 0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("n = %d, want 2", n)
	}
	var row models.AlarmTimeperiodChoice
	if err := db.Where("value = ?", "sla0").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.ID != local.ID {
		t.Fatalf("id = %d, want adopted %d", row.ID, local.ID)
	}
	if row.Source != "netbox" || row.Label != "SLA 0" || row.SortOrder != 1 {
		t.Fatalf("row = %+v", row)
	}
}

func TestUpsertAlarmTimeperiodsKeepsLocalAndUsedNetbox(t *testing.T) {
	db := newImportTestDB(t)
	keepLocal := models.AlarmTimeperiodChoice{Value: "custom", Label: "Custom", Source: "factum"}
	goneUnused := models.AlarmTimeperiodChoice{Value: "gone", Label: "Gone", Source: "netbox"}
	goneUsed := models.AlarmTimeperiodChoice{Value: "still", Label: "Still", Source: "netbox"}
	if err := db.Create(&keepLocal).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&goneUnused).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&goneUsed).Error; err != nil {
		t.Fatal(err)
	}
	dev := models.Device{Name: "sw1", CfAlarmTimeperiod: "still"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := upsertAlarmTimeperiods(db, []netboxtool.NamedChoice{
		{Value: "sla2", Label: "SLA 2"},
	}); err != nil {
		t.Fatal(err)
	}

	var n int64
	db.Model(&models.AlarmTimeperiodChoice{}).Where("value = ?", "custom").Count(&n)
	if n != 1 {
		t.Fatal("local custom missing")
	}
	db.Model(&models.AlarmTimeperiodChoice{}).Where("value = ?", "gone").Count(&n)
	if n != 0 {
		t.Fatal("unused netbox choice still present")
	}
	db.Model(&models.AlarmTimeperiodChoice{}).Where("value = ?", "still").Count(&n)
	if n != 1 {
		t.Fatal("in-use netbox choice deleted")
	}
}

func TestSyncAlarmTimeperiodsEmptyOrErrorIsNoop(t *testing.T) {
	db := newImportTestDB(t)
	row := models.AlarmTimeperiodChoice{Value: "sla2", Label: "SLA 2", Source: "netbox"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := syncAlarmTimeperiods(db, fakeAlarmTimeperiods{err: errors.New("boom")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := syncAlarmTimeperiods(db, fakeAlarmTimeperiods{}, nil); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&models.AlarmTimeperiodChoice{}).Count(&n)
	if n != 1 {
		t.Fatalf("n = %d, want catalog unchanged", n)
	}
}
