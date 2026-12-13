package alert

import (
	"context"
	"fmt"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ListIncidentsFilter narrows GET /api/monitoring/incidents.
type ListIncidentsFilter struct {
	Status       string
	ResourceKind string
	ResourceID   uint
	Fingerprint  string
	Limit        int
}

// ListIncidents returns incidents newest-first.
func ListIncidents(ctx context.Context, db *gorm.DB, f ListIncidentsFilter) ([]models.MonitorIncident, error) {
	q := db.WithContext(ctx).Model(&models.MonitorIncident{})
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.ResourceKind != "" {
		q = q.Where("resource_kind = ?", f.ResourceKind)
	}
	if f.ResourceID != 0 {
		q = q.Where("resource_id = ?", f.ResourceID)
	}
	if f.Fingerprint != "" {
		q = q.Where("fingerprint = ?", f.Fingerprint)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	var rows []models.MonitorIncident
	if err := q.Order("opened_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("alert: list incidents: %w", err)
	}
	if rows == nil {
		rows = []models.MonitorIncident{}
	}
	return rows, nil
}

// ListIncidentEvents returns lifecycle events for one incident.
func ListIncidentEvents(ctx context.Context, db *gorm.DB, incidentID uint) ([]models.MonitorIncidentEvent, error) {
	var rows []models.MonitorIncidentEvent
	if err := db.WithContext(ctx).
		Where("incident_id = ?", incidentID).
		Order("event_time ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.MonitorIncidentEvent{}
	}
	return rows, nil
}

// ListSilences returns silence rows newest-first.
func ListSilences(ctx context.Context, db *gorm.DB, limit int) ([]models.MonitorSilence, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows []models.MonitorSilence
	if err := db.WithContext(ctx).Model(&models.MonitorSilence{}).
		Order("starts_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.MonitorSilence{}
	}
	return rows, nil
}

// ListOutbox returns pending/dead outbox rows for operator visibility.
func ListOutbox(ctx context.Context, db *gorm.DB, status string, limit int) ([]models.MonitorOutbox, error) {
	q := db.WithContext(ctx).Model(&models.MonitorOutbox{})
	if s := strings.TrimSpace(status); s != "" {
		q = q.Where("status = ?", s)
	}
	if limit <= 0 {
		limit = 100
	}
	var rows []models.MonitorOutbox
	if err := q.Order("available_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.MonitorOutbox{}
	}
	return rows, nil
}
