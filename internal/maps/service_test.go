package maps

import (
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var testDBSeq atomic.Uint64

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// Unique DSN per open: file::memory:?cache=shared is process-wide and
	// would let Create/List tests see each other's map rows (including -count=N).
	dsn := fmt.Sprintf("file:maps-%s-%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := util.MigrateDatabase(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCreateGetSaveAndConflict(t *testing.T) {
	db := newTestDB(t)

	created, err := Create(db, 7, CreateInput{Name: " Backbone "})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Name != "Backbone" || created.CurrentRevision != 1 {
		t.Fatalf("created %+v", created)
	}
	if created.Document.SchemaVersion != CurrentDocumentSchemaVersion {
		t.Fatalf("schema %d", created.Document.SchemaVersion)
	}
	if len(created.Document.Nodes) != 0 || len(created.Document.Edges) != 0 {
		t.Fatalf("empty doc expected %+v", created.Document)
	}

	got, err := Get(db, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentRevision != 1 || got.Name != "Backbone" {
		t.Fatalf("get %+v", got)
	}

	doc := EmptyDocument("Backbone")
	doc.Nodes = []Node{
		{
			ID:       "n1",
			Kind:     "device",
			Resource: &Resource{Kind: "device", ID: 11},
			Position: Position{X: 10, Y: 20},
			Data:     NodeData{DeviceID: 11, DeviceName: "r1"},
		},
		{
			ID:       "n2",
			Kind:     "device",
			Resource: &Resource{Kind: "device", ID: 12},
			Position: Position{X: 200, Y: 20},
			Data:     NodeData{DeviceID: 12, DeviceName: "r2"},
		},
	}
	doc.Edges = []Edge{{
		ID:     "e1",
		Source: "n1",
		Target: "n2",
		Kind:   "bidirectional-link",
		Bindings: &EdgeBindSet{
			SourceToTarget: &MetricBinding{ResourceID: 101, Metric: "interface_tx_bps"},
			TargetToSource: &MetricBinding{ResourceID: 102, Metric: "interface_rx_bps"},
		},
	}}

	cableBefore := models.Connection{DeviceAID: 11, InterfaceAID: 101, DeviceBID: 12, InterfaceBID: 102}
	if err := db.Create(&cableBefore).Error; err != nil {
		t.Fatal(err)
	}
	var cableCount int64
	if err := db.Model(&models.Connection{}).Count(&cableCount).Error; err != nil {
		t.Fatal(err)
	}

	saved, err := Save(db, created.ID, 7, SaveInput{Revision: 1, Name: "Backbone", Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	if saved.CurrentRevision != 2 {
		t.Fatalf("revision = %d", saved.CurrentRevision)
	}
	if len(saved.Document.Nodes) != 2 || len(saved.Document.Edges) != 1 {
		t.Fatalf("document %+v", saved.Document)
	}

	var bindings []models.MapBinding
	if err := db.Where("map_id = ? AND revision = ?", created.ID, 2).Find(&bindings).Error; err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 4 { // 2 nodes + 2 edge directions
		t.Fatalf("bindings = %d %+v", len(bindings), bindings)
	}

	var cableCountAfter int64
	if err := db.Model(&models.Connection{}).Count(&cableCountAfter).Error; err != nil {
		t.Fatal(err)
	}
	if cableCountAfter != cableCount {
		t.Fatalf("layout save mutated cables: before=%d after=%d", cableCount, cableCountAfter)
	}
	var cable models.Connection
	if err := db.Take(&cable, cableBefore.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cable.DeviceAID != 11 || cable.InterfaceAID != 101 {
		t.Fatalf("cable mutated %+v", cable)
	}

	_, err = Save(db, created.ID, 8, SaveInput{Revision: 1, Document: doc})
	if err == nil || !Is(err, ReasonStaleVersion) {
		t.Fatalf("expected stale_version, got %v", err)
	}
	if StatusOf(err) != 409 {
		t.Fatalf("status = %d", StatusOf(err))
	}

	reloaded, err := Get(db, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.CurrentRevision != 2 || len(reloaded.Document.Nodes) != 2 {
		t.Fatalf("reload %+v", reloaded)
	}
}

func TestViewerStyleListDoesNotRequireOwner(t *testing.T) {
	db := newTestDB(t)
	if _, err := Create(db, 1, CreateInput{Name: "A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(db, 2, CreateInput{Name: "B"}); err != nil {
		t.Fatal(err)
	}
	rows, err := List(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("list = %d", len(rows))
	}
}

func TestSaveShapeNodes(t *testing.T) {
	db := newTestDB(t)
	created, err := Create(db, 3, CreateInput{Name: "Groups"})
	if err != nil {
		t.Fatal(err)
	}
	opacity := 0.3
	doc := EmptyDocument("Groups")
	doc.Nodes = []Node{
		{
			ID:       "shape-1",
			Kind:     "shape",
			Position: Position{X: 5, Y: 5},
			Label:    "Core",
			Data: NodeData{
				Shape:       "rounded",
				Width:       320,
				Height:      200,
				FillColor:   "#38bdf8",
				FillOpacity: &opacity,
				StrokeColor: "#0284c7",
			},
		},
		{
			ID:       "shape-2",
			Kind:     "shape",
			Position: Position{X: 40, Y: 40},
			Data:     NodeData{Shape: "circle", Width: 120, Height: 100},
		},
		{
			ID:       "n1",
			Kind:     "device",
			Resource: &Resource{Kind: "device", ID: 9},
			Position: Position{X: 80, Y: 80},
			Data:     NodeData{DeviceID: 9, DeviceName: "r1"},
		},
	}

	saved, err := Save(db, created.ID, 3, SaveInput{Revision: 1, Name: "Groups", Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Document.Nodes) != 3 {
		t.Fatalf("nodes = %d", len(saved.Document.Nodes))
	}
	var shape, circle, device *Node
	for i := range saved.Document.Nodes {
		n := &saved.Document.Nodes[i]
		switch n.ID {
		case "shape-1":
			shape = n
		case "shape-2":
			circle = n
		case "n1":
			device = n
		}
	}
	if shape == nil || shape.Kind != "shape" || shape.Data.Shape != "rounded" || shape.Resource != nil {
		t.Fatalf("shape-1 %+v", shape)
	}
	if shape.Data.FillOpacity == nil || *shape.Data.FillOpacity != 0.3 {
		t.Fatalf("opacity %+v", shape.Data.FillOpacity)
	}
	if circle == nil || circle.Data.Shape != "circle" || circle.Data.Width != circle.Data.Height {
		t.Fatalf("circle forced square size %+v", circle)
	}
	if device == nil || device.Kind != "device" {
		t.Fatalf("device %+v", device)
	}

	var bindings []models.MapBinding
	if err := db.Where("map_id = ? AND revision = ?", created.ID, saved.CurrentRevision).Find(&bindings).Error; err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].VisualObjectID != "n1" {
		t.Fatalf("bindings should be device-only: %+v", bindings)
	}

	bad := EmptyDocument("Groups")
	bad.Nodes = []Node{
		{ID: "shape-1", Kind: "shape", Position: Position{}, Data: NodeData{Shape: "rectangle", Width: 100, Height: 100}},
		{ID: "n1", Kind: "device", Resource: &Resource{Kind: "device", ID: 1}, Position: Position{X: 1}, Data: NodeData{DeviceID: 1}},
	}
	bad.Edges = []Edge{{ID: "e1", Source: "shape-1", Target: "n1", Kind: "bidirectional-link"}}
	_, err = Save(db, created.ID, 3, SaveInput{Revision: saved.CurrentRevision, Document: bad})
	if err == nil || !Is(err, ReasonInvalid) {
		t.Fatalf("expected invalid edge to shape, got %v", err)
	}
}

func TestSaveNodeParentID(t *testing.T) {
	db := newTestDB(t)
	created, err := Create(db, 3, CreateInput{Name: "City groups"})
	if err != nil {
		t.Fatal(err)
	}
	doc := EmptyDocument("City groups")
	doc.Nodes = []Node{
		{
			ID:       "city",
			Kind:     "shape",
			Position: Position{X: 10, Y: 20},
			Label:    "Stockholm",
			Data:     NodeData{Shape: "rectangle", Width: 400, Height: 300},
		},
		{
			ID:       "n1",
			Kind:     "device",
			ParentID: "city",
			Resource: &Resource{Kind: "device", ID: 1},
			Position: Position{X: 40, Y: 50},
			Data:     NodeData{DeviceID: 1, DeviceName: "r1"},
		},
	}
	saved, err := Save(db, created.ID, 3, SaveInput{Revision: 1, Name: "City groups", Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	var child *Node
	for i := range saved.Document.Nodes {
		if saved.Document.Nodes[i].ID == "n1" {
			child = &saved.Document.Nodes[i]
			break
		}
	}
	if child == nil || child.ParentID != "city" {
		t.Fatalf("expected parentId=city, got %+v", child)
	}

	cycle := EmptyDocument("City groups")
	cycle.Nodes = []Node{
		{ID: "a", Kind: "shape", ParentID: "b", Position: Position{}, Data: NodeData{Shape: "rectangle", Width: 100, Height: 100}},
		{ID: "b", Kind: "shape", ParentID: "a", Position: Position{}, Data: NodeData{Shape: "rectangle", Width: 100, Height: 100}},
	}
	_, err = Save(db, created.ID, 3, SaveInput{Revision: saved.CurrentRevision, Document: cycle})
	if err == nil || !Is(err, ReasonInvalid) {
		t.Fatalf("expected cycle rejected, got %v", err)
	}

	badParent := EmptyDocument("City groups")
	badParent.Nodes = []Node{
		{ID: "n1", Kind: "device", Resource: &Resource{Kind: "device", ID: 1}, Position: Position{}, Data: NodeData{DeviceID: 1}},
		{ID: "n2", Kind: "device", ParentID: "n1", Resource: &Resource{Kind: "device", ID: 2}, Position: Position{}, Data: NodeData{DeviceID: 2}},
	}
	_, err = Save(db, created.ID, 3, SaveInput{Revision: saved.CurrentRevision, Document: badParent})
	if err == nil || !Is(err, ReasonInvalid) {
		t.Fatalf("expected non-shape parent rejected, got %v", err)
	}
}
