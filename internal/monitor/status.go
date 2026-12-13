package monitor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/collector/active"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// CheckListItem is one check with all perspective states.
type CheckListItem struct {
	ID              uint              `json:"id"`
	TargetID        uint              `json:"target_id"`
	CheckType       string            `json:"check_type"`
	IntervalSeconds int               `json:"interval_seconds"`
	TimeoutSeconds  int               `json:"timeout_seconds"`
	Enabled         bool              `json:"enabled"`
	Config          string            `json:"config,omitempty"`
	ResourceKind    string            `json:"resource_kind"`
	ResourceID      uint              `json:"resource_id"`
	Address         string            `json:"address,omitempty"`
	Perspectives    []PerspectiveState `json:"perspectives"`
}

// PerspectiveState is one collector's view of a check.
type PerspectiveState struct {
	PerspectiveID string     `json:"perspective_id"`
	State         string     `json:"state"`
	HardState     string     `json:"hard_state"`
	LastObserved  *time.Time `json:"last_observed,omitempty"`
	Message       string     `json:"message,omitempty"`
	CollectorSeen *time.Time `json:"collector_last_seen,omitempty"`
}

// ResourceStatus is aggregated native + active check status for a resource.
type ResourceStatus struct {
	ResourceKind string             `json:"resource_kind"`
	ResourceID   uint               `json:"resource_id"`
	Checks       []CheckListItem    `json:"checks"`
	Summary      ResourceSummary    `json:"summary"`
}

// ResourceSummary rolls up worst non-stale state across perspectives.
type ResourceSummary struct {
	WorstState   string `json:"worst_state"`
	PerspectiveN int    `json:"perspective_count"`
	StaleN       int    `json:"stale_count"`
	Note         string `json:"note,omitempty"`
}

// ListChecksFilter narrows GET /api/monitoring/checks.
type ListChecksFilter struct {
	CheckType    string
	ResourceKind string
	ResourceID   uint
	ActiveOnly   bool
}

// ListChecks returns checks joined with per-perspective states.
func ListChecks(ctx context.Context, db *gorm.DB, f ListChecksFilter) ([]CheckListItem, error) {
	q := db.WithContext(ctx).Table("monitor_checks AS c").
		Select(`c.id, c.target_id, c.check_type, c.interval_seconds, c.timeout_seconds, c.enabled, c.config,
			t.resource_kind, t.resource_id, t.address`).
		Joins("JOIN monitor_targets t ON t.id = c.target_id")
	if f.CheckType != "" {
		q = q.Where("c.check_type = ?", f.CheckType)
	}
	if f.ActiveOnly {
		q = q.Where("c.check_type IN ?", active.ActiveTypes)
	}
	if f.ResourceKind != "" {
		q = q.Where("t.resource_kind = ?", f.ResourceKind)
	}
	if f.ResourceID != 0 {
		q = q.Where("t.resource_id = ?", f.ResourceID)
	}
	var rows []struct {
		ID              uint
		TargetID        uint
		CheckType       string
		IntervalSeconds int
		TimeoutSeconds  int
		Enabled         bool
		Config          string
		ResourceKind    string
		ResourceID      uint
		Address         string
	}
	if err := q.Order("c.id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("monitor: list checks: %w", err)
	}
	if len(rows) == 0 {
		return []CheckListItem{}, nil
	}
	ids := make([]uint, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	var states []models.MonitorCheckState
	if err := db.WithContext(ctx).Where("check_id IN ?", ids).Find(&states).Error; err != nil {
		return nil, err
	}
	var collectors []models.MonitorCollector
	if err := db.WithContext(ctx).Find(&collectors).Error; err != nil {
		return nil, err
	}
	seen := map[string]*time.Time{}
	for i := range collectors {
		seen[collectors[i].CollectorID] = collectors[i].LastSeen
	}
	byCheck := map[uint][]PerspectiveState{}
	for _, s := range states {
		byCheck[s.CheckID] = append(byCheck[s.CheckID], PerspectiveState{
			PerspectiveID: s.PerspectiveID,
			State:         s.State,
			HardState:     s.HardState,
			LastObserved:  s.LastObserved,
			Message:       s.Message,
			CollectorSeen: seen[s.PerspectiveID],
		})
	}
	out := make([]CheckListItem, 0, len(rows))
	for _, r := range rows {
		item := CheckListItem{
			ID:              r.ID,
			TargetID:        r.TargetID,
			CheckType:       r.CheckType,
			IntervalSeconds: r.IntervalSeconds,
			TimeoutSeconds:  r.TimeoutSeconds,
			Enabled:         r.Enabled,
			Config:          r.Config,
			ResourceKind:    r.ResourceKind,
			ResourceID:      r.ResourceID,
			Address:         r.Address,
			Perspectives:    byCheck[r.ID],
		}
		if item.Perspectives == nil {
			item.Perspectives = []PerspectiveState{}
		}
		out = append(out, item)
	}
	return out, nil
}

// ResourceCheckStatus loads checks for one inventory resource.
func ResourceCheckStatus(ctx context.Context, db *gorm.DB, kind string, id uint) (ResourceStatus, error) {
	if kind == "" {
		kind = "device"
	}
	checks, err := ListChecks(ctx, db, ListChecksFilter{ResourceKind: kind, ResourceID: id})
	if err != nil {
		return ResourceStatus{}, err
	}
	sum := summarize(checks)
	return ResourceStatus{
		ResourceKind: kind,
		ResourceID:   id,
		Checks:       checks,
		Summary:      sum,
	}, nil
}

func summarize(checks []CheckListItem) ResourceSummary {
	rank := map[string]int{
		active.StateOK:       1,
		active.StateWarning:  2,
		active.StateUnknown:  3,
		active.StateCritical: 4,
		active.StateStale:    0, // counted separately; does not dominate as "down"
	}
	worst := active.StateOK
	worstRank := 0
	perspectives := 0
	stale := 0
	for _, c := range checks {
		for _, p := range c.Perspectives {
			perspectives++
			if p.State == active.StateStale {
				stale++
				continue
			}
			r := rank[strings.ToLower(p.State)]
			if r > worstRank {
				worstRank = r
				worst = strings.ToLower(p.State)
			}
		}
	}
	note := ""
	if stale > 0 {
		note = "stale perspectives are not treated as down"
	}
	if perspectives == 0 {
		worst = active.StateUnknown
		note = "no check observations yet"
	}
	return ResourceSummary{
		WorstState:   worst,
		PerspectiveN: perspectives,
		StaleN:       stale,
		Note:         note,
	}
}
