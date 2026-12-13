package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ListItem is a compact dashboard library row.
type ListItem struct {
	ID              uint   `json:"id"`
	Name            string `json:"name"`
	Slug            string `json:"slug"`
	OwnerUserID     uint   `json:"owner_user_id"`
	CurrentRevision int    `json:"current_revision"`
	Kind            string `json:"kind"`
}

// DTO is the full dashboard response including the current document.
type DTO struct {
	ID              uint     `json:"id"`
	Name            string   `json:"name"`
	Slug            string   `json:"slug"`
	OwnerUserID     uint     `json:"owner_user_id"`
	CurrentRevision int      `json:"current_revision"`
	Kind            string   `json:"kind"`
	Document        Document `json:"document"`
}

// CreateInput creates a new custom dashboard with revision 1.
type CreateInput struct {
	Name     string   `json:"name"`
	Slug     string   `json:"slug"`
	Kind     string   `json:"kind"`
	Document Document `json:"document"`
}

// SaveInput updates a dashboard with optimistic concurrency on CurrentRevision.
type SaveInput struct {
	Revision int      `json:"revision"`
	Name     string   `json:"name"`
	Slug     string   `json:"slug"`
	Document Document `json:"document"`
}

// Error is an HTTP-mappable dashboard error.
type Error struct {
	Status  int
	Reason  string
	Message string
}

func (e *Error) Error() string { return e.Message }

func errf(status int, reason, msg string) *Error {
	return &Error{Status: status, Reason: reason, Message: msg}
}

// List returns all dashboards (custom + any stored builtins).
func List(db *gorm.DB) ([]ListItem, error) {
	var rows []models.MonitorDashboard
	if err := db.Order("kind ASC, name ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ListItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, ListItem{
			ID: r.ID, Name: r.Name, Slug: r.Slug,
			OwnerUserID: r.OwnerUserID, CurrentRevision: r.CurrentRevision, Kind: r.Kind,
		})
	}
	return out, nil
}

// Get loads a dashboard by id.
func Get(db *gorm.DB, id uint) (*DTO, error) {
	var def models.MonitorDashboard
	if err := db.Take(&def, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errf(http.StatusNotFound, "not_found", "dashboard not found")
		}
		return nil, err
	}
	doc, err := loadDocument(db, def.ID, def.CurrentRevision)
	if err != nil {
		return nil, err
	}
	return &DTO{
		ID: def.ID, Name: def.Name, Slug: def.Slug, OwnerUserID: def.OwnerUserID,
		CurrentRevision: def.CurrentRevision, Kind: def.Kind, Document: *doc,
	}, nil
}

// Create inserts a new dashboard + revision 1.
func Create(db *gorm.DB, authorUserID uint, in CreateInput) (*DTO, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errf(http.StatusBadRequest, "invalid", "name is required")
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = models.DashboardKindCustom
	}
	doc := in.Document
	if doc.SchemaVersion == 0 && len(doc.Panels) == 0 && doc.Title == "" {
		doc = EmptyDocument(name)
	}
	if err := normalizeDocument(&doc, name); err != nil {
		return nil, errf(http.StatusBadRequest, "invalid", err.Error())
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	slug := strings.TrimSpace(in.Slug)

	var def models.MonitorDashboard
	err = db.Transaction(func(tx *gorm.DB) error {
		def = models.MonitorDashboard{
			Name: name, Slug: slug, OwnerUserID: authorUserID,
			CurrentRevision: 1, Kind: kind,
		}
		if err := tx.Create(&def).Error; err != nil {
			return err
		}
		rev := models.MonitorDashboardRevision{
			DashboardID: def.ID, Revision: 1, AuthorUserID: authorUserID,
			DocumentSchemaVersion: doc.SchemaVersion, Document: string(body),
		}
		return tx.Create(&rev).Error
	})
	if err != nil {
		return nil, err
	}
	return Get(db, def.ID)
}

// Save writes a new revision with optimistic concurrency.
func Save(db *gorm.DB, id uint, authorUserID uint, in SaveInput) (*DTO, error) {
	var def models.MonitorDashboard
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Take(&def, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errf(http.StatusNotFound, "not_found", "dashboard not found")
			}
			return err
		}
		if in.Revision != 0 && def.CurrentRevision != in.Revision {
			return errf(http.StatusConflict, "stale_version", "dashboard was changed by another editor")
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = def.Name
		}
		doc := in.Document
		if err := normalizeDocument(&doc, name); err != nil {
			return errf(http.StatusBadRequest, "invalid", err.Error())
		}
		doc.Title = name
		body, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		next := def.CurrentRevision + 1
		rev := models.MonitorDashboardRevision{
			DashboardID: def.ID, Revision: next, AuthorUserID: authorUserID,
			DocumentSchemaVersion: doc.SchemaVersion, Document: string(body),
		}
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		def.Name = name
		def.CurrentRevision = next
		if s := strings.TrimSpace(in.Slug); s != "" {
			def.Slug = s
		}
		return tx.Save(&def).Error
	})
	if err != nil {
		return nil, err
	}
	return Get(db, id)
}

func loadDocument(db *gorm.DB, dashboardID uint, revision int) (*Document, error) {
	var rev models.MonitorDashboardRevision
	err := db.Where("dashboard_id = ? AND revision = ?", dashboardID, revision).Take(&rev).Error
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
		return nil, errf(http.StatusInternalServerError, "invalid", "stored document is invalid")
	}
	if doc.Variables == nil {
		doc.Variables = []Variable{}
	}
	if doc.Panels == nil {
		doc.Panels = []Panel{}
	}
	return &doc, nil
}

// BuiltinForResource returns an ephemeral built-in document (not persisted).
func BuiltinForResource(kind string, id uint) (*DTO, error) {
	if id == 0 {
		return nil, errf(http.StatusBadRequest, "invalid", "id is required")
	}
	var doc Document
	switch kind {
	case "device":
		doc = BuiltinDeviceDocument(id)
	case "interface":
		doc = BuiltinInterfaceDocument(id)
	case "service":
		doc = BuiltinServiceDocument(id)
	default:
		return nil, errf(http.StatusBadRequest, "invalid", fmt.Sprintf("unknown resource kind %q", kind))
	}
	return &DTO{
		ID: 0, Name: doc.Title, Slug: "", Kind: kind,
		CurrentRevision: 1, Document: doc,
	}, nil
}
