package peering

import (
	"errors"
	"sort"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// PrefixListInput creates or updates a prefix-list. MaxLen 0 selects the
// family default (24 or 48).
type PrefixListInput struct {
	Name   string
	Family string
	Origin string
	ASSet  string
	MaxLen int
}

// EntryInput is one manual prefix. Seq is stored as given.
type EntryInput struct {
	Prefix string
	GE     *int
	LE     *int
	Seq    int
}

// RouteMapInput creates or updates a route-map.
type RouteMapInput struct {
	Name   string
	Family string
}

// ClauseInput is one route-map clause.
type ClauseInput struct {
	Seq               int
	Action            string
	MatchPrefixListID *uint
	SetLocalPref      *int
	SetPrepend        *int
	SetCommunity      string
}

// PolicyCell is one relationship default.
// AcknowledgeTransitFilter lets a transit inbound cell store a prefix-list.
type PolicyCell struct {
	Relationship             string
	Direction                string
	ObjectKind               string
	ObjectID                 uint
	AcknowledgeTransitFilter bool
}

type parsedEntry struct {
	prefix string
	bits   int
	ge     *int
	le     *int
	seq    int
}

type parsedClause struct {
	seq     int
	action  string
	matchID *uint
	local   *int
	prepend *int
	comm    string
}

// CreatePrefixList inserts a manual, IRR, or RPKI list.
func CreatePrefixList(db *gorm.DB, in PrefixListInput) (*models.PeeringPrefixList, error) {
	row, err := normalizeList(in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(row).Error; err != nil {
		return nil, conflict(err, "prefix-list name already exists")
	}
	return row, nil
}

// UpdatePrefixList changes the name, AS-SET, max length, and origin.
// Family stays as stored.
func UpdatePrefixList(db *gorm.DB, id uint, in PrefixListInput) (*models.PeeringPrefixList, error) {
	row, err := getList(db, id)
	if err != nil {
		return nil, err
	}
	in.Family = row.Family
	next, err := normalizeList(in)
	if err != nil {
		return nil, err
	}
	row.Name = next.Name
	row.Origin = next.Origin
	row.ASSet = next.ASSet
	row.MaxLen = next.MaxLen
	if err := db.Save(row).Error; err != nil {
		return nil, conflict(err, "prefix-list name already exists")
	}
	return row, nil
}

// DeletePrefixList refuses while a policy, clause, or edge ACL still names it.
func DeletePrefixList(db *gorm.DB, id uint) error {
	if _, err := getList(db, id); err != nil {
		return err
	}
	if err := assertUnreferenced(db, KindPrefixList, id); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("list_id = ?", id).Delete(&models.PeeringPrefixEntry{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.PeeringPrefixList{}, id).Error
	})
}

// GetPrefixList returns the list and its entries in seq order.
func GetPrefixList(db *gorm.DB, id uint) (*models.PeeringPrefixList, []models.PeeringPrefixEntry, error) {
	row, err := getList(db, id)
	if err != nil {
		return nil, nil, err
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Where("list_id = ?", id).Order("seq, id").Find(&entries).Error; err != nil {
		return nil, nil, err
	}
	return row, entries, nil
}

// ListPrefixLists returns every list without entries.
func ListPrefixLists(db *gorm.DB) ([]models.PeeringPrefixList, error) {
	var rows []models.PeeringPrefixList
	err := db.Order("name").Find(&rows).Error
	return rows, err
}

// ReplaceEntries replaces the accepted set of a manual or rpki_manual list.
// An IRR list is 400.
func ReplaceEntries(db *gorm.DB, id uint, inputs []EntryInput) error {
	return db.Transaction(func(tx *gorm.DB) error {
		row, err := getList(tx, id)
		if err != nil {
			return err
		}
		if row.Origin == "irr" {
			return statusErr(400, "irr lists are not replaced by hand")
		}
		parsed, err := parseEntries(row, inputs)
		if err != nil {
			return err
		}
		if err := recheckListInbound(tx, row, parsed, true); err != nil {
			return err
		}
		if err := tx.Where("list_id = ?", id).Delete(&models.PeeringPrefixEntry{}).Error; err != nil {
			return err
		}
		for _, e := range parsed {
			entry := models.PeeringPrefixEntry{
				ListID: id,
				Prefix: e.prefix,
				GE:     e.ge,
				LE:     e.le,
				Seq:    e.seq,
				Source: row.Origin,
			}
			if err := tx.Create(&entry).Error; err != nil {
				return conflict(err, "duplicate prefix")
			}
		}
		hash, count := hashEntries(parsed)
		return tx.Model(row).Updates(map[string]any{
			"accepted_hash":  hash,
			"accepted_count": count,
		}).Error
	})
}

func hashEntries(parsed []parsedEntry) (string, int) {
	canon := make([]CanonEntry, len(parsed))
	for i, e := range parsed {
		canon[i] = CanonEntry{Prefix: e.prefix, GE: e.ge, LE: e.le}
	}
	return CanonicalHash(canon), len(parsed)
}

// CreateRouteMap inserts a route-map.
func CreateRouteMap(db *gorm.DB, in RouteMapInput) (*models.PeeringRouteMap, error) {
	row, err := normalizeMap(in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(row).Error; err != nil {
		return nil, conflict(err, "route-map name already exists")
	}
	return row, nil
}

// UpdateRouteMap changes the name. Family stays as stored.
func UpdateRouteMap(db *gorm.DB, id uint, in RouteMapInput) (*models.PeeringRouteMap, error) {
	row, err := getMap(db, id)
	if err != nil {
		return nil, err
	}
	in.Family = row.Family
	next, err := normalizeMap(in)
	if err != nil {
		return nil, err
	}
	row.Name = next.Name
	if err := db.Save(row).Error; err != nil {
		return nil, conflict(err, "route-map name already exists")
	}
	return row, nil
}

// DeleteRouteMap refuses while a policy still names it.
func DeleteRouteMap(db *gorm.DB, id uint) error {
	if _, err := getMap(db, id); err != nil {
		return err
	}
	if err := assertUnreferenced(db, KindRouteMap, id); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("route_map_id = ?", id).Delete(&models.PeeringRouteMapClause{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.PeeringRouteMap{}, id).Error
	})
}

// GetRouteMap returns the map and its clauses in seq order.
func GetRouteMap(db *gorm.DB, id uint) (*models.PeeringRouteMap, []models.PeeringRouteMapClause, error) {
	row, err := getMap(db, id)
	if err != nil {
		return nil, nil, err
	}
	clauses, err := loadClauses(db, id)
	return row, clauses, err
}

// ListRouteMaps returns every route-map without clauses.
func ListRouteMaps(db *gorm.DB) ([]models.PeeringRouteMap, error) {
	var rows []models.PeeringRouteMap
	err := db.Order("name").Find(&rows).Error
	return rows, err
}

// ReplaceClauses replaces every clause on a route-map.
func ReplaceClauses(db *gorm.DB, id uint, inputs []ClauseInput) error {
	return db.Transaction(func(tx *gorm.DB) error {
		row, err := getMap(tx, id)
		if err != nil {
			return err
		}
		parsed, err := parseClauses(tx, row, inputs)
		if err != nil {
			return err
		}
		if err := recheckMapInboundStored(tx, id, parsed); err != nil {
			return err
		}
		if err := tx.Where("route_map_id = ?", id).Delete(&models.PeeringRouteMapClause{}).Error; err != nil {
			return err
		}
		for _, c := range parsed {
			clause := models.PeeringRouteMapClause{
				RouteMapID:        id,
				Seq:               c.seq,
				Action:            c.action,
				MatchPrefixListID: c.matchID,
				SetLocalPref:      c.local,
				SetPrepend:        c.prepend,
				SetCommunity:      c.comm,
			}
			if err := tx.Create(&clause).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ListRelationshipPolicies returns the stored cells.
func ListRelationshipPolicies(db *gorm.DB) ([]models.PeeringRelationshipPolicy, error) {
	var rows []models.PeeringRelationshipPolicy
	err := db.Order("relationship, direction").Find(&rows).Error
	return rows, err
}

// PutRelationshipPolicies replaces every relationship cell.
func PutRelationshipPolicies(db *gorm.DB, cells []PolicyCell) error {
	return db.Transaction(func(tx *gorm.DB) error {
		seen := map[string]bool{}
		rows := make([]models.PeeringRelationshipPolicy, 0, len(cells))
		for _, cell := range cells {
			if !validRelationship(cell.Relationship) || !validDirection(cell.Direction) {
				return statusErr(400, "relationship or direction is invalid")
			}
			key := cell.Relationship + "/" + cell.Direction
			if seen[key] {
				return statusErrf(400, "duplicate policy %s", key)
			}
			seen[key] = true
			if cell.ObjectKind != KindPrefixList && cell.ObjectKind != KindRouteMap {
				return statusErr(400, "object_kind must be prefix_list or route_map")
			}
			if err := checkCell(tx, cell); err != nil {
				return err
			}
			rows = append(rows, models.PeeringRelationshipPolicy{
				Relationship: cell.Relationship,
				Direction:    cell.Direction,
				ObjectKind:   cell.ObjectKind,
				ObjectID:     cell.ObjectID,
			})
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&models.PeeringRelationshipPolicy{}).Error; err != nil {
			return err
		}
		for i := range rows {
			if err := tx.Create(&rows[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func checkCell(db *gorm.DB, cell PolicyCell) error {
	if cell.Direction != "in" {
		return objectExists(db, cell.ObjectKind, cell.ObjectID)
	}
	switch cell.ObjectKind {
	case KindPrefixList:
		row, err := getList(db, cell.ObjectID)
		if err != nil {
			return err
		}
		var stored []models.PeeringPrefixEntry
		if err := db.Where("list_id = ?", row.ID).Order("seq, id").Find(&stored).Error; err != nil {
			return err
		}
		parsed := make([]parsedEntry, len(stored))
		for i, e := range stored {
			p, err := ParseFilterPrefix(e.Prefix, row.Family)
			if err != nil {
				return err
			}
			parsed[i] = parsedEntry{prefix: p.String(), bits: p.Bits(), ge: e.GE, le: e.LE, seq: e.Seq}
		}
		return checkInbound(cell.Relationship, KindPrefixList, parsed, nil, cell.AcknowledgeTransitFilter)
	case KindRouteMap:
		row, err := getMap(db, cell.ObjectID)
		if err != nil {
			return err
		}
		clauses, err := loadClauses(db, row.ID)
		if err != nil {
			return err
		}
		parsed := make([]parsedClause, len(clauses))
		for i, c := range clauses {
			parsed[i] = parsedClause{seq: c.Seq, action: c.Action, matchID: c.MatchPrefixListID}
		}
		return checkInbound(cell.Relationship, KindRouteMap, nil, parsed, false)
	}
	return statusErr(400, "object_kind must be prefix_list or route_map")
}

func checkInbound(rel, kind string, entries []parsedEntry, clauses []parsedClause, acknowledge bool) error {
	sort.Slice(clauses, func(i, j int) bool { return clauses[i].seq < clauses[j].seq })
	switch rel {
	case "customer", "peer":
		if kind == KindPrefixList {
			if len(entries) == 0 {
				return statusErr(400, "prefix-list has no permit")
			}
			for _, e := range entries {
				if e.bits == 0 {
					return statusErr(400, "default route is not accepted")
				}
			}
			return nil
		}
		for _, c := range clauses {
			if c.action == "permit" && c.matchID == nil {
				return statusErr(400, "permit all is not legal on customer or peer inbound")
			}
		}
		return nil
	case "transit":
		if kind == KindPrefixList {
			if !acknowledge {
				return statusErr(400, "transit inbound must be a route-map")
			}
			for _, e := range entries {
				if e.bits == 0 {
					return statusErr(400, "default route is not accepted")
				}
			}
			return nil
		}
		if len(clauses) == 0 {
			return statusErr(400, "transit inbound route-map has no clauses")
		}
		last := clauses[len(clauses)-1]
		if last.action != "permit" || last.matchID != nil {
			return statusErr(400, "transit inbound route-map must end in permit all")
		}
		for _, c := range clauses[:len(clauses)-1] {
			if c.action == "permit" && c.matchID == nil {
				return statusErr(400, "permit all is only legal as the last transit inbound clause")
			}
		}
		return nil
	default:
		return statusErr(400, "relationship or direction is invalid")
	}
}

func recheckListInbound(db *gorm.DB, row *models.PeeringPrefixList, entries []parsedEntry, alreadyBoundAck bool) error {
	var cells []models.PeeringRelationshipPolicy
	err := db.Where("direction = ? AND object_kind = ? AND object_id = ?", "in", KindPrefixList, row.ID).Find(&cells).Error
	if err != nil {
		return err
	}
	for _, cell := range cells {
		ack := alreadyBoundAck && cell.Relationship == "transit"
		if err := checkInbound(cell.Relationship, KindPrefixList, entries, nil, ack); err != nil {
			return err
		}
	}
	return nil
}

func objectExists(db *gorm.DB, kind string, id uint) error {
	switch kind {
	case KindPrefixList:
		_, err := getList(db, id)
		return err
	case KindRouteMap:
		_, err := getMap(db, id)
		return err
	}
	return statusErr(400, "object_kind must be prefix_list or route_map")
}

func recheckMapInboundStored(db *gorm.DB, id uint, clauses []parsedClause) error {
	var cells []models.PeeringRelationshipPolicy
	err := db.Where("direction = ? AND object_kind = ? AND object_id = ?", "in", KindRouteMap, id).Find(&cells).Error
	if err != nil {
		return err
	}
	for _, cell := range cells {
		if err := checkInbound(cell.Relationship, KindRouteMap, nil, clauses, false); err != nil {
			return err
		}
	}
	return nil
}

func normalizeList(in PrefixListInput) (*models.PeeringPrefixList, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Family = strings.TrimSpace(in.Family)
	in.Origin = strings.TrimSpace(in.Origin)
	in.ASSet = strings.TrimSpace(in.ASSet)
	if !ValidName(in.Name) {
		return nil, statusErr(400, "name must match ^[A-Za-z][A-Za-z0-9_-]{0,62}$")
	}
	if !validFamily(in.Family) {
		return nil, statusErr(400, "family must be ipv4 or ipv6")
	}
	if !validOrigin(in.Origin) {
		return nil, statusErr(400, "origin must be manual, irr, or rpki_manual")
	}
	if in.Origin == "irr" && in.ASSet == "" {
		return nil, statusErr(400, "as_set is required for an irr list")
	}
	if in.ASSet != "" && !asSetName.MatchString(in.ASSet) {
		return nil, statusErr(400, "as_set is not an RPSL name")
	}
	if in.MaxLen == 0 {
		in.MaxLen = defaultMaxLen(in.Family)
	}
	ceil := familyMaxLen(in.Family)
	if in.MaxLen < 1 || in.MaxLen > ceil {
		return nil, statusErrf(400, "max_len must be 1..%d", ceil)
	}
	return &models.PeeringPrefixList{
		Name:   in.Name,
		Family: in.Family,
		Origin: in.Origin,
		ASSet:  in.ASSet,
		MaxLen: in.MaxLen,
	}, nil
}

func normalizeMap(in RouteMapInput) (*models.PeeringRouteMap, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Family = strings.TrimSpace(in.Family)
	if !ValidName(in.Name) {
		return nil, statusErr(400, "name must match ^[A-Za-z][A-Za-z0-9_-]{0,62}$")
	}
	if !validFamily(in.Family) {
		return nil, statusErr(400, "family must be ipv4 or ipv6")
	}
	return &models.PeeringRouteMap{Name: in.Name, Family: in.Family}, nil
}

func parseEntries(row *models.PeeringPrefixList, inputs []EntryInput) ([]parsedEntry, error) {
	out := make([]parsedEntry, 0, len(inputs))
	seenSeq := map[int]bool{}
	seenPrefix := map[string]bool{}
	for _, in := range inputs {
		if err := validSeq(in.Seq); err != nil {
			return nil, err
		}
		if seenSeq[in.Seq] {
			return nil, statusErr(400, "duplicate seq")
		}
		seenSeq[in.Seq] = true
		p, err := ParseFilterPrefix(in.Prefix, row.Family)
		if err != nil {
			return nil, err
		}
		if err := RejectIfTooSpecific(p, row.MaxLen); err != nil {
			return nil, err
		}
		if p.Bits() == 0 {
			return nil, statusErr(400, "default route is not accepted")
		}
		if err := validLengthBound(p, in.GE, in.LE, row.MaxLen); err != nil {
			return nil, err
		}
		key := p.String() + "|" + canonLen(in.GE) + "|" + canonLen(in.LE)
		if seenPrefix[key] {
			return nil, statusErr(400, "duplicate prefix")
		}
		seenPrefix[key] = true
		out = append(out, parsedEntry{prefix: p.String(), bits: p.Bits(), ge: in.GE, le: in.LE, seq: in.Seq})
	}
	return out, nil
}

func parseClauses(db *gorm.DB, row *models.PeeringRouteMap, inputs []ClauseInput) ([]parsedClause, error) {
	out := make([]parsedClause, 0, len(inputs))
	seenSeq := map[int]bool{}
	for _, in := range inputs {
		if err := validSeq(in.Seq); err != nil {
			return nil, err
		}
		if seenSeq[in.Seq] {
			return nil, statusErr(400, "duplicate seq")
		}
		seenSeq[in.Seq] = true
		action := strings.TrimSpace(in.Action)
		if action != "permit" && action != "deny" {
			return nil, statusErr(400, "action must be permit or deny")
		}
		if in.MatchPrefixListID != nil {
			list, err := getList(db, *in.MatchPrefixListID)
			if err != nil {
				return nil, err
			}
			if list.Family != row.Family {
				return nil, statusErr(400, "match prefix-list family does not match the route-map")
			}
		}
		if in.SetPrepend != nil && (*in.SetPrepend < 0 || *in.SetPrepend > 8) {
			return nil, statusErr(400, "set_prepend must be 0..8")
		}
		if in.SetLocalPref != nil && *in.SetLocalPref < 0 {
			return nil, statusErr(400, "set_local_pref must be >= 0")
		}
		comm := strings.TrimSpace(in.SetCommunity)
		if err := validCommunity(comm); err != nil {
			return nil, err
		}
		out = append(out, parsedClause{
			seq: in.Seq, action: action, matchID: in.MatchPrefixListID,
			local: in.SetLocalPref, prepend: in.SetPrepend, comm: comm,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out, nil
}

func getList(db *gorm.DB, id uint) (*models.PeeringPrefixList, error) {
	var row models.PeeringPrefixList
	if err := db.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, statusErr(404, "prefix-list not found")
		}
		return nil, err
	}
	return &row, nil
}

func getMap(db *gorm.DB, id uint) (*models.PeeringRouteMap, error) {
	var row models.PeeringRouteMap
	if err := db.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, statusErr(404, "route-map not found")
		}
		return nil, err
	}
	return &row, nil
}

func loadClauses(db *gorm.DB, id uint) ([]models.PeeringRouteMapClause, error) {
	var rows []models.PeeringRouteMapClause
	err := db.Where("route_map_id = ?", id).Order("seq, id").Find(&rows).Error
	return rows, err
}

func assertUnreferenced(db *gorm.DB, kind string, id uint) error {
	checks := []struct {
		model any
		query string
		args  []any
	}{
		{&models.PeeringRelationshipPolicy{}, "object_kind = ? AND object_id = ?", []any{kind, id}},
		{&models.PeeringIX{}, "(import_policy_kind = ? AND import_policy_id = ?) OR (export_policy_kind = ? AND export_policy_id = ?)", []any{kind, id, kind, id}},
		{&models.PeeringGroup{}, "(import_policy_kind = ? AND import_policy_id = ?) OR (export_policy_kind = ? AND export_policy_id = ?)", []any{kind, id, kind, id}},
		{&models.PeeringSession{}, "(import_policy_kind = ? AND import_policy_id = ?) OR (export_policy_kind = ? AND export_policy_id = ?)", []any{kind, id, kind, id}},
	}
	for _, c := range checks {
		var n int64
		if err := db.Model(c.model).Where(c.query, c.args...).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return statusErr(409, "object is still referenced")
		}
	}
	if kind == KindPrefixList {
		var n int64
		if err := db.Model(&models.PeeringRouteMapClause{}).Where("match_prefix_list_id = ?", id).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return statusErr(409, "object is still referenced")
		}
		if err := db.Model(&models.PeeringSpoofACL{}).Where("prefix_list_id = ?", id).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return statusErr(409, "object is still referenced")
		}
	}
	return nil
}

func conflict(err error, msg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return statusErr(409, msg)
	}
	s := err.Error()
	if strings.Contains(s, "UNIQUE constraint") || strings.Contains(s, "duplicate key") {
		return statusErr(409, msg)
	}
	return err
}
