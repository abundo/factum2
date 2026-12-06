package peering

import (
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// PNIInput is one private interconnect for one address family.
type PNIInput struct {
	Name        string
	DeviceID    uint
	InterfaceID uint
	LocalIP     string
	PeerIP      string
	Family      string
	RemoteASN   *int64
	Enabled     *bool
}

// GroupInput is a peer group in one routing table. MD5Present reports
// whether the secret was in the request. An empty secret clears it.
type GroupInput struct {
	TableID         uint
	Name            string
	RemoteASN       *int64
	MD5Present      bool
	MD5Secret       string
	GTSMHops        *int
	BFDEnabled      *bool
	BFDMinTxMs      *int
	BFDMinRxMs      *int
	BFDMultiplier   *int
	ImportKind      string
	ImportID        *uint
	ExportKind      string
	ExportID        *uint
	GracefulRestart *bool
	GRRestartSec    *int
	GRStaleSec      *int
	Relationship    string
	Multihop        *bool
}

// SessionInput is one eBGP neighbor. A pushed session is not deleted here.
type SessionInput struct {
	TableID         uint
	GroupID         *uint
	Kind            string
	IXAttachmentID  *uint
	PNIID           *uint
	Family          string
	PeerIP          string
	RemoteASN       *int64
	MD5Present      bool
	MD5Secret       string
	MD5Clear        *bool
	GTSMHops        *int
	BFDEnabled      *bool
	BFDMinTxMs      *int
	BFDMinRxMs      *int
	BFDMultiplier   *int
	ImportKind      string
	ImportID        *uint
	ExportKind      string
	ExportID        *uint
	GracefulRestart *bool
	GRRestartSec    *int
	GRStaleSec      *int
	Relationship    string
	Multihop        *bool
	MaxPrefix       *int
	MaxPrefixSource string
	MaxPrefixAction string
	Enabled         *bool
	Description     string
}

// SpoofACLInput is an edge BCP 38 list for one PNI. Kind ix is rejected.
type SpoofACLInput struct {
	Name         string
	Kind         string
	PNIID        uint
	Family       string
	PrefixListID uint
}

// SessionFilter narrows a session list. Zero values are ignored.
type SessionFilter struct {
	DeviceID uint
	TableID  uint
	Kind     string
}

func ListPNIs(db *gorm.DB) ([]models.PeeringPNI, error) {
	var rows []models.PeeringPNI
	err := db.Order("name, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetPNI(db *gorm.DB, id uint) (*models.PeeringPNI, error) {
	var row models.PeeringPNI
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "pni not found")
	}
	return &row, nil
}

func CreatePNI(db *gorm.DB, in PNIInput) (*models.PeeringPNI, error) {
	row, err := fillPNI(db, models.PeeringPNI{}, in, 0)
	if err != nil {
		return nil, err
	}
	want := row.Enabled
	if err := db.Create(&row).Error; err != nil {
		return nil, err
	}
	if err := writeEnabled(db, &row, want); err != nil {
		return nil, err
	}
	return &row, nil
}

func UpdatePNI(db *gorm.DB, id uint, in PNIInput) (*models.PeeringPNI, error) {
	cur, err := GetPNI(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillPNI(db, *cur, in, id)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	if err := sessionsStillMatchPNI(db, &row); err != nil {
		return nil, err
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func DeletePNI(db *gorm.DB, id uint) error {
	if _, err := GetPNI(db, id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringSession{}, "pni_id = ?", id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringSpoofACL{}, "pni_id = ?", id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringPNI{}, id).Error
}

func fillPNI(db *gorm.DB, row models.PeeringPNI, in PNIInput, self uint) (models.PeeringPNI, error) {
	name := strings.TrimSpace(in.Name)
	if err := validLabel(name, 128); err != nil {
		return row, err
	}
	if !validFamily(in.Family) {
		return row, statusErr(400, "family is invalid")
	}
	if err := requireInterface(db, in.DeviceID, in.InterfaceID); err != nil {
		return row, err
	}
	if err := interfaceExclusive(db, in.InterfaceID, self, 0); err != nil {
		return row, err
	}
	local, err := parseHost(in.LocalIP, in.Family)
	if err != nil {
		return row, err
	}
	peer, err := parseHost(in.PeerIP, in.Family)
	if err != nil {
		return row, err
	}
	if local == peer {
		return row, statusErr(400, "local and peer address are the same")
	}
	if err := validOptASN(in.RemoteASN); err != nil {
		return row, err
	}
	row.Name = name
	row.DeviceID = in.DeviceID
	row.InterfaceID = in.InterfaceID
	row.LocalIP = local.String()
	row.PeerIP = peer.String()
	row.Family = in.Family
	row.RemoteASN = in.RemoteASN
	row.Enabled = flag(in.Enabled, true)
	return row, nil
}

func sessionsStillMatchPNI(db *gorm.DB, pni *models.PeeringPNI) error {
	var sessions []models.PeeringSession
	if err := db.Where("pni_id = ?", pni.ID).Find(&sessions).Error; err != nil {
		return err
	}
	for i := range sessions {
		table, err := GetTable(db, sessions[i].TableID)
		if err != nil {
			return err
		}
		if err := pniSessionOK(pni, table, sessions[i].Family, sessions[i].PeerIP, sessions[i].RemoteASN); err != nil {
			return err
		}
	}
	var acls []models.PeeringSpoofACL
	if err := db.Where("pni_id = ?", pni.ID).Find(&acls).Error; err != nil {
		return err
	}
	for i := range acls {
		if acls[i].Family != pni.Family {
			return statusErr(400, "family does not match the pni")
		}
	}
	return nil
}

func ListGroups(db *gorm.DB) ([]models.PeeringGroup, error) {
	var rows []models.PeeringGroup
	err := db.Order("name, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetGroup(db *gorm.DB, id uint) (*models.PeeringGroup, error) {
	var row models.PeeringGroup
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "group not found")
	}
	return &row, nil
}

func CreateGroup(db *gorm.DB, in GroupInput) (*models.PeeringGroup, error) {
	row, err := fillGroup(db, models.PeeringGroup{}, in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "group name is already used")
	}
	return &row, nil
}

func UpdateGroup(db *gorm.DB, id uint, in GroupInput) (*models.PeeringGroup, error) {
	cur, err := GetGroup(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillGroup(db, *cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	if !in.MD5Present {
		row.MD5Secret = cur.MD5Secret
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "group name is already used")
	}
	return &row, nil
}

func DeleteGroup(db *gorm.DB, id uint) error {
	if _, err := GetGroup(db, id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringSession{}, "group_id = ?", id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringGroup{}, id).Error
}

func fillGroup(db *gorm.DB, row models.PeeringGroup, in GroupInput) (models.PeeringGroup, error) {
	if _, err := GetTable(db, in.TableID); err != nil {
		return row, err
	}
	name := strings.TrimSpace(in.Name)
	if !ValidName(name) {
		return row, statusErr(400, "name is invalid")
	}
	if err := validOptASN(in.RemoteASN); err != nil {
		return row, err
	}
	if err := validGTSM(in.GTSMHops); err != nil {
		return row, err
	}
	if err := validKnob(in.BFDMinTxMs, "bfd_min_tx_ms"); err != nil {
		return row, err
	}
	if err := validKnob(in.BFDMinRxMs, "bfd_min_rx_ms"); err != nil {
		return row, err
	}
	if err := validKnob(in.BFDMultiplier, "bfd_multiplier"); err != nil {
		return row, err
	}
	if err := validKnob(in.GRRestartSec, "gr_restart_sec"); err != nil {
		return row, err
	}
	if err := validKnob(in.GRStaleSec, "gr_stale_sec"); err != nil {
		return row, err
	}
	if err := validOptionalRelationship(strings.TrimSpace(in.Relationship)); err != nil {
		return row, err
	}
	impKind, impID, err := normalizePolicy(db, in.ImportKind, in.ImportID, "")
	if err != nil {
		return row, err
	}
	expKind, expID, err := normalizePolicy(db, in.ExportKind, in.ExportID, "")
	if err != nil {
		return row, err
	}
	row.TableID = in.TableID
	row.Name = name
	if in.MD5Present {
		row.MD5Secret = in.MD5Secret
	}
	row.RemoteASN = in.RemoteASN
	row.GTSMHops = in.GTSMHops
	row.BFDEnabled = in.BFDEnabled
	row.BFDMinTxMs = in.BFDMinTxMs
	row.BFDMinRxMs = in.BFDMinRxMs
	row.BFDMultiplier = in.BFDMultiplier
	row.ImportPolicyKind = impKind
	row.ImportPolicyID = impID
	row.ExportPolicyKind = expKind
	row.ExportPolicyID = expID
	row.GracefulRestart = in.GracefulRestart
	row.GRRestartSec = in.GRRestartSec
	row.GRStaleSec = in.GRStaleSec
	row.Relationship = strings.TrimSpace(in.Relationship)
	row.Multihop = in.Multihop
	return row, nil
}

func ListSessions(db *gorm.DB, filter SessionFilter) ([]models.PeeringSession, error) {
	if filter.Kind != "" && filter.Kind != "ix" && filter.Kind != "pni" {
		return nil, statusErr(400, "session kind is invalid")
	}
	q := db.Model(&models.PeeringSession{}).Order("peer_ip, id")
	if filter.TableID != 0 {
		q = q.Where("peering_session.table_id = ?", filter.TableID)
	}
	if filter.Kind != "" {
		q = q.Where("peering_session.kind = ?", filter.Kind)
	}
	if filter.DeviceID != 0 {
		q = q.Joins("JOIN peering_table ON peering_table.id = peering_session.table_id").
			Where("peering_table.device_id = ?", filter.DeviceID)
	}
	var rows []models.PeeringSession
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return orEmpty(rows), nil
}

func GetSession(db *gorm.DB, id uint) (*models.PeeringSession, error) {
	var row models.PeeringSession
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "session not found")
	}
	return &row, nil
}

func CreateSession(db *gorm.DB, in SessionInput) (*models.PeeringSession, error) {
	row, err := fillSession(db, models.PeeringSession{PushState: "none"}, in)
	if err != nil {
		return nil, err
	}
	want := row.Enabled
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "session already exists")
	}
	if err := writeEnabled(db, &row, want); err != nil {
		return nil, err
	}
	if row.PushState == "" {
		row.PushState = "none"
	}
	return &row, nil
}

func UpdateSession(db *gorm.DB, id uint, in SessionInput) (*models.PeeringSession, error) {
	cur, err := GetSession(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillSession(db, *cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	row.PushState = cur.PushState
	row.PushedAt = cur.PushedAt
	row.LastError = cur.LastError
	row.PeeringDBNetixlan = cur.PeeringDBNetixlan
	if !in.MD5Present && (in.MD5Clear == nil || !*in.MD5Clear) {
		row.MD5Secret = cur.MD5Secret
		if in.MD5Clear == nil {
			row.MD5Clear = cur.MD5Clear
		}
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "session already exists")
	}
	return &row, nil
}

func DeleteSession(db *gorm.DB, id uint) error {
	row, err := GetSession(db, id)
	if err != nil {
		return err
	}
	if row.PushState == "pushed" {
		return statusErr(409, "session is pushed")
	}
	return db.Delete(&models.PeeringSession{}, id).Error
}

func fillSession(db *gorm.DB, row models.PeeringSession, in SessionInput) (models.PeeringSession, error) {
	table, err := GetTable(db, in.TableID)
	if err != nil {
		return row, err
	}
	kind := strings.TrimSpace(in.Kind)
	if kind != "ix" && kind != "pni" {
		return row, statusErr(400, "session kind is invalid")
	}
	if !validFamily(in.Family) {
		return row, statusErr(400, "family is invalid")
	}
	if err := validOptASN(in.RemoteASN); err != nil {
		return row, err
	}
	if err := validGTSM(in.GTSMHops); err != nil {
		return row, err
	}
	if err := validKnob(in.BFDMinTxMs, "bfd_min_tx_ms"); err != nil {
		return row, err
	}
	if err := validKnob(in.BFDMinRxMs, "bfd_min_rx_ms"); err != nil {
		return row, err
	}
	if err := validKnob(in.BFDMultiplier, "bfd_multiplier"); err != nil {
		return row, err
	}
	if err := validKnob(in.GRRestartSec, "gr_restart_sec"); err != nil {
		return row, err
	}
	if err := validKnob(in.GRStaleSec, "gr_stale_sec"); err != nil {
		return row, err
	}
	if err := validOptionalRelationship(strings.TrimSpace(in.Relationship)); err != nil {
		return row, err
	}
	if in.MaxPrefix != nil && *in.MaxPrefix < 1 {
		return row, statusErr(400, "max_prefix must be positive")
	}
	source, err := normToken(in.MaxPrefixSource, "manual", "max_prefix_source is invalid", "manual", "peeringdb")
	if err != nil {
		return row, err
	}
	action, err := normToken(in.MaxPrefixAction, "warning", "max_prefix_action is invalid", "warning", "shutdown")
	if err != nil {
		return row, err
	}
	if in.GroupID != nil {
		group, err := GetGroup(db, *in.GroupID)
		if err != nil {
			return row, err
		}
		if group.TableID != table.ID {
			return row, statusErr(400, "group is on another table")
		}
	}
	peer, err := parseHost(in.PeerIP, in.Family)
	if err != nil {
		return row, err
	}
	attID, pniID := in.IXAttachmentID, in.PNIID
	if attID != nil && *attID == 0 {
		attID = nil
	}
	if pniID != nil && *pniID == 0 {
		pniID = nil
	}
	if kind == "ix" {
		if pniID != nil {
			return row, statusErr(400, "ix session cannot reference a pni")
		}
		if attID == nil {
			return row, statusErr(400, "session needs an ix attachment")
		}
		att, err := GetIXAttachment(db, *attID)
		if err != nil {
			return row, err
		}
		lan, err := GetIXLAN(db, att.IXLANID)
		if err != nil {
			return row, err
		}
		if err := ixPeerOK(peer.String(), in.Family, lan, att, table.DeviceID); err != nil {
			return row, err
		}
	} else {
		if attID != nil {
			return row, statusErr(400, "pni session cannot reference an ix attachment")
		}
		if pniID == nil {
			return row, statusErr(400, "session needs a pni")
		}
		pni, err := GetPNI(db, *pniID)
		if err != nil {
			return row, err
		}
		if err := pniSessionOK(pni, table, in.Family, peer.String(), in.RemoteASN); err != nil {
			return row, err
		}
	}
	impKind, impID, err := normalizePolicy(db, in.ImportKind, in.ImportID, in.Family)
	if err != nil {
		return row, err
	}
	expKind, expID, err := normalizePolicy(db, in.ExportKind, in.ExportID, in.Family)
	if err != nil {
		return row, err
	}
	if err := mergeSessionSecret(&row, in); err != nil {
		return row, err
	}
	row.TableID = table.ID
	row.GroupID = in.GroupID
	if row.GroupID != nil && *row.GroupID == 0 {
		row.GroupID = nil
	}
	row.Kind = kind
	row.IXAttachmentID = attID
	row.PNIID = pniID
	row.Family = in.Family
	row.PeerIP = peer.String()
	row.RemoteASN = in.RemoteASN
	row.GTSMHops = in.GTSMHops
	row.BFDEnabled = in.BFDEnabled
	row.BFDMinTxMs = in.BFDMinTxMs
	row.BFDMinRxMs = in.BFDMinRxMs
	row.BFDMultiplier = in.BFDMultiplier
	row.ImportPolicyKind = impKind
	row.ImportPolicyID = impID
	row.ExportPolicyKind = expKind
	row.ExportPolicyID = expID
	row.GracefulRestart = in.GracefulRestart
	row.GRRestartSec = in.GRRestartSec
	row.GRStaleSec = in.GRStaleSec
	row.Relationship = strings.TrimSpace(in.Relationship)
	row.Multihop = in.Multihop
	row.MaxPrefix = in.MaxPrefix
	row.MaxPrefixSource = source
	row.MaxPrefixAction = action
	row.Enabled = flag(in.Enabled, true)
	row.Description = clip64(in.Description)
	return row, nil
}

func pniSessionOK(pni *models.PeeringPNI, table *models.PeeringTable, family, peer string, remote *int64) error {
	if pni.DeviceID != table.DeviceID {
		return statusErr(400, "table device does not match the pni")
	}
	if pni.Family != family {
		return statusErr(400, "family does not match the pni")
	}
	got, err := parseHost(peer, family)
	if err != nil {
		return err
	}
	want, err := parseHost(pni.PeerIP, pni.Family)
	if err != nil {
		return err
	}
	if got != want {
		return statusErr(400, "peer address does not match the pni")
	}
	if remote != nil && pni.RemoteASN != nil && *remote != *pni.RemoteASN {
		return statusErr(400, "remote asn does not match the pni")
	}
	return nil
}

func mergeSessionSecret(row *models.PeeringSession, in SessionInput) error {
	clear := row.MD5Clear
	if in.MD5Clear != nil {
		clear = *in.MD5Clear
	}
	if in.MD5Present && clear && in.MD5Secret != "" {
		return statusErr(400, "md5_secret and md5_clear are both set")
	}
	if clear && (in.MD5Present || (in.MD5Clear != nil && *in.MD5Clear)) {
		row.MD5Secret = ""
		row.MD5Clear = true
		return nil
	}
	if in.MD5Present {
		if in.MD5Secret == "" {
			return statusErr(400, "md5_secret is empty")
		}
		row.MD5Secret = in.MD5Secret
		row.MD5Clear = false
		return nil
	}
	row.MD5Clear = clear
	return nil
}

func ListSpoofACLs(db *gorm.DB) ([]models.PeeringSpoofACL, error) {
	var rows []models.PeeringSpoofACL
	err := db.Order("name, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetSpoofACL(db *gorm.DB, id uint) (*models.PeeringSpoofACL, error) {
	var row models.PeeringSpoofACL
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "spoof acl not found")
	}
	return &row, nil
}

func CreateSpoofACL(db *gorm.DB, in SpoofACLInput) (*models.PeeringSpoofACL, error) {
	row, err := fillSpoof(db, models.PeeringSpoofACL{}, in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "edge acl already exists")
	}
	return &row, nil
}

func UpdateSpoofACL(db *gorm.DB, id uint, in SpoofACLInput) (*models.PeeringSpoofACL, error) {
	cur, err := GetSpoofACL(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillSpoof(db, *cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "edge acl already exists")
	}
	return &row, nil
}

func DeleteSpoofACL(db *gorm.DB, id uint) error {
	if _, err := GetSpoofACL(db, id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringSpoofACL{}, id).Error
}

func fillSpoof(db *gorm.DB, row models.PeeringSpoofACL, in SpoofACLInput) (models.PeeringSpoofACL, error) {
	if strings.TrimSpace(in.Kind) == "ix" {
		return row, statusErr(400, "ix data-plane acl is not generated in v1")
	}
	if strings.TrimSpace(in.Kind) != "edge" {
		return row, statusErr(400, "spoof acl kind is invalid")
	}
	name := strings.TrimSpace(in.Name)
	if !ValidName(name) {
		return row, statusErr(400, "name is invalid")
	}
	if !validFamily(in.Family) {
		return row, statusErr(400, "family is invalid")
	}
	pni, err := GetPNI(db, in.PNIID)
	if err != nil {
		return row, err
	}
	if pni.Family != in.Family {
		return row, statusErr(400, "family does not match the pni")
	}
	list, err := getList(db, in.PrefixListID)
	if err != nil {
		return row, err
	}
	if list.Family != in.Family {
		return row, statusErr(400, "prefix-list family does not match")
	}
	row.Name = name
	row.Kind = "edge"
	row.PNIID = pni.ID
	row.Family = in.Family
	row.PrefixListID = list.ID
	return row, nil
}

func validKnob(n *int, label string) error {
	if n == nil {
		return nil
	}
	if *n < 1 {
		return statusErrf(400, "%s must be positive", label)
	}
	return nil
}

func normToken(raw, fallback, msg string, allowed ...string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = fallback
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", statusErr(400, msg)
}

func clip64(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > 64 {
		return string(r[:64])
	}
	return string(r)
}
