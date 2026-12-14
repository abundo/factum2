// Package sla records durable hard-state intervals and computes availability.
// Availability uses interval arithmetic, not averages of sparse binary samples.
// Native history starts at Settings.SLAHistoryStartsAt (cutover); no legacy import.
package sla

import (
	"context"
	"fmt"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// RecordChange closes the open interval for (check, perspective) and opens a
// new one for state at at. Idempotent when state is unchanged and an open
// interval already exists.
func RecordChange(ctx context.Context, db *gorm.DB, checkID uint, perspectiveID, resourceKind string, resourceID uint, state string, at time.Time) error {
	if perspectiveID == "" {
		perspectiveID = "local"
	}
	if resourceKind == "" {
		resourceKind = "device"
	}
	if state == "" {
		state = "unknown"
	}
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}

	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var open models.MonitorHardStateInterval
		err := tx.Where("check_id = ? AND perspective_id = ? AND ends_at IS NULL", checkID, perspectiveID).
			Order("starts_at DESC").
			First(&open).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return fmt.Errorf("sla: load open interval: %w", err)
		}
		if err == nil {
			if open.State == state {
				return nil
			}
			end := at
			if !end.After(open.StartsAt) {
				end = open.StartsAt.Add(time.Millisecond)
			}
			if err := tx.Model(&open).Updates(map[string]any{
				"ends_at":    end,
				"updated_at": time.Now().UTC(),
			}).Error; err != nil {
				return fmt.Errorf("sla: close interval: %w", err)
			}
		}
		row := models.MonitorHardStateInterval{
			CheckID:       checkID,
			PerspectiveID: perspectiveID,
			ResourceKind:  resourceKind,
			ResourceID:    resourceID,
			State:         state,
			StartsAt:      at,
		}
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("sla: open interval: %w", err)
		}
		return nil
	})
}

// Exclusion is a silence or maintenance window clipped for SLA math.
type Exclusion struct {
	StartsAt time.Time
	EndsAt   time.Time
	Reason   string
}

// Interval is a clipped hard-state span inside a reporting window.
type Interval struct {
	State    string
	StartsAt time.Time
	EndsAt   time.Time
}

// Report is availability computed from durable hard-state intervals.
type Report struct {
	ResourceKind string `json:"resource_kind"`
	ResourceID   uint   `json:"resource_id"`
	CheckID      uint   `json:"check_id,omitempty"`
	Perspective  string `json:"perspective_id,omitempty"`

	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	HistoryFrom time.Time `json:"history_from"` // cutover / SLAHistoryStartsAt

	UpSeconds          float64 `json:"up_seconds"`
	DownSeconds        float64 `json:"down_seconds"`
	UnknownSeconds     float64 `json:"unknown_seconds"`
	ExcludedSeconds    float64 `json:"excluded_seconds"` // silence/maintenance
	EligibleSeconds    float64 `json:"eligible_seconds"` // window − excluded − pre-history gap
	GapSeconds         float64 `json:"gap_seconds"`      // before cutover or no coverage
	WindowSeconds      float64 `json:"window_seconds"`

	ObservedAvailability    float64 `json:"observed_availability"`    // up / (up+down); NaN→0 when no known
	ConservativeAvailability float64 `json:"conservative_availability"` // up / eligible (unknown counts as down)
	Coverage                float64 `json:"coverage"`                 // (up+down+unknown) / eligible

	LabelGaps []string   `json:"label_gaps,omitempty"`
	Intervals []Interval `json:"intervals,omitempty"`
}

// ComputeInput selects rows and window for a Report.
type ComputeInput struct {
	ResourceKind  string
	ResourceID    uint
	CheckID       uint   // optional; 0 = all checks for resource
	PerspectiveID string // optional; empty = all perspectives (merged conservatively per check)
	Start         time.Time
	End           time.Time
	HistoryFrom   time.Time // cutover; zero = treat entire window as post-cutover with gap note if empty
	Exclusions    []Exclusion
	IncludeRaw    bool
}

// Compute builds a Report from durable intervals in DB.
func Compute(ctx context.Context, db *gorm.DB, in ComputeInput) (*Report, error) {
	start, end := in.Start.UTC(), in.End.UTC()
	if !end.After(start) {
		return nil, fmt.Errorf("sla: end must be after start")
	}
	historyFrom := in.HistoryFrom.UTC()
	effectiveStart := start
	var gaps []string
	if !historyFrom.IsZero() {
		if end.Before(historyFrom) || end.Equal(historyFrom) {
			gaps = append(gaps, "requested window is entirely before native SLA cutover; no native history")
			return &Report{
				ResourceKind: in.ResourceKind,
				ResourceID:   in.ResourceID,
				CheckID:      in.CheckID,
				Perspective:  in.PerspectiveID,
				WindowStart:  start,
				WindowEnd:    end,
				HistoryFrom:  historyFrom,
				WindowSeconds: end.Sub(start).Seconds(),
				GapSeconds:   end.Sub(start).Seconds(),
				LabelGaps:    gaps,
			}, nil
		}
		if start.Before(historyFrom) {
			gaps = append(gaps, "pre-cutover time excluded from native SLA (no legacy import)")
			effectiveStart = historyFrom
		}
	} else {
		gaps = append(gaps, "sla_history_starts_at unset; treating window as native from first interval only")
	}

	q := db.WithContext(ctx).Model(&models.MonitorHardStateInterval{}).
		Where("resource_kind = ? AND resource_id = ?", in.ResourceKind, in.ResourceID).
		Where("starts_at < ? AND (ends_at IS NULL OR ends_at > ?)", end, effectiveStart)
	if in.CheckID != 0 {
		q = q.Where("check_id = ?", in.CheckID)
	}
	if in.PerspectiveID != "" {
		q = q.Where("perspective_id = ?", in.PerspectiveID)
	}
	var rows []models.MonitorHardStateInterval
	if err := q.Order("starts_at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("sla: list intervals: %w", err)
	}

	clipped := make([]Interval, 0, len(rows))
	for _, r := range rows {
		s := r.StartsAt.UTC()
		e := end
		if r.EndsAt != nil {
			e = r.EndsAt.UTC()
		}
		if s.Before(effectiveStart) {
			s = effectiveStart
		}
		if e.After(end) {
			e = end
		}
		if !e.After(s) {
			continue
		}
		clipped = append(clipped, Interval{State: r.State, StartsAt: s, EndsAt: e})
	}

	excl := clipExclusions(in.Exclusions, effectiveStart, end)
	up, down, unknown, excluded := classify(clipped, excl)
	windowSec := end.Sub(start).Seconds()
	preGap := effectiveStart.Sub(start).Seconds()
	if preGap < 0 {
		preGap = 0
	}
	covered := up + down + unknown
	eligible := windowSec - preGap - excluded
	if eligible < 0 {
		eligible = 0
	}
	gap := windowSec - covered - excluded
	if gap < 0 {
		gap = preGap
	} else {
		gap += preGap
	}
	if len(rows) == 0 {
		gaps = append(gaps, "no hard-state intervals in window (native history starts at cutover)")
	}

	var observed, conservative, coverage float64
	known := up + down
	if known > 0 {
		observed = up / known
	}
	if eligible > 0 {
		conservative = up / eligible
		coverage = covered / eligible
	}

	out := &Report{
		ResourceKind:             in.ResourceKind,
		ResourceID:               in.ResourceID,
		CheckID:                  in.CheckID,
		Perspective:              in.PerspectiveID,
		WindowStart:              start,
		WindowEnd:                end,
		HistoryFrom:              historyFrom,
		UpSeconds:                up,
		DownSeconds:              down,
		UnknownSeconds:           unknown,
		ExcludedSeconds:          excluded,
		EligibleSeconds:          eligible,
		GapSeconds:               gap,
		WindowSeconds:            windowSec,
		ObservedAvailability:     observed,
		ConservativeAvailability: conservative,
		Coverage:                 coverage,
		LabelGaps:                gaps,
	}
	if in.IncludeRaw {
		out.Intervals = clipped
	}
	return out, nil
}

func clipExclusions(in []Exclusion, start, end time.Time) []Exclusion {
	out := make([]Exclusion, 0, len(in))
	for _, e := range in {
		s, ee := e.StartsAt.UTC(), e.EndsAt.UTC()
		if s.Before(start) {
			s = start
		}
		if ee.After(end) {
			ee = end
		}
		if ee.After(s) {
			out = append(out, Exclusion{StartsAt: s, EndsAt: ee, Reason: e.Reason})
		}
	}
	return out
}

func classify(intervals []Interval, excl []Exclusion) (up, down, unknown, excluded float64) {
	for _, e := range excl {
		excluded += e.EndsAt.Sub(e.StartsAt).Seconds()
	}
	for _, iv := range intervals {
		parts := subtractExclusions(iv, excl)
		for _, p := range parts {
			sec := p.EndsAt.Sub(p.StartsAt).Seconds()
			switch classifyState(p.State) {
			case "up":
				up += sec
			case "down":
				down += sec
			default:
				unknown += sec
			}
		}
	}
	return
}

func classifyState(state string) string {
	switch state {
	case "ok":
		return "up"
	case "critical", "warning":
		return "down"
	default:
		// unknown, stale, and anything else
		return "unknown"
	}
}

func subtractExclusions(iv Interval, excl []Exclusion) []Interval {
	cur := []Interval{iv}
	for _, e := range excl {
		next := make([]Interval, 0, len(cur)+1)
		for _, c := range cur {
			if e.EndsAt.Before(c.StartsAt) || e.EndsAt.Equal(c.StartsAt) ||
				e.StartsAt.After(c.EndsAt) || e.StartsAt.Equal(c.EndsAt) {
				next = append(next, c)
				continue
			}
			if e.StartsAt.After(c.StartsAt) {
				next = append(next, Interval{State: c.State, StartsAt: c.StartsAt, EndsAt: e.StartsAt})
			}
			if e.EndsAt.Before(c.EndsAt) {
				next = append(next, Interval{State: c.State, StartsAt: e.EndsAt, EndsAt: c.EndsAt})
			}
		}
		cur = next
	}
	return cur
}

// LoadExclusions gathers silences and MaintenanceWindow overlaps for a resource.
func LoadExclusions(ctx context.Context, db *gorm.DB, resourceKind string, resourceID uint, start, end time.Time) ([]Exclusion, error) {
	start, end = start.UTC(), end.UTC()
	var out []Exclusion

	var silences []models.MonitorSilence
	q := db.WithContext(ctx).
		Where("starts_at < ? AND ends_at > ?", end, start).
		Where(
			"(scope_kind = ? AND resource_kind = ? AND resource_id = ?) OR scope_kind = ?",
			models.SilenceScopeResource, resourceKind, resourceID, models.SilenceScopeGlobal,
		)
	if err := q.Find(&silences).Error; err != nil {
		return nil, fmt.Errorf("sla: load silences: %w", err)
	}
	for _, s := range silences {
		out = append(out, Exclusion{StartsAt: s.StartsAt, EndsAt: s.EndsAt, Reason: "silence"})
	}

	var windows []models.MaintenanceWindow
	if err := db.WithContext(ctx).
		Where("starts_at < ? AND (ends_at IS NULL OR ends_at > ?)", end, start).
		Where("status IN ?", []string{"scheduled", "active", "approved"}).
		Find(&windows).Error; err != nil {
		// MaintenanceWindow may not match status vocabulary on all DBs; soft-fail empty.
		return out, nil
	}
	for _, w := range windows {
		if w.ResourceType == resourceKind && w.ResourceID == resourceID {
			ee := end
			if !w.EndsAt.IsZero() {
				ee = w.EndsAt
			}
			out = append(out, Exclusion{StartsAt: w.StartsAt, EndsAt: ee, Reason: "maintenance"})
			continue
		}
		var mrs []models.MaintenanceResource
		if err := db.WithContext(ctx).Where("window_id = ?", w.ID).Find(&mrs).Error; err != nil {
			continue
		}
		for _, mr := range mrs {
			if mr.ResourceType == resourceKind && mr.ResourceID == resourceID {
				ee := end
				if !w.EndsAt.IsZero() {
					ee = w.EndsAt
				}
				out = append(out, Exclusion{StartsAt: w.StartsAt, EndsAt: ee, Reason: "maintenance"})
				break
			}
		}
	}
	return out, nil
}
