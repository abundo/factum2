package maps

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ListItem is a compact row for the map library.
type ListItem struct {
	ID              uint   `json:"id"`
	Name            string `json:"name"`
	OwnerUserID     uint   `json:"owner_user_id"`
	CurrentRevision int    `json:"current_revision"`
	Mode            string `json:"mode"`
}

// MapDTO is the full map response including the current document.
type MapDTO struct {
	ID              uint     `json:"id"`
	Name            string   `json:"name"`
	OwnerUserID     uint     `json:"owner_user_id"`
	CurrentRevision int      `json:"current_revision"`
	Mode            string   `json:"mode"`
	Document        Document `json:"document"`
}

// CreateInput creates a new map with revision 1.
type CreateInput struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
}

// SaveInput updates a map with optimistic concurrency on CurrentRevision.
// Layout edits never mutate inventory cables or devices.
type SaveInput struct {
	Revision int      `json:"revision"`
	Name     string   `json:"name"`
	Document Document `json:"document"`
}

func List(db *gorm.DB) ([]ListItem, error) {
	var rows []models.MapDefinition
	if err := db.Order("name ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ListItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, ListItem{
			ID:              r.ID,
			Name:            r.Name,
			OwnerUserID:     r.OwnerUserID,
			CurrentRevision: r.CurrentRevision,
			Mode:            r.Mode,
		})
	}
	return out, nil
}

func Get(db *gorm.DB, id uint) (*MapDTO, error) {
	var def models.MapDefinition
	if err := db.Take(&def, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errf(http.StatusNotFound, ReasonNotFound, "map not found")
		}
		return nil, err
	}
	doc, err := loadDocument(db, def.ID, def.CurrentRevision)
	if err != nil {
		return nil, err
	}
	return &MapDTO{
		ID:              def.ID,
		Name:            def.Name,
		OwnerUserID:     def.OwnerUserID,
		CurrentRevision: def.CurrentRevision,
		Mode:            def.Mode,
		Document:        *doc,
	}, nil
}

func Create(db *gorm.DB, authorUserID uint, in CreateInput) (*MapDTO, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errf(http.StatusBadRequest, ReasonInvalid, "name is required")
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "weathermap"
	}
	doc := EmptyDocument(name)
	if err := normalizeDocument(&doc, name); err != nil {
		return nil, err
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}

	var def models.MapDefinition
	err = db.Transaction(func(tx *gorm.DB) error {
		def = models.MapDefinition{
			Name:            name,
			OwnerUserID:     authorUserID,
			CurrentRevision: 1,
			Mode:            mode,
		}
		if err := tx.Create(&def).Error; err != nil {
			return err
		}
		rev := models.MapRevision{
			MapID:                 def.ID,
			Revision:              1,
			AuthorUserID:          authorUserID,
			DocumentSchemaVersion: doc.SchemaVersion,
			Document:              string(body),
		}
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		return replaceBindings(tx, def.ID, 1, doc)
	})
	if err != nil {
		return nil, err
	}
	return Get(db, def.ID)
}

func Save(db *gorm.DB, id uint, authorUserID uint, in SaveInput) (*MapDTO, error) {
	var def models.MapDefinition
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Take(&def, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errf(http.StatusNotFound, ReasonNotFound, "map not found")
			}
			return err
		}
		if in.Revision != 0 && def.CurrentRevision != in.Revision {
			return errf(http.StatusConflict, ReasonStaleVersion, "map was changed by another editor")
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = def.Name
		}
		doc := in.Document
		if err := normalizeDocument(&doc, name); err != nil {
			return err
		}
		doc.Name = name
		body, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		next := def.CurrentRevision + 1
		rev := models.MapRevision{
			MapID:                 def.ID,
			Revision:              next,
			AuthorUserID:          authorUserID,
			DocumentSchemaVersion: doc.SchemaVersion,
			Document:              string(body),
		}
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		if err := replaceBindings(tx, def.ID, next, doc); err != nil {
			return err
		}
		def.Name = name
		def.CurrentRevision = next
		return tx.Save(&def).Error
	})
	if err != nil {
		return nil, err
	}
	return Get(db, id)
}

func loadDocument(db *gorm.DB, mapID uint, revision int) (*Document, error) {
	var rev models.MapRevision
	err := db.Where("map_id = ? AND revision = ?", mapID, revision).Take(&rev).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		doc := EmptyDocument("")
		return &doc, nil
	}
	if err != nil {
		return nil, err
	}
	var doc Document
	if strings.TrimSpace(rev.Document) == "" {
		doc = EmptyDocument("")
		return &doc, nil
	}
	if err := json.Unmarshal([]byte(rev.Document), &doc); err != nil {
		return nil, errf(http.StatusInternalServerError, ReasonInvalid, "stored document is invalid")
	}
	if doc.Nodes == nil {
		doc.Nodes = []Node{}
	}
	if doc.Edges == nil {
		doc.Edges = []Edge{}
	}
	return &doc, nil
}

func replaceBindings(tx *gorm.DB, mapID uint, revision int, doc Document) error {
	// Keep prior revisions' binding rows for history; only write the new revision.
	rows := extractBindings(mapID, revision, doc)
	for _, r := range rows {
		b := models.MapBinding{
			MapID:          r.MapID,
			Revision:       r.Revision,
			VisualObjectID: r.VisualObjectID,
			ResourceKind:   r.ResourceKind,
			ResourceID:     r.ResourceID,
			MetricKey:      r.MetricKey,
			Direction:      r.Direction,
		}
		if err := tx.Create(&b).Error; err != nil {
			return err
		}
	}
	return nil
}
