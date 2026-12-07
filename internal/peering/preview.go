package peering

import (
	"errors"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

const (
	asnCheckSkipped = "skipped"

	// maxPrefixNote is the RFC 7454 sentence. It stays in the preview JSON
	// and is never a comment line in the command slice.
	maxPrefixNote = "Max-prefix is not a substitute for a prefix filter."

	implicitDenyNote = "a prefix-list denies every NLRI it does not permit; on a transit session that blackholes the rest of the DFZ."

	neighborsNote = "Neighbors factum2 does not own stay in the BGP process."
)

// PreviewInput is the preview request. DeletedNeighbors is how a later
// apply asks for `no neighbor`. A normal preview leaves it empty.
// CheckASN is handled by the HTTP layer; this function does not dial.
type PreviewInput struct {
	AcknowledgeTransitFilter bool
	DeletedNeighbors         []string
}

// Preview is the command slice apply will push, plus the notes that are
// not commands. Commands includes `password 0` when a secret is set.
type Preview struct {
	Commands            []string     `json:"commands"`
	ASNCheck            string       `json:"asn_check"`
	MaxPrefixNote       string       `json:"max_prefix_note"`
	IXLanPermitsDropped []string     `json:"ix_lan_permits_dropped"`
	IXLanDenies         []string     `json:"ix_lan_denies"`
	ImplicitDeny        bool         `json:"implicit_deny"`
	ImplicitDenyNote    string       `json:"implicit_deny_note,omitempty"`
	NeighborsNote       string       `json:"neighbors_note"`
	DeviceID            uint         `json:"-"`
	DeviceName          string       `json:"-"`
	VRF                 string       `json:"-"`
	ProcessASN          int64        `json:"-"`
	Targets             []PushTarget `json:"-"`
	Secrets             []string     `json:"-"`
	SessionIDs          []uint       `json:"-"`
}

// PushTarget is one prefix-list, route-map, or edge ACL this plan rendered.
// Apply marks those device rows. Preview JSON does not include it.
type PushTarget struct {
	Kind string
	ID   uint
}

// PreviewSession builds the plan for one session. Shared prefix-lists use
// the full IX-LAN union, not only this session's LAN.
func PreviewSession(db *gorm.DB, id uint, in PreviewInput) (*Preview, error) {
	session, err := GetSession(db, id)
	if err != nil {
		return nil, err
	}
	if !session.Enabled {
		return nil, statusErr(400, "session is disabled")
	}
	table, err := GetTable(db, session.TableID)
	if err != nil {
		return nil, err
	}
	return previewTable(db, table, []models.PeeringSession{*session}, in)
}

// PreviewTable builds one device plan for every enabled session on the table.
func PreviewTable(db *gorm.DB, id uint, in PreviewInput) (*Preview, error) {
	table, err := GetTable(db, id)
	if err != nil {
		return nil, err
	}
	var sessions []models.PeeringSession
	err = db.Where("table_id = ? AND enabled = ?", table.ID, true).Order("peer_ip4, peer_ip6, id").Find(&sessions).Error
	if err != nil {
		return nil, err
	}
	return previewTable(db, table, sessions, in)
}

// ClassifyBGPConfig reads top-level `router bgp <asn>` lines. Zero blocks
// means the process is being created. One matching ASN is ok.
func ClassifyBGPConfig(processASN int64, config string) (string, error) {
	var asns []int64
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if !strings.HasPrefix(line, "router bgp ") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "router bgp "))
		if len(fields) == 0 {
			return "", statusErr(400, "bgp asn check unavailable")
		}
		n, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || n < 1 {
			return "", statusErr(400, "bgp asn check unavailable")
		}
		asns = append(asns, n)
	}
	switch len(asns) {
	case 0:
		return "ok", nil
	case 1:
		if asns[0] != processASN {
			return "", statusErr(400, "bgp process asn mismatch")
		}
		return "ok", nil
	default:
		return "", statusErr(400, "multiple bgp processes")
	}
}

type resolvedSession struct {
	session    models.PeeringSession
	group      *models.PeeringGroup
	ix         *models.PeeringIX
	table      models.PeeringTable
	family     string
	peer       string
	localAS    int64
	groupLocal int64
	eff        Effective
}

type previewWorld struct {
	sessions []resolvedSession
	lists    map[uint]models.PeeringPrefixList
	entries  map[uint][]models.PeeringPrefixEntry
	maps     map[uint]models.PeeringRouteMap
	clauses  map[uint][]models.PeeringRouteMapClause
	lans     []models.PeeringIXLAN
	acls     []models.PeeringSpoofACL
	pnis     map[uint]models.PeeringPNI
	ifaces   map[uint]models.Interface
}

func previewTable(db *gorm.DB, table *models.PeeringTable, selected []models.PeeringSession, in PreviewInput) (*Preview, error) {
	world, err := loadPreviewWorld(db)
	if err != nil {
		return nil, err
	}
	device, processASN, platform, err := loadDevicePlan(db, table)
	if err != nil {
		return nil, err
	}
	if _, err := LookupCLI(db, ObjectBGP, platform); err != nil {
		return nil, cliStatus(err)
	}
	var chosen []resolvedSession
	for i := range selected {
		matches := findResolved(world.sessions, selected[i].ID)
		if len(matches) == 0 {
			return nil, statusErr(400, "session needs an ix attachment")
		}
		for _, rs := range matches {
			if err := validateResolved(world, rs, in.AcknowledgeTransitFilter); err != nil {
				return nil, err
			}
			chosen = append(chosen, rs)
		}
	}
	deleted := normalizeDeleted(in.DeletedNeighbors)
	out := &Preview{
		Commands:            []string{},
		ASNCheck:            asnCheckSkipped,
		MaxPrefixNote:       maxPrefixNote,
		IXLanPermitsDropped: []string{},
		IXLanDenies:         []string{},
		NeighborsNote:       neighborsNote,
		DeviceID:            device.ID,
		DeviceName:          device.Name,
		VRF:                 table.VRFName,
		ProcessASN:          processASN,
	}
	filterLists, lansByList := inboundFilters(world)
	listIDs, mapIDs, aclIDs := selectedObjects(chosen, deleted, world)
	for _, id := range mapIDs {
		if transitInbound(world, id) {
			if err := guardRouteMap(world, id, filterLists); err != nil {
				return nil, err
			}
		}
	}
	for _, id := range listIDs {
		view, dropped, denies, ok, err := buildPrefixView(world, id, filterLists, lansByList)
		if err != nil {
			return nil, err
		}
		out.IXLanPermitsDropped = append(out.IXLanPermitsDropped, dropped...)
		out.IXLanDenies = append(out.IXLanDenies, denies...)
		if !ok {
			continue
		}
		lines, err := RenderCLI(db, ObjectPrefixList, platform, view, objectPushed(db, device.ID, KindPrefixList, id))
		if err != nil {
			return nil, cliStatus(err)
		}
		out.Commands = append(out.Commands, lines...)
		out.Targets = append(out.Targets, PushTarget{Kind: KindPrefixList, ID: id})
	}
	out.IXLanPermitsDropped = uniqueSorted(out.IXLanPermitsDropped)
	out.IXLanDenies = uniqueSorted(out.IXLanDenies)
	for _, id := range mapIDs {
		view, err := buildRouteMapView(world, id)
		if err != nil {
			return nil, err
		}
		lines, err := RenderCLI(db, ObjectRouteMap, platform, view, objectPushed(db, device.ID, KindRouteMap, id))
		if err != nil {
			return nil, cliStatus(err)
		}
		out.Commands = append(out.Commands, lines...)
		out.Targets = append(out.Targets, PushTarget{Kind: KindRouteMap, ID: id})
	}
	for _, id := range aclIDs {
		view, err := buildEdgeView(world, id)
		if err != nil {
			return nil, err
		}
		lines, err := RenderCLI(db, ObjectEdgeACL, platform, view, objectPushed(db, device.ID, KindSpoofACL, id))
		if err != nil {
			return nil, cliStatus(err)
		}
		out.Commands = append(out.Commands, lines...)
		out.Targets = append(out.Targets, PushTarget{Kind: KindSpoofACL, ID: id})
	}
	plan := buildBGPPlan(table, processASN, chosen, deleted)
	if len(plan.Neighbors) > 0 || len(plan.DeletedNeighbors) > 0 {
		lines, err := RenderCLI(db, ObjectBGP, platform, plan, len(plan.DeletedNeighbors) > 0)
		if err != nil {
			return nil, cliStatus(err)
		}
		out.Commands = append(out.Commands, lines...)
	}
	for _, rs := range chosen {
		if _, drop := deleted[rs.peer]; drop {
			continue
		}
		if rs.eff.Relationship == "transit" && rs.eff.Import.Kind == KindPrefixList {
			out.ImplicitDeny = true
			out.ImplicitDenyNote = implicitDenyNote
		}
	}
	out.Secrets = collectSecrets(chosen)
	out.SessionIDs = remainingSessionIDs(chosen, deleted)
	if len(out.Commands) == 0 {
		return nil, statusErr(400, "empty command list")
	}
	return out, nil
}

func cliStatus(err error) error {
	var miss *MissingCLIError
	if errors.As(err, &miss) {
		return statusErr(400, miss.Error())
	}
	return err
}

func loadDevicePlan(db *gorm.DB, table *models.PeeringTable) (*models.Device, int64, string, error) {
	var device models.Device
	if err := db.First(&device, table.DeviceID).Error; err != nil {
		return nil, 0, "", notFound(err, "device not found")
	}
	var router models.PeeringRouter
	err := db.Where("device_id = ?", device.ID).First(&router).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, "", statusErr(400, "no peering router for this device")
		}
		return nil, 0, "", err
	}
	local, err := GetLocalAS(db, router.LocalASID)
	if err != nil {
		return nil, 0, "", err
	}
	return &device, local.ASN, cfgmgmt.NormalizePlatform(device.Platform), nil
}

func asnOf(asns map[uint]int64, id *uint) int64 {
	if id == nil || *id == 0 {
		return 0
	}
	return asns[*id]
}

func loadPreviewWorld(db *gorm.DB) (*previewWorld, error) {
	var sessions []models.PeeringSession
	if err := db.Find(&sessions).Error; err != nil {
		return nil, err
	}
	var policies []models.PeeringRelationshipPolicy
	if err := db.Find(&policies).Error; err != nil {
		return nil, err
	}
	groups := map[uint]models.PeeringGroup{}
	tables := map[uint]models.PeeringTable{}
	ixs := map[uint]models.PeeringIX{}
	if len(sessions) > 0 {
		var err error
		groups, tables, ixs, err = loadResolveRows(db, sessions)
		if err != nil {
			return nil, err
		}
	}
	world := &previewWorld{
		lists:   map[uint]models.PeeringPrefixList{},
		entries: map[uint][]models.PeeringPrefixEntry{},
		maps:    map[uint]models.PeeringRouteMap{},
		clauses: map[uint][]models.PeeringRouteMapClause{},
		pnis:    map[uint]models.PeeringPNI{},
		ifaces:  map[uint]models.Interface{},
	}
	var lists []models.PeeringPrefixList
	if err := db.Find(&lists).Error; err != nil {
		return nil, err
	}
	listFamily := map[uint]string{}
	for i := range lists {
		world.lists[lists[i].ID] = lists[i]
		listFamily[lists[i].ID] = lists[i].Family
	}
	var locals []models.PeeringLocalAS
	if err := db.Find(&locals).Error; err != nil {
		return nil, err
	}
	asns := map[uint]int64{}
	for i := range locals {
		asns[locals[i].ID] = locals[i].ASN
	}
	for i := range sessions {
		s := sessions[i]
		var group *models.PeeringGroup
		if s.GroupID != nil {
			if g, ok := groups[*s.GroupID]; ok {
				gg := g
				group = &gg
			}
		}
		var ix *models.PeeringIX
		if row, ok := ixs[s.ID]; ok {
			xx := row
			ix = &xx
		}
		table, ok := tables[s.TableID]
		if !ok {
			continue
		}
		eff := ResolveFamilies(s, group, ix, policies, func(kind string, id uint) string {
			if kind != KindPrefixList {
				return ""
			}
			return listFamily[id]
		})
		localAS := asnOf(asns, s.LocalASID)
		groupLocal := int64(0)
		if group != nil {
			groupLocal = asnOf(asns, group.LocalASID)
		}
		if localAS == 0 {
			localAS = groupLocal
		}
		addPeer := func(family, peer string, in, out PolicyHit) {
			if peer == "" {
				return
			}
			one := eff
			one.Import = in
			one.Export = out
			world.sessions = append(world.sessions, resolvedSession{
				session:    s,
				group:      group,
				ix:         ix,
				table:      table,
				family:     family,
				peer:       peer,
				localAS:    localAS,
				groupLocal: groupLocal,
				eff:        one,
			})
		}
		addPeer("ipv4", s.PeerIP4, eff.Import4, eff.Export4)
		addPeer("ipv6", s.PeerIP6, eff.Import6, eff.Export6)
	}
	var entries []models.PeeringPrefixEntry
	if err := db.Order("seq, id").Find(&entries).Error; err != nil {
		return nil, err
	}
	for i := range entries {
		world.entries[entries[i].ListID] = append(world.entries[entries[i].ListID], entries[i])
	}
	var maps []models.PeeringRouteMap
	if err := db.Find(&maps).Error; err != nil {
		return nil, err
	}
	for i := range maps {
		world.maps[maps[i].ID] = maps[i]
	}
	var clauses []models.PeeringRouteMapClause
	if err := db.Order("seq, id").Find(&clauses).Error; err != nil {
		return nil, err
	}
	for i := range clauses {
		world.clauses[clauses[i].RouteMapID] = append(world.clauses[clauses[i].RouteMapID], clauses[i])
	}
	if err := db.Find(&world.lans).Error; err != nil {
		return nil, err
	}
	if err := db.Find(&world.acls).Error; err != nil {
		return nil, err
	}
	var pnis []models.PeeringPNI
	if err := db.Find(&pnis).Error; err != nil {
		return nil, err
	}
	for i := range pnis {
		world.pnis[pnis[i].ID] = pnis[i]
	}
	var ifaces []models.Interface
	if err := db.Find(&ifaces).Error; err != nil {
		return nil, err
	}
	for i := range ifaces {
		world.ifaces[ifaces[i].ID] = ifaces[i]
	}
	return world, nil
}

func findResolved(rows []resolvedSession, id uint) []resolvedSession {
	var out []resolvedSession
	for i := range rows {
		if rows[i].session.ID == id {
			out = append(out, rows[i])
		}
	}
	return out
}

func validateResolved(world *previewWorld, rs resolvedSession, acknowledge bool) error {
	if rs.session.Kind == "ix" && rs.ix == nil {
		return statusErr(400, "session needs an ix attachment")
	}
	if !validRelationship(rs.eff.Relationship) {
		return statusErr(400, "relationship is required")
	}
	if rs.eff.RemoteASN == nil || *rs.eff.RemoteASN == 0 {
		return statusErr(400, "remote asn is required")
	}
	if rs.eff.Multihop {
		return statusErr(400, "multihop is not rendered in v1")
	}
	if rs.eff.Import.Kind == "" || rs.eff.Import.ID == 0 {
		return statusErr(400, "inbound object is required")
	}
	if rs.eff.Export.Kind == "" || rs.eff.Export.ID == 0 {
		return statusErr(400, "outbound object is required")
	}
	if err := policyFamily(world, rs.eff.Import, rs.family); err != nil {
		return err
	}
	if err := policyFamily(world, rs.eff.Export, rs.family); err != nil {
		return err
	}
	return checkImportShape(world, rs, acknowledge)
}

func policyFamily(world *previewWorld, hit PolicyHit, family string) error {
	switch hit.Kind {
	case KindPrefixList:
		row, ok := world.lists[hit.ID]
		if !ok {
			return statusErr(404, "prefix-list not found")
		}
		if row.Family != family {
			return statusErr(400, "policy family does not match")
		}
	case KindRouteMap:
		if _, ok := world.maps[hit.ID]; !ok {
			return statusErr(404, "route-map not found")
		}
	default:
		return statusErr(400, "object_kind must be prefix_list or route_map")
	}
	return nil
}

func checkImportShape(world *previewWorld, rs resolvedSession, acknowledge bool) error {
	switch rs.eff.Import.Kind {
	case KindPrefixList:
		parsed, err := parsedList(world, rs.eff.Import.ID)
		if err != nil {
			return err
		}
		return checkInbound(rs.eff.Relationship, KindPrefixList, parsed, nil, acknowledge)
	case KindRouteMap:
		parsed := parsedClauses(world.clauses[rs.eff.Import.ID])
		return checkInbound(rs.eff.Relationship, KindRouteMap, nil, parsed, false)
	default:
		return statusErr(400, "inbound object is required")
	}
}

func parsedList(world *previewWorld, id uint) ([]parsedEntry, error) {
	row, ok := world.lists[id]
	if !ok {
		return nil, statusErr(404, "prefix-list not found")
	}
	out := make([]parsedEntry, 0, len(world.entries[id]))
	for _, e := range world.entries[id] {
		p, err := ParseFilterPrefix(e.Prefix, row.Family)
		if err != nil {
			return nil, err
		}
		out = append(out, parsedEntry{prefix: p.String(), bits: p.Bits(), ge: e.GE, le: e.LE, seq: e.Seq})
	}
	return out, nil
}

func parsedClauses(rows []models.PeeringRouteMapClause) []parsedClause {
	out := make([]parsedClause, len(rows))
	for i, c := range rows {
		out[i] = parsedClause{seq: c.Seq, action: c.Action, matchID: c.MatchPrefixListID}
	}
	return out
}

func inboundFilters(world *previewWorld) (map[uint]struct{}, map[uint][]netip.Prefix) {
	lists := map[uint]struct{}{}
	lans := map[uint][]netip.Prefix{}
	seen := map[string]struct{}{}
	for _, rs := range world.sessions {
		for _, id := range filterListIDs(rs, world.clauses) {
			lists[id] = struct{}{}
			if rs.session.Kind != "ix" || rs.ix == nil {
				continue
			}
			row, ok := world.lists[id]
			if !ok || row.Family != rs.family {
				continue
			}
			for _, lan := range lanPrefixes(world.lans, rs.ix.ID, row.Family) {
				key := strconv.FormatUint(uint64(id), 10) + " " + lan.String()
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				lans[id] = append(lans[id], lan)
			}
		}
	}
	for id := range lans {
		sort.Slice(lans[id], func(i, j int) bool { return lans[id][i].String() < lans[id][j].String() })
	}
	return lists, lans
}

func filterListIDs(rs resolvedSession, clauses map[uint][]models.PeeringRouteMapClause) []uint {
	hit := rs.eff.Import
	if hit.Kind == KindPrefixList && hit.ID != 0 {
		return []uint{hit.ID}
	}
	if hit.Kind != KindRouteMap || (rs.eff.Relationship != "customer" && rs.eff.Relationship != "peer") {
		return nil
	}
	var ids []uint
	seen := map[uint]struct{}{}
	for _, c := range clauses[hit.ID] {
		if c.Action != "permit" || c.MatchPrefixListID == nil {
			continue
		}
		id := *c.MatchPrefixListID
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func lanPrefixes(rows []models.PeeringIXLAN, ixID uint, family string) []netip.Prefix {
	var out []netip.Prefix
	for _, row := range rows {
		if row.IXID != ixID {
			continue
		}
		raw := row.Prefix4
		if family == "ipv6" {
			raw = row.Prefix6
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		p, err := ParseFilterPrefix(raw, family)
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

func transitInbound(world *previewWorld, mapID uint) bool {
	for _, rs := range world.sessions {
		if rs.eff.Relationship == "transit" && rs.eff.Import.Kind == KindRouteMap && rs.eff.Import.ID == mapID {
			return true
		}
	}
	return false
}

func guardRouteMap(world *previewWorld, mapID uint, filters map[uint]struct{}) error {
	if _, ok := world.maps[mapID]; !ok {
		return statusErr(404, "route-map not found")
	}
	lans := mapLans(world, mapID)
	if len(lans) == 0 {
		return nil
	}
	clauses := world.clauses[mapID]
	if len(clauses) == 0 {
		return statusErr(400, "ix lan deny missing")
	}
	last := clauses[len(clauses)-1]
	if last.Action != "permit" || last.MatchPrefixListID != nil {
		return statusErr(400, "transit inbound route-map must end in permit all")
	}
	for _, c := range clauses[:len(clauses)-1] {
		if c.Action != "deny" || c.MatchPrefixListID == nil {
			continue
		}
		id := *c.MatchPrefixListID
		if _, filter := filters[id]; filter {
			return statusErr(400, "ix lan guard list is also an inbound filter")
		}
		parsed, err := parsedList(world, id)
		if err != nil {
			return err
		}
		if coversAll(parsed, lans) {
			return nil
		}
	}
	return statusErr(400, "ix lan deny missing")
}

func mapLans(world *previewWorld, mapID uint) []netip.Prefix {
	seen := map[string]struct{}{}
	var out []netip.Prefix
	for _, rs := range world.sessions {
		if rs.eff.Import.Kind != KindRouteMap || rs.eff.Import.ID != mapID || rs.ix == nil {
			continue
		}
		for _, lan := range lanPrefixes(world.lans, rs.ix.ID, rs.family) {
			if _, ok := seen[lan.String()]; ok {
				continue
			}
			seen[lan.String()] = struct{}{}
			out = append(out, lan)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

func coversAll(entries []parsedEntry, lans []netip.Prefix) bool {
	for _, lan := range lans {
		if !guardCoversLan(entries, lan) {
			return false
		}
	}
	return true
}

func selectedObjects(chosen []resolvedSession, deleted map[string]struct{}, world *previewWorld) (lists, maps, acls []uint) {
	listSet := map[uint]struct{}{}
	mapSet := map[uint]struct{}{}
	for _, rs := range chosen {
		if _, drop := deleted[rs.peer]; drop {
			continue
		}
		addHit(rs.eff.Import, listSet, mapSet)
		addHit(rs.eff.Export, listSet, mapSet)
	}
	for id := range mapSet {
		for _, c := range world.clauses[id] {
			if c.MatchPrefixListID != nil {
				listSet[*c.MatchPrefixListID] = struct{}{}
			}
		}
	}
	aclSet := map[uint]struct{}{}
	for _, rs := range chosen {
		if _, drop := deleted[rs.peer]; drop {
			continue
		}
		if rs.session.Kind != "pni" || rs.session.PNIID == nil {
			continue
		}
		for _, acl := range world.acls {
			if acl.PNIID == *rs.session.PNIID && acl.Kind == "edge" && acl.Family == rs.family {
				aclSet[acl.ID] = struct{}{}
			}
		}
	}
	return sortedIDs(world, listSet, true), sortedIDs(world, mapSet, false), sortedACL(world, aclSet)
}

func addHit(hit PolicyHit, lists, maps map[uint]struct{}) {
	switch hit.Kind {
	case KindPrefixList:
		if hit.ID != 0 {
			lists[hit.ID] = struct{}{}
		}
	case KindRouteMap:
		if hit.ID != 0 {
			maps[hit.ID] = struct{}{}
		}
	}
}

func sortedIDs(world *previewWorld, set map[uint]struct{}, lists bool) []uint {
	out := make([]uint, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := "", ""
		if lists {
			ni, nj = world.lists[out[i]].Name, world.lists[out[j]].Name
		} else {
			ni, nj = world.maps[out[i]].Name, world.maps[out[j]].Name
		}
		if ni != nj {
			return ni < nj
		}
		return out[i] < out[j]
	})
	return out
}

func sortedACL(world *previewWorld, set map[uint]struct{}) []uint {
	out := make([]uint, 0, len(set))
	names := map[uint]string{}
	for _, acl := range world.acls {
		names[acl.ID] = acl.Name
	}
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool {
		if names[out[i]] != names[out[j]] {
			return names[out[i]] < names[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}

func buildPrefixView(world *previewWorld, id uint, filters map[uint]struct{}, lansByList map[uint][]netip.Prefix) (PrefixList, []string, []string, bool, error) {
	row, ok := world.lists[id]
	if !ok {
		return PrefixList{}, nil, nil, false, statusErr(404, "prefix-list not found")
	}
	_, isFilter := filters[id]
	lans := lansByList[id]
	var dropped []string
	var kept []models.PeeringPrefixEntry
	permits := 0
	for _, e := range world.entries[id] {
		p, err := ParseFilterPrefix(e.Prefix, row.Family)
		if err != nil {
			return PrefixList{}, nil, nil, false, err
		}
		if isFilter && p.Bits() == 0 {
			return PrefixList{}, nil, nil, false, statusErr(400, "default route is not accepted")
		}
		permits++
		if isFilter && acceptsAny(p, e.GE, e.LE, lans) {
			dropped = append(dropped, p.String())
			continue
		}
		kept = append(kept, e)
	}
	if isFilter && permits > 0 && len(kept) == 0 {
		return PrefixList{}, nil, nil, false, statusErr(400, "ix lan filter removed every permit")
	}
	if len(kept) == 0 {
		return PrefixList{}, dropped, nil, false, nil
	}
	denyN := 0
	var denies []string
	var viewEntries []PrefixEntry
	if isFilter {
		denyN = len(lans)
		for i, lan := range lans {
			viewEntries = append(viewEntries, PrefixEntry{
				Seq:    10 * (i + 1),
				Action: "deny",
				Prefix: lan.String(),
				LE:     familyMaxLen(row.Family),
			})
			denies = append(denies, lan.String())
		}
	}
	seq := 10 * (denyN + 1)
	for _, e := range kept {
		p, err := ParseFilterPrefix(e.Prefix, row.Family)
		if err != nil {
			return PrefixList{}, nil, nil, false, err
		}
		if seq > seqMax {
			return PrefixList{}, nil, nil, false, statusErr(400, "prefix-list seq exceeds 999999")
		}
		viewEntries = append(viewEntries, PrefixEntry{
			Seq:    seq,
			Action: "permit",
			Prefix: p.String(),
			GE:     intOrZero(e.GE),
			LE:     intOrZero(e.LE),
		})
		seq += 10
	}
	return PrefixList{Name: row.Name, Family: row.Family, Entries: viewEntries}, dropped, denies, true, nil
}

func acceptsAny(prefix netip.Prefix, ge, le *int, lans []netip.Prefix) bool {
	for _, lan := range lans {
		if PermitAcceptsLanNLRI(prefix, ge, le, lan) {
			return true
		}
	}
	return false
}

func buildRouteMapView(world *previewWorld, id uint) (RouteMap, error) {
	row, ok := world.maps[id]
	if !ok {
		return RouteMap{}, statusErr(404, "route-map not found")
	}
	clauses := append([]models.PeeringRouteMapClause(nil), world.clauses[id]...)
	sort.Slice(clauses, func(i, j int) bool {
		if clauses[i].Seq != clauses[j].Seq {
			return clauses[i].Seq < clauses[j].Seq
		}
		return clauses[i].ID < clauses[j].ID
	})
	view := RouteMap{Name: row.Name}
	for _, c := range clauses {
		item := RouteMapClause{Action: c.Action, Seq: c.Seq}
		if c.MatchPrefixListID != nil {
			list, ok := world.lists[*c.MatchPrefixListID]
			if !ok {
				return RouteMap{}, statusErr(404, "prefix-list not found")
			}
			item.MatchPrefixList = list.Name
			item.Family = list.Family
		}
		view.Clauses = append(view.Clauses, item)
	}
	return view, nil
}

func buildEdgeView(world *previewWorld, id uint) (EdgeACL, error) {
	var acl models.PeeringSpoofACL
	found := false
	for i := range world.acls {
		if world.acls[i].ID == id {
			acl = world.acls[i]
			found = true
			break
		}
	}
	if !found {
		return EdgeACL{}, statusErr(404, "spoof acl not found")
	}
	pni, ok := world.pnis[acl.PNIID]
	if !ok {
		return EdgeACL{}, statusErr(404, "pni not found")
	}
	iface := world.ifaces[pni.InterfaceID]
	view := EdgeACL{
		Name:      acl.Name,
		Family:    acl.Family,
		Endpoint:  pniPeer(&pni, acl.Family),
		Interface: iface.Name,
	}
	for _, e := range world.entries[acl.PrefixListID] {
		p, err := ParseFilterPrefix(e.Prefix, acl.Family)
		if err != nil {
			return EdgeACL{}, err
		}
		view.Sources = append(view.Sources, ACLSource{Source: p.String()})
	}
	return view, nil
}

func buildBGPPlan(table *models.PeeringTable, processASN int64, chosen []resolvedSession, deleted map[string]struct{}) BGPPlan {
	var rows []resolvedSession
	for _, rs := range chosen {
		if _, drop := deleted[rs.peer]; drop {
			continue
		}
		rows = append(rows, rs)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].peer != rows[j].peer {
			return rows[i].peer < rows[j].peer
		}
		return rows[i].session.ID < rows[j].session.ID
	})
	plan := BGPPlan{ProcessASN: processASN, VRF: table.VRFName}
	var groups []BGPGroup
	seenGroup := map[uint]struct{}{}
	for _, rs := range rows {
		if rs.session.GroupID == nil || rs.group == nil {
			continue
		}
		if _, ok := seenGroup[*rs.session.GroupID]; ok {
			continue
		}
		seenGroup[*rs.session.GroupID] = struct{}{}
		remote := int64(0)
		if rs.group.RemoteASN != nil {
			remote = *rs.group.RemoteASN
		} else if rs.eff.RemoteASN != nil {
			remote = *rs.eff.RemoteASN
		}
		groups = append(groups, BGPGroup{
			Name:            rs.group.Name,
			RemoteAS:        remote,
			MD5:             rs.group.MD5Secret,
			LocalAS:         rs.groupLocal,
			GTSM:            rs.group.GTSMHops != nil,
			BFD:             boolPtr(rs.group.BFDEnabled),
			BFDTimers:       bfdTimers(rs.group.BFDMinTxMs, rs.group.BFDMinRxMs, rs.group.BFDMultiplier),
			GracefulRestart: boolPtr(rs.group.GracefulRestart),
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	plan.Groups = groups
	for _, rs := range rows {
		item := BGPNeighbor{
			ID:              rs.peer,
			RemoteAS:        *rs.eff.RemoteASN,
			MaxPrefix:       intOrZero(rs.session.MaxPrefix),
			LocalAS:         neighborLocalAS(rs),
			GTSM:            rs.eff.GTSMHops != nil,
			BFD:             boolPtr(rs.eff.BFDEnabled),
			GracefulRestart: boolPtr(rs.eff.GracefulRestart),
		}
		if rs.group != nil {
			item.Group = rs.group.Name
		}
		if !rs.session.MD5Clear && rs.session.MD5Secret != "" {
			item.MD5 = rs.session.MD5Secret
		}
		plan.Neighbors = append(plan.Neighbors, item)
	}
	for id := range deleted {
		plan.DeletedNeighbors = append(plan.DeletedNeighbors, BGPDeleted{ID: id})
	}
	sort.Slice(plan.DeletedNeighbors, func(i, j int) bool { return plan.DeletedNeighbors[i].ID < plan.DeletedNeighbors[j].ID })
	return plan
}

// neighborLocalAS is the session override. A group local-as is printed
// on the peer group, and EOS applies it to members that do not set their own.
func neighborLocalAS(rs resolvedSession) int64 {
	if rs.session.LocalASID == nil || *rs.session.LocalASID == 0 {
		return 0
	}
	if rs.group != nil && rs.group.LocalASID != nil && *rs.session.LocalASID == *rs.group.LocalASID {
		return 0
	}
	return rs.localAS
}

func bfdTimers(tx, rx, mult *int) string {
	if tx == nil || rx == nil || mult == nil {
		return ""
	}
	return strconv.Itoa(*tx) + " " + strconv.Itoa(*rx) + " " + strconv.Itoa(*mult)
}

func boolPtr(v *bool) bool {
	return v != nil && *v
}

func intOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func collectSecrets(chosen []resolvedSession) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(secret string) {
		if secret == "" {
			return
		}
		if _, ok := seen[secret]; ok {
			return
		}
		seen[secret] = struct{}{}
		out = append(out, secret)
	}
	for _, rs := range chosen {
		add(rs.session.MD5Secret)
		if rs.group != nil {
			add(rs.group.MD5Secret)
		}
	}
	sort.Strings(out)
	return out
}

func remainingSessionIDs(chosen []resolvedSession, deleted map[string]struct{}) []uint {
	seen := map[uint]struct{}{}
	var ids []uint
	for _, rs := range chosen {
		if _, drop := deleted[rs.peer]; drop {
			continue
		}
		if _, ok := seen[rs.session.ID]; ok {
			continue
		}
		seen[rs.session.ID] = struct{}{}
		ids = append(ids, rs.session.ID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func objectPushed(db *gorm.DB, deviceID uint, kind string, id uint) bool {
	var n int64
	err := db.Model(&models.PeeringDevicePush{}).
		Where("device_id = ? AND object_kind = ? AND object_id = ? AND state = ?", deviceID, kind, id, "pushed").
		Count(&n).Error
	return err == nil && n > 0
}

func normalizeDeleted(ids []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
