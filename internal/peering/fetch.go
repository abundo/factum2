package peering

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// RunOptions configures one peering-irr pass. Query nil uses the live
// IRR clients. Send nil, or an empty recipient list, skips mail.
type RunOptions struct {
	Query      QueryFunc
	Now        func() time.Time
	Recipients []string
	Send       func(to, subject, body string) error
}

// RunEvent is one line the hub stores on the job task.
type RunEvent struct {
	Level   string
	Message string
}

// RunResult is the outcome of one peering-irr pass. Failed is set when
// any list failed. Accepted prefix rows are never replaced here.
type RunResult struct {
	Failed bool
	Events []RunEvent
}

type payloadEntry struct {
	Prefix string `json:"prefix"`
	GE     *int   `json:"ge,omitempty"`
	LE     *int   `json:"le,omitempty"`
}

// Run claims queued fetch requests, or every IRR list when the queue is
// empty, and writes a pending change when the canonical hash differs.
// It stops starting lists after runTimeout. It does not accept a change
// and it does not open a device session.
func Run(ctx context.Context, db *gorm.DB, opts RunOptions) (RunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	var result RunResult
	requests, err := claimQueued(db)
	if err != nil {
		return result, err
	}
	lists, _, err := listsForRequests(db, requests)
	if err != nil {
		return result, err
	}
	started := map[uint]bool{}
	deadline := now().Add(runTimeout)
	stopped := false
	for _, list := range lists {
		if !now().Before(deadline) {
			stopped = true
			result.Events = append(result.Events, RunEvent{
				Level:   "warning",
				Message: "stopped before " + list.Name + ": 15 minute budget",
			})
			break
		}
		started[list.ID] = true
		lctx, cancel := context.WithTimeout(ctx, listTimeout)
		events, failed := expandOne(lctx, db, list, opts)
		cancel()
		result.Events = append(result.Events, events...)
		if failed {
			result.Failed = true
		}
	}
	if err := releaseRequests(db, requests, started, stopped); err != nil {
		return result, err
	}
	return result, nil
}

func claimQueued(db *gorm.DB) ([]models.PeeringFetchRequest, error) {
	var queued []models.PeeringFetchRequest
	if err := db.Where("state = ?", "queued").Order("id").Find(&queued).Error; err != nil {
		return nil, err
	}
	if len(queued) == 0 {
		return nil, nil
	}
	ids := make([]uint, len(queued))
	for i, row := range queued {
		ids[i] = row.ID
		queued[i].State = "claimed"
	}
	if err := db.Model(&models.PeeringFetchRequest{}).Where("id IN ?", ids).Update("state", "claimed").Error; err != nil {
		return nil, err
	}
	return queued, nil
}

func listsForRequests(db *gorm.DB, requests []models.PeeringFetchRequest) ([]models.PeeringPrefixList, bool, error) {
	all := len(requests) == 0
	for _, row := range requests {
		if row.ListID == nil {
			all = true
		}
	}
	var lists []models.PeeringPrefixList
	seen := map[uint]bool{}
	if all {
		if err := db.Where("origin = ?", "irr").Order("name").Find(&lists).Error; err != nil {
			return nil, true, err
		}
		for _, list := range lists {
			seen[list.ID] = true
		}
	}
	for _, row := range requests {
		if row.ListID == nil || seen[*row.ListID] {
			continue
		}
		seen[*row.ListID] = true
		list, err := getList(db, *row.ListID)
		if err != nil {
			var se *StatusError
			if !errors.As(err, &se) || se.Status != 404 {
				return nil, all, err
			}
			lists = append(lists, models.PeeringPrefixList{
				FactumModel: models.FactumModel{ID: *row.ListID},
				Name:        fmt.Sprintf("list %d", *row.ListID),
				Origin:      "missing",
			})
			continue
		}
		lists = append(lists, *list)
	}
	return lists, all, nil
}

func releaseRequests(db *gorm.DB, requests []models.PeeringFetchRequest, started map[uint]bool, stopped bool) error {
	for _, row := range requests {
		state := "done"
		switch {
		case row.ListID == nil && stopped:
			state = "queued"
		case row.ListID != nil && !started[*row.ListID]:
			state = "queued"
		}
		if err := db.Model(&models.PeeringFetchRequest{}).Where("id = ?", row.ID).Update("state", state).Error; err != nil {
			return err
		}
	}
	return nil
}

func expandOne(ctx context.Context, db *gorm.DB, list models.PeeringPrefixList, opts RunOptions) ([]RunEvent, bool) {
	var events []RunEvent
	started := time.Now()
	run := models.PeeringFetchRun{
		ListID:    list.ID,
		StartedAt: &started,
		Status:    "error",
	}
	fail := func(msg string) ([]RunEvent, bool) {
		finished := time.Now()
		run.FinishedAt = &finished
		run.Error = msg
		_ = db.Create(&run).Error
		events = append(events, RunEvent{Level: "error", Message: list.Name + ": " + msg})
		return events, true
	}
	if list.Origin == "missing" {
		return fail("prefix-list not found")
	}
	if list.Origin != "irr" {
		return fail("list origin is not irr")
	}
	if strings.TrimSpace(list.ASSet) == "" {
		return fail("as-set not found")
	}
	var sources []models.PeeringFetchSource
	if err := db.Where("enabled = ?", true).Order("position, id").Find(&sources).Error; err != nil {
		return fail(err.Error())
	}
	if len(sources) == 0 {
		return fail("no irr source is enabled")
	}
	kinds := make([]string, len(sources))
	for i, source := range sources {
		kinds[i] = source.Kind
	}
	entries, warnings, err := Expand(ctx, opts.Query, kinds, list.ASSet, list.Family, list.MaxLen)
	for _, warning := range warnings {
		events = append(events, RunEvent{Level: "warning", Message: list.Name + ": " + warning})
	}
	if err != nil {
		return fail(err.Error())
	}
	after := CanonicalHash(entries)
	before := strings.TrimSpace(list.AcceptedHash)
	finished := time.Now()
	run.FinishedAt = &finished
	run.Status = "ok"
	run.PrefixCount = len(entries)
	run.CanonicalHash = after
	run.Error = ""
	if err := db.Create(&run).Error; err != nil {
		return fail(err.Error())
	}
	if after == before {
		events = append(events, RunEvent{
			Level:   "info",
			Message: fmt.Sprintf("list %s unchanged, %d prefixes", list.Name, len(entries)),
		})
		return events, false
	}
	added, removed, err := diffCounts(db, list.ID, entries)
	if err != nil {
		events = append(events, RunEvent{Level: "error", Message: list.Name + ": " + err.Error()})
		return events, true
	}
	payload, err := encodePayload(entries)
	if err != nil {
		events = append(events, RunEvent{Level: "error", Message: list.Name + ": " + err.Error()})
		return events, true
	}
	change := models.PeeringListChange{
		ListID:       list.ID,
		RunID:        &run.ID,
		State:        "pending",
		BeforeHash:   before,
		AfterHash:    after,
		Added:        added,
		Removed:      removed,
		Payload:      payload,
		NotifyStatus: "pending",
	}
	if err := db.Create(&change).Error; err != nil {
		events = append(events, RunEvent{Level: "error", Message: list.Name + ": " + err.Error()})
		return events, true
	}
	status, note := notifyChange(list, change, opts)
	if err := db.Model(&change).Update("notify_status", status).Error; err != nil {
		events = append(events, RunEvent{Level: "error", Message: list.Name + ": " + err.Error()})
		return events, true
	}
	if note != "" {
		level := "info"
		if status != "sent" {
			level = "warning"
		}
		events = append(events, RunEvent{Level: level, Message: note})
	}
	events = append(events, RunEvent{
		Level:   "info",
		Message: fmt.Sprintf("list %s pending, %d added, %d removed", list.Name, added, removed),
	})
	return events, false
}

func diffCounts(db *gorm.DB, listID uint, next []CanonEntry) (int, int, error) {
	var rows []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", listID).Find(&rows).Error; err != nil {
		return 0, 0, err
	}
	prev := map[string]struct{}{}
	for _, row := range rows {
		line := row.Prefix + "|" + canonLen(row.GE) + "|" + canonLen(row.LE)
		prev[line] = struct{}{}
	}
	cur := map[string]struct{}{}
	for _, entry := range next {
		line := entry.Prefix + "|" + canonLen(entry.GE) + "|" + canonLen(entry.LE)
		cur[line] = struct{}{}
	}
	added, removed := 0, 0
	for line := range cur {
		if _, ok := prev[line]; !ok {
			added++
		}
	}
	for line := range prev {
		if _, ok := cur[line]; !ok {
			removed++
		}
	}
	return added, removed, nil
}

func encodePayload(entries []CanonEntry) (json.RawMessage, error) {
	body := make([]payloadEntry, len(entries))
	for i, entry := range entries {
		body[i] = payloadEntry{Prefix: entry.Prefix, GE: entry.GE, LE: entry.LE}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func decodePayload(raw []byte) ([]CanonEntry, error) {
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var body []payloadEntry
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	out := make([]CanonEntry, len(body))
	for i, entry := range body {
		out[i] = CanonEntry{Prefix: entry.Prefix, GE: entry.GE, LE: entry.LE}
	}
	return out, nil
}

func notifyChange(list models.PeeringPrefixList, change models.PeeringListChange, opts RunOptions) (string, string) {
	if len(opts.Recipients) == 0 {
		return "skipped", "notify skipped for " + list.Name + ": no recipients"
	}
	if opts.Send == nil {
		return "skipped", "notify skipped for " + list.Name + ": smtp is not configured"
	}
	subject := fmt.Sprintf("Peering IRR %s: %d added, %d removed", list.Name, change.Added, change.Removed)
	link := fmt.Sprintf("/peering/prefix-lists/%d", list.ID)
	body := fmt.Sprintf("<p>%s</p><p>%d added, %d removed</p><p><a href=\"%s\">%s</a></p>",
		html.EscapeString(list.Name), change.Added, change.Removed, link, link)
	for _, to := range opts.Recipients {
		if err := opts.Send(to, subject, body); err != nil {
			return "failed", "notify failed for " + list.Name
		}
	}
	return "sent", "notified " + list.Name
}
