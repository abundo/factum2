package peering

import (
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// PendingDiff is the prefix lines a pending IRR change would add and remove.
// The lines come from the stored payload and the stored entries. Both slices
// are empty, never null, when that side has nothing.
type PendingDiff struct {
	ID      uint     `json:"id"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// PushProgress counts devices that have a push row for one prefix list.
// Pushed is how many of those devices have their newest row in state pushed.
type PushProgress struct {
	Pushed  int `json:"pushed"`
	Devices int `json:"devices"`
}

// ChangeView is one IRR diff without the candidate payload.
type ChangeView struct {
	ID           uint      `json:"id"`
	ListID       uint      `json:"list_id"`
	ListName     string    `json:"list_name"`
	State        string    `json:"state"`
	Added        int       `json:"added"`
	Removed      int       `json:"removed"`
	NotifyStatus string    `json:"notify_status"`
	BeforeHash   string    `json:"before_hash"`
	AfterHash    string    `json:"after_hash"`
	CreatedAt    time.Time `json:"created_at"`
	// Pushed and Devices count push rows for this change. A pending change
	// has none yet. Accept inserts them, and apply moves their state.
	Pushed  int `json:"pushed"`
	Devices int `json:"devices"`
}

// ListChanges returns change rows, optionally for one list and one state.
// The candidate payload is omitted.
func ListChanges(db *gorm.DB, listID *uint, state string) ([]ChangeView, error) {
	q := db.Table("peering_list_change").
		Select(`peering_list_change.id, peering_list_change.list_id, peering_prefix_list.name as list_name,
			peering_list_change.state, peering_list_change.added, peering_list_change.removed,
			peering_list_change.notify_status, peering_list_change.before_hash, peering_list_change.after_hash,
			peering_list_change.created_at`).
		Joins("JOIN peering_prefix_list ON peering_prefix_list.id = peering_list_change.list_id")
	if listID != nil {
		q = q.Where("peering_list_change.list_id = ?", *listID)
	}
	if state != "" {
		q = q.Where("peering_list_change.state = ?", state)
	}
	var rows []ChangeView
	err := q.Order("peering_list_change.id desc").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if err := attachChangePush(db, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// attachChangePush fills per-change device counts from peering_device_push.
// One row per device for that change_id. It does not dial.
func attachChangePush(db *gorm.DB, rows []ChangeView) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uint, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	var pushes []models.PeeringDevicePush
	if err := db.Where("change_id IN ?", ids).Find(&pushes).Error; err != nil {
		return err
	}
	type tally struct {
		pushed  int
		devices int
	}
	by := map[uint]tally{}
	for _, push := range pushes {
		if push.ChangeID == nil {
			continue
		}
		item := by[*push.ChangeID]
		item.devices++
		if push.State == "pushed" {
			item.pushed++
		}
		by[*push.ChangeID] = item
	}
	for i := range rows {
		item := by[rows[i].ID]
		rows[i].Pushed = item.pushed
		rows[i].Devices = item.devices
	}
	return nil
}

// PendingPrefixDiff reads the newest pending change for a list. A list with
// no pending change returns nil. It does not write entries.
func PendingPrefixDiff(db *gorm.DB, listID uint) (*PendingDiff, error) {
	var change models.PeeringListChange
	err := db.Where("list_id = ? AND state = ?", listID, "pending").Order("id desc").First(&change).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	next, err := decodePayload(change.Payload)
	if err != nil {
		return nil, statusErr(400, "candidate payload is invalid")
	}
	var rows []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", listID).Find(&rows).Error; err != nil {
		return nil, err
	}
	prev := map[string]string{}
	for _, row := range rows {
		key := row.Prefix + "|" + canonLen(row.GE) + "|" + canonLen(row.LE)
		prev[key] = formatEntryLine(row.Prefix, row.GE, row.LE)
	}
	cur := map[string]string{}
	for _, entry := range next {
		key := entry.Prefix + "|" + canonLen(entry.GE) + "|" + canonLen(entry.LE)
		cur[key] = formatEntryLine(entry.Prefix, entry.GE, entry.LE)
	}
	return &PendingDiff{
		ID:      change.ID,
		Added:   diffLines(cur, prev),
		Removed: diffLines(prev, cur),
	}, nil
}

func diffLines(left, right map[string]string) []string {
	out := make([]string, 0)
	for key, line := range left {
		if _, ok := right[key]; !ok {
			out = append(out, line)
		}
	}
	sort.Strings(out)
	return out
}

func formatEntryLine(prefix string, ge, le *int) string {
	line := prefix
	if ge != nil {
		line += " ge " + strconv.Itoa(*ge)
	}
	if le != nil {
		line += " le " + strconv.Itoa(*le)
	}
	return line
}

// PrefixListPushProgress reports devices that have a push row for the list.
// A device with several rows counts once, by its newest row.
func PrefixListPushProgress(db *gorm.DB, listID uint) (PushProgress, error) {
	var rows []models.PeeringDevicePush
	err := db.Where("object_kind = ? AND object_id = ?", KindPrefixList, listID).
		Order("id").Find(&rows).Error
	if err != nil {
		return PushProgress{}, err
	}
	newest := map[uint]string{}
	for _, row := range rows {
		newest[row.DeviceID] = row.State
	}
	progress := PushProgress{Devices: len(newest)}
	for _, state := range newest {
		if state == "pushed" {
			progress.Pushed++
		}
	}
	return progress, nil
}

// AcceptChange copies a non-empty pending payload onto the prefix-list.
// An empty payload is 409 and does not change entries. Device push rows
// are inserted for sessions that reference the list. No device session is opened.
func AcceptChange(db *gorm.DB, id uint, username string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		change, list, entries, err := loadPending(tx, id)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return statusErr(409, "empty candidate is not accepted")
		}
		parsed := make([]parsedEntry, len(entries))
		for i, entry := range entries {
			p, err := ParseFilterPrefix(entry.Prefix, list.Family)
			if err != nil {
				return err
			}
			parsed[i] = parsedEntry{prefix: p.String(), bits: p.Bits(), ge: entry.GE, le: entry.LE, seq: i + 1}
		}
		if err := recheckListInbound(tx, list, parsed, true); err != nil {
			return err
		}
		if err := tx.Where("list_id = ?", list.ID).Delete(&models.PeeringPrefixEntry{}).Error; err != nil {
			return err
		}
		for _, entry := range parsed {
			row := models.PeeringPrefixEntry{
				ListID: list.ID,
				Prefix: entry.prefix,
				GE:     entry.ge,
				LE:     entry.le,
				Seq:    entry.seq,
				Source: "irr",
			}
			if err := tx.Create(&row).Error; err != nil {
				return conflict(err, "duplicate prefix")
			}
		}
		hash, count := hashEntries(parsed)
		if err := tx.Model(list).Updates(map[string]any{
			"accepted_hash":  hash,
			"accepted_count": count,
		}).Error; err != nil {
			return err
		}
		now := time.Now()
		if err := tx.Model(change).Updates(map[string]any{
			"state":       "accepted",
			"accepted_by": username,
			"accepted_at": now,
		}).Error; err != nil {
			return err
		}
		return insertPushRows(tx, list.ID, change.ID)
	})
}

// RejectChange marks a pending change rejected and leaves entries as they are.
func RejectChange(db *gorm.DB, id uint, username string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var change models.PeeringListChange
		if err := tx.First(&change, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return statusErr(404, "change not found")
			}
			return err
		}
		if change.State != "pending" {
			return statusErr(409, "change is not pending")
		}
		now := time.Now()
		return tx.Model(&change).Updates(map[string]any{
			"state":       "rejected",
			"accepted_by": username,
			"accepted_at": now,
		}).Error
	})
}

func loadPending(db *gorm.DB, id uint) (*models.PeeringListChange, *models.PeeringPrefixList, []CanonEntry, error) {
	var change models.PeeringListChange
	if err := db.First(&change, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil, statusErr(404, "change not found")
		}
		return nil, nil, nil, err
	}
	if change.State != "pending" {
		return nil, nil, nil, statusErr(409, "change is not pending")
	}
	list, err := getList(db, change.ListID)
	if err != nil {
		return nil, nil, nil, err
	}
	entries, err := decodePayload(change.Payload)
	if err != nil {
		return nil, nil, nil, statusErr(400, "candidate payload is invalid")
	}
	return &change, list, entries, nil
}

func insertPushRows(db *gorm.DB, listID, changeID uint) error {
	devices, err := devicesReferencingList(db, listID)
	if err != nil {
		return err
	}
	for _, deviceID := range devices {
		id := changeID
		row := models.PeeringDevicePush{
			DeviceID:   deviceID,
			ObjectKind: KindPrefixList,
			ObjectID:   listID,
			ChangeID:   &id,
			State:      "pending",
		}
		if err := db.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// devicesReferencingList returns devices whose sessions use the list after
// inheritance, directly or through a route-map clause. It does not dial.
func devicesReferencingList(db *gorm.DB, listID uint) ([]uint, error) {
	var mapIDs []uint
	err := db.Model(&models.PeeringRouteMapClause{}).
		Where("match_prefix_list_id = ?", listID).
		Distinct().
		Pluck("route_map_id", &mapIDs).Error
	if err != nil {
		return nil, err
	}
	maps := map[uint]struct{}{}
	for _, id := range mapIDs {
		maps[id] = struct{}{}
	}
	var sessions []models.PeeringSession
	if err := db.Find(&sessions).Error; err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return []uint{}, nil
	}
	groups, tables, ixs, err := loadResolveRows(db, sessions)
	if err != nil {
		return nil, err
	}
	var policies []models.PeeringRelationshipPolicy
	if err := db.Find(&policies).Error; err != nil {
		return nil, err
	}
	seen := map[uint]struct{}{}
	var ids []uint
	for i := range sessions {
		s := sessions[i]
		var group *models.PeeringGroup
		if s.GroupID != nil {
			if g, ok := groups[*s.GroupID]; ok {
				group = &g
			}
		}
		var ix *models.PeeringIX
		if ixRow, ok := ixs[s.ID]; ok {
			ix = &ixRow
		}
		eff := Resolve(s, group, ix, policies)
		used := false
		if s.PeerIP4 != "" && (policyUsesList(eff.Import4, listID, maps) || policyUsesList(eff.Export4, listID, maps)) {
			used = true
		}
		if s.PeerIP6 != "" && (policyUsesList(eff.Import6, listID, maps) || policyUsesList(eff.Export6, listID, maps)) {
			used = true
		}
		if !used {
			continue
		}
		table, ok := tables[s.TableID]
		if !ok {
			continue
		}
		if _, ok := seen[table.DeviceID]; ok {
			continue
		}
		seen[table.DeviceID] = struct{}{}
		ids = append(ids, table.DeviceID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func policyUsesList(hit PolicyHit, listID uint, maps map[uint]struct{}) bool {
	if hit.Kind == KindPrefixList && hit.ID == listID {
		return true
	}
	if hit.Kind == KindRouteMap {
		_, ok := maps[hit.ID]
		return ok
	}
	return false
}

func loadResolveRows(db *gorm.DB, sessions []models.PeeringSession) (map[uint]models.PeeringGroup, map[uint]models.PeeringTable, map[uint]models.PeeringIX, error) {
	groupIDs := map[uint]struct{}{}
	tableIDs := map[uint]struct{}{}
	attIDs := map[uint]struct{}{}
	for i := range sessions {
		tableIDs[sessions[i].TableID] = struct{}{}
		if sessions[i].GroupID != nil {
			groupIDs[*sessions[i].GroupID] = struct{}{}
		}
		if sessions[i].Kind == "ix" && sessions[i].IXAttachmentID != nil {
			attIDs[*sessions[i].IXAttachmentID] = struct{}{}
		}
	}
	groups := map[uint]models.PeeringGroup{}
	if len(groupIDs) > 0 {
		var rows []models.PeeringGroup
		if err := db.Where("id IN ?", keys(groupIDs)).Find(&rows).Error; err != nil {
			return nil, nil, nil, err
		}
		for i := range rows {
			groups[rows[i].ID] = rows[i]
		}
	}
	tables := map[uint]models.PeeringTable{}
	var tableRows []models.PeeringTable
	if err := db.Where("id IN ?", keys(tableIDs)).Find(&tableRows).Error; err != nil {
		return nil, nil, nil, err
	}
	for i := range tableRows {
		tables[tableRows[i].ID] = tableRows[i]
	}
	ixBySession := map[uint]models.PeeringIX{}
	if len(attIDs) == 0 {
		return groups, tables, ixBySession, nil
	}
	var atts []models.PeeringIXAttachment
	if err := db.Where("id IN ?", keys(attIDs)).Find(&atts).Error; err != nil {
		return nil, nil, nil, err
	}
	attByID := map[uint]models.PeeringIXAttachment{}
	lanIDs := map[uint]struct{}{}
	for i := range atts {
		attByID[atts[i].ID] = atts[i]
		lanIDs[atts[i].IXLANID] = struct{}{}
	}
	var lans []models.PeeringIXLAN
	if err := db.Where("id IN ?", keys(lanIDs)).Find(&lans).Error; err != nil {
		return nil, nil, nil, err
	}
	lanByID := map[uint]models.PeeringIXLAN{}
	ixIDs := map[uint]struct{}{}
	for i := range lans {
		lanByID[lans[i].ID] = lans[i]
		ixIDs[lans[i].IXID] = struct{}{}
	}
	var ixRows []models.PeeringIX
	if err := db.Where("id IN ?", keys(ixIDs)).Find(&ixRows).Error; err != nil {
		return nil, nil, nil, err
	}
	ixByID := map[uint]models.PeeringIX{}
	for i := range ixRows {
		ixByID[ixRows[i].ID] = ixRows[i]
	}
	for i := range sessions {
		s := sessions[i]
		if s.Kind != "ix" || s.IXAttachmentID == nil {
			continue
		}
		att, ok := attByID[*s.IXAttachmentID]
		if !ok {
			continue
		}
		lan, ok := lanByID[att.IXLANID]
		if !ok {
			continue
		}
		ix, ok := ixByID[lan.IXID]
		if !ok {
			continue
		}
		ixBySession[s.ID] = ix
	}
	return groups, tables, ixBySession, nil
}

func keys(set map[uint]struct{}) []uint {
	out := make([]uint, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out
}
