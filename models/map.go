package models

import "gorm.io/gorm"

// MapDefinition is the shared weathermap head. CurrentRevision points at the
// latest immutable MapRevision. Layout edits never mutate inventory.
type MapDefinition struct {
	FactumModel
	Name            string `json:"name" gorm:"type:varchar(255);not null;index"`
	OwnerUserID     uint   `json:"owner_user_id" gorm:"not null;default:0;index"`
	CurrentRevision int    `json:"current_revision" gorm:"not null;default:1"`
	Mode            string `json:"mode" gorm:"type:varchar(32);not null;default:weathermap"`
}

func (m *MapDefinition) BeforeCreate(tx *gorm.DB) error {
	if m.CurrentRevision == 0 {
		m.CurrentRevision = 1
	}
	if m.Mode == "" {
		m.Mode = "weathermap"
	}
	return nil
}

// MapRevision is an immutable schemaVersioned layout document for a map.
// Live metrics must never be stored in Document.
type MapRevision struct {
	FactumModel
	MapID                 uint   `json:"map_id" gorm:"uniqueIndex:idx_map_revisions_map_revision;not null;index"`
	Revision              int    `json:"revision" gorm:"uniqueIndex:idx_map_revisions_map_revision;not null"`
	AuthorUserID          uint   `json:"author_user_id" gorm:"not null;default:0"`
	DocumentSchemaVersion int    `json:"document_schema_version" gorm:"not null;default:1"`
	Document              string `json:"document" gorm:"type:jsonb;not null;default:'{}'"`
}

func (r *MapRevision) BeforeCreate(tx *gorm.DB) error {
	if r.DocumentSchemaVersion == 0 {
		r.DocumentSchemaVersion = 1
	}
	if r.Document == "" {
		r.Document = "{}"
	}
	return nil
}

// MapBinding extracts a resource/metric binding from a map revision for
// dependency lookup. Rows are rewritten on each successful save.
type MapBinding struct {
	FactumModel
	MapID          uint   `json:"map_id" gorm:"index:idx_map_bindings_map_revision;not null"`
	Revision       int    `json:"revision" gorm:"index:idx_map_bindings_map_revision;not null"`
	VisualObjectID string `json:"visual_object_id" gorm:"type:varchar(128);not null"`
	ResourceKind   string `json:"resource_kind" gorm:"type:varchar(64);not null;index:idx_map_bindings_resource"`
	ResourceID     uint   `json:"resource_id" gorm:"not null;index:idx_map_bindings_resource"`
	MetricKey      string `json:"metric_key" gorm:"type:varchar(128);not null;default:''"`
	Direction      string `json:"direction" gorm:"type:varchar(32);not null;default:''"`
}
