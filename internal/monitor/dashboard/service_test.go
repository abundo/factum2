package dashboard

import (
	"testing"

	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := models.AutoMigrateAll(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDashboardLoadSave(t *testing.T) {
	db := testDB(t)
	created, err := Create(db, 1, CreateInput{
		Name: "Lab overview",
		Slug: "lab-overview",
		Document: Document{
			SchemaVersion: 1,
			Title:         "Lab overview",
			Panels: []Panel{{
				ID: "p1", Type: "timeseries", Title: "TX",
				Grid:  GridPos{X: 0, Y: 0, W: 12, H: 8},
				Query: PanelQuery{Source: "native", Metric: "interface_tx_bps", ResourceKind: "interface", ResourceID: 9},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.CurrentRevision != 1 {
		t.Fatalf("create: %+v", created)
	}
	if len(created.Document.Panels) != 1 || created.Document.Panels[0].ID != "p1" {
		t.Fatalf("panels: %+v", created.Document.Panels)
	}

	got, err := Get(db, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Lab overview" || got.Slug != "lab-overview" {
		t.Fatalf("get: %+v", got)
	}

	saved, err := Save(db, created.ID, 1, SaveInput{
		Revision: 1,
		Name:     "Lab overview v2",
		Document: Document{
			SchemaVersion: 1,
			Title:         "Lab overview v2",
			Panels: []Panel{
				{ID: "p1", Type: "area", Title: "TX", Grid: GridPos{W: 12, H: 8}, Query: PanelQuery{Source: "native", Metric: "interface_tx_bps", ResourceID: 9}},
				{ID: "p2", Type: "stat", Title: "Avail", Grid: GridPos{W: 6, H: 4}, Query: PanelQuery{Source: "hard_state", ResourceKind: "device", ResourceID: 1}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.CurrentRevision != 2 || len(saved.Document.Panels) != 2 {
		t.Fatalf("save: %+v", saved)
	}

	_, err = Save(db, created.ID, 1, SaveInput{
		Revision: 1, // stale
		Name:     "conflict",
		Document: EmptyDocument("conflict"),
	})
	var de *Error
	if err == nil || !asError(err, &de) || de.Status != 409 {
		t.Fatalf("want conflict, got %v", err)
	}

	list, err := List(db)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %#v", err, list)
	}
}

func asError(err error, target **Error) bool {
	if err == nil {
		return false
	}
	if e, ok := err.(*Error); ok {
		*target = e
		return true
	}
	return false
}

func TestBuiltinDocuments(t *testing.T) {
	for _, kind := range []string{"device", "interface", "service"} {
		dto, err := BuiltinForResource(kind, 3)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if len(dto.Document.Panels) == 0 {
			t.Fatalf("%s: empty panels", kind)
		}
	}
}

func TestNormalizeRejectsBadPanel(t *testing.T) {
	doc := EmptyDocument("x")
	doc.Panels = []Panel{{ID: "a", Type: "bogus", Grid: GridPos{W: 1, H: 1}}}
	if err := normalizeDocument(&doc, "x"); err == nil {
		t.Fatal("expected error")
	}
}
