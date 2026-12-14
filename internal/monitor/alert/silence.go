package alert

import (
	"context"
	"fmt"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// NotificationEligible reports whether a PROBLEM/RECOVERY/ACK may leave the
// outbox. Silences and overlapping MaintenanceWindow rows suppress notifications
// only — raw check history is unchanged.
func NotificationEligible(ctx context.Context, db *gorm.DB, inc models.MonitorIncident, now time.Time) (bool, string) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	silenced, why, err := IsSilenced(ctx, db, inc, now)
	if err != nil {
		return false, "silence check error: " + err.Error()
	}
	if silenced {
		return false, why
	}
	maint, why, err := UnderMaintenance(ctx, db, inc.ResourceKind, inc.ResourceID, now)
	if err != nil {
		return false, "maintenance check error: " + err.Error()
	}
	if maint {
		return false, why
	}
	dep, why, err := ParentSuppressing(ctx, db, inc.ResourceKind, inc.ResourceID, now)
	if err != nil {
		return false, "dependency check error: " + err.Error()
	}
	if dep {
		return false, why
	}
	return true, ""
}

// IsSilenced checks monitor_silences for overlapping scopes.
func IsSilenced(ctx context.Context, db *gorm.DB, inc models.MonitorIncident, now time.Time) (bool, string, error) {
	var rows []models.MonitorSilence
	if err := db.WithContext(ctx).
		Where("starts_at <= ? AND ends_at > ?", now, now).
		Find(&rows).Error; err != nil {
		return false, "", err
	}
	for _, s := range rows {
		switch s.ScopeKind {
		case models.SilenceScopeGlobal:
			return true, fmt.Sprintf("silenced by global silence %d: %s", s.ID, s.Reason), nil
		case models.SilenceScopeFingerprint:
			if s.Fingerprint != "" && s.Fingerprint == inc.Fingerprint {
				return true, fmt.Sprintf("silenced by fingerprint silence %d: %s", s.ID, s.Reason), nil
			}
		case models.SilenceScopeCheck:
			if s.CheckID != 0 && s.CheckID == inc.CheckID {
				return true, fmt.Sprintf("silenced by check silence %d: %s", s.ID, s.Reason), nil
			}
		case models.SilenceScopeResource, "":
			if s.ResourceKind == inc.ResourceKind && s.ResourceID == inc.ResourceID {
				return true, fmt.Sprintf("silenced by resource silence %d: %s", s.ID, s.Reason), nil
			}
		}
	}
	return false, "", nil
}

// UnderMaintenance returns true when an active MaintenanceWindow covers the resource.
func UnderMaintenance(ctx context.Context, db *gorm.DB, resourceKind string, resourceID uint, now time.Time) (bool, string, error) {
	if resourceID == 0 {
		return false, "", nil
	}
	// Match denormalized window row or any MaintenanceResource attachment.
	var n int64
	q := db.WithContext(ctx).Model(&models.MaintenanceWindow{}).
		Where("status IN ? AND starts_at <= ? AND (ends_at IS NULL OR ends_at = ? OR ends_at > ?)",
			[]string{models.MaintPlanned, models.MaintNotified, models.MaintInProgress}, now, time.Time{}, now)
	// ResourceType in optical maintenance uses short kinds ("device", …).
	sub := db.WithContext(ctx).Model(&models.MaintenanceResource{}).
		Select("1").
		Where("maintenance_resources.window_id = maintenance_windows.id AND resource_type = ? AND resource_id = ?", resourceKind, resourceID)
	if err := q.Where(
		"(resource_type = ? AND resource_id = ?) OR EXISTS (?)",
		resourceKind, resourceID, sub,
	).Count(&n).Error; err != nil {
		return false, "", err
	}
	if n > 0 {
		return true, fmt.Sprintf("suppressed by MaintenanceWindow covering %s/%d", resourceKind, resourceID), nil
	}
	return false, "", nil
}

// ParentSuppressing is true when a configured parent dependency has an open
// critical/warning incident.
func ParentSuppressing(ctx context.Context, db *gorm.DB, childKind string, childID uint, now time.Time) (bool, string, error) {
	var deps []models.MonitorDependency
	if err := db.WithContext(ctx).
		Where("child_kind = ? AND child_id = ?", childKind, childID).
		Find(&deps).Error; err != nil {
		return false, "", err
	}
	for _, d := range deps {
		var n int64
		if err := db.WithContext(ctx).Model(&models.MonitorIncident{}).
			Where("resource_kind = ? AND resource_id = ? AND status IN ? AND severity IN ?",
				d.ParentKind, d.ParentID,
				[]string{models.IncidentOpen, models.IncidentAcked},
				[]string{"critical", "warning"},
			).Count(&n).Error; err != nil {
			return false, "", err
		}
		if n > 0 {
			return true, fmt.Sprintf("suppressed by parent %s/%d dependency", d.ParentKind, d.ParentID), nil
		}
	}
	return false, "", nil
}

// CreateSilence inserts a monitor_silences row.
func CreateSilence(ctx context.Context, db *gorm.DB, s *models.MonitorSilence) error {
	if s.StartsAt.IsZero() || s.EndsAt.IsZero() || !s.EndsAt.After(s.StartsAt) {
		return fmt.Errorf("silence requires starts_at < ends_at")
	}
	if s.ScopeKind == "" {
		s.ScopeKind = models.SilenceScopeResource
	}
	switch s.ScopeKind {
	case models.SilenceScopeResource:
		if s.ResourceKind == "" || s.ResourceID == 0 {
			return fmt.Errorf("resource silence requires resource_kind and resource_id")
		}
	case models.SilenceScopeCheck:
		if s.CheckID == 0 {
			return fmt.Errorf("check silence requires check_id")
		}
	case models.SilenceScopeFingerprint:
		if s.Fingerprint == "" {
			return fmt.Errorf("fingerprint silence requires fingerprint")
		}
	case models.SilenceScopeGlobal:
		// ok
	default:
		return fmt.Errorf("unknown silence scope_kind %q", s.ScopeKind)
	}
	return db.WithContext(ctx).Create(s).Error
}
