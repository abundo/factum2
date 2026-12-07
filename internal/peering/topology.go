package peering

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// LocalASInput is a process ASN this network originates.
type LocalASInput struct {
	ASN         int64
	Name        string
	IpamASNID   *uint
	Description string
	LinkIPAM    bool
}

// RouterInput binds one device to a process ASN.
type RouterInput struct {
	DeviceID  uint
	LocalASID uint
	RouterID  string
}

// TableInput is one routing table. An empty VRFName is the global table.
// The BGP process ASN lives on the router. A local-as override is a
// neighbor knob on the group or the session.
type TableInput struct {
	DeviceID  uint
	VRFName   string
	IpamVRFID *uint
}

// IXInput is an internet exchange. Policy ids are optional.
type IXInput struct {
	Name       string
	Slug       string
	PeeringDB  *int64
	ImportKind string
	ImportID   *uint
	ExportKind string
	ExportID   *uint
	Enabled    *bool
}

// IXLANInput is one peering LAN. At least one prefix is required.
type IXLANInput struct {
	PeeringDB *int64
	Prefix4   string
	Prefix6   string
	RSASN     *int64
}

// IXAttachmentInput is one router port on a LAN.
type IXAttachmentInput struct {
	DeviceID    uint
	InterfaceID uint
	LocalIP4    string
	LocalIP6    string
}

func ListLocalAS(db *gorm.DB) ([]models.PeeringLocalAS, error) {
	var rows []models.PeeringLocalAS
	err := db.Order("asn, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetLocalAS(db *gorm.DB, id uint) (*models.PeeringLocalAS, error) {
	var row models.PeeringLocalAS
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "local as not found")
	}
	return &row, nil
}

func CreateLocalAS(db *gorm.DB, in LocalASInput) (*models.PeeringLocalAS, error) {
	row, err := fillLocalAS(db, models.PeeringLocalAS{}, in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "asn is already used")
	}
	return &row, nil
}

func UpdateLocalAS(db *gorm.DB, id uint, in LocalASInput) (*models.PeeringLocalAS, error) {
	row, err := GetLocalAS(db, id)
	if err != nil {
		return nil, err
	}
	next, err := fillLocalAS(db, *row, in)
	if err != nil {
		return nil, err
	}
	next.ID = row.ID
	if err := db.Save(&next).Error; err != nil {
		return nil, conflict(err, "asn is already used")
	}
	return &next, nil
}

func DeleteLocalAS(db *gorm.DB, id uint) error {
	if _, err := GetLocalAS(db, id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringRouter{}, "local_as_id = ?", id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringGroup{}, "local_as_id = ?", id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringSession{}, "local_as_id = ?", id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringLocalAS{}, id).Error
}

func fillLocalAS(db *gorm.DB, row models.PeeringLocalAS, in LocalASInput) (models.PeeringLocalAS, error) {
	if err := validASN(in.ASN); err != nil {
		return row, err
	}
	name := strings.TrimSpace(in.Name)
	if err := validLabel(name, 64); err != nil {
		return row, err
	}
	link := in.IpamASNID
	if in.LinkIPAM && link == nil {
		var err error
		link, err = matchIPAMASN(db, in.ASN)
		if err != nil {
			return row, err
		}
	}
	if link != nil {
		if err := requireRow(db, &models.IpamASN{}, *link, "ipam asn not found"); err != nil {
			return row, err
		}
	}
	row.ASN = in.ASN
	row.Name = name
	row.IpamASNID = link
	row.Description = strings.TrimSpace(in.Description)
	return row, nil
}

func matchIPAMASN(db *gorm.DB, asn int64) (*uint, error) {
	var rows []models.IpamASN
	if err := db.Where("asn = ?", asn).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	id := rows[0].ID
	return &id, nil
}

func ListRouters(db *gorm.DB) ([]models.PeeringRouter, error) {
	var rows []models.PeeringRouter
	err := db.Order("device_id, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetRouter(db *gorm.DB, id uint) (*models.PeeringRouter, error) {
	var row models.PeeringRouter
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "router not found")
	}
	return &row, nil
}

func CreateRouter(db *gorm.DB, in RouterInput) (*models.PeeringRouter, error) {
	row, err := fillRouter(db, models.PeeringRouter{}, in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "device already has a router")
	}
	return &row, nil
}

func UpdateRouter(db *gorm.DB, id uint, in RouterInput) (*models.PeeringRouter, error) {
	cur, err := GetRouter(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillRouter(db, *cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "device already has a router")
	}
	return &row, nil
}

func DeleteRouter(db *gorm.DB, id uint) error {
	if _, err := GetRouter(db, id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringRouter{}, id).Error
}

func fillRouter(db *gorm.DB, row models.PeeringRouter, in RouterInput) (models.PeeringRouter, error) {
	if err := requireRow(db, &models.Device{}, in.DeviceID, "device not found"); err != nil {
		return row, err
	}
	if _, err := GetLocalAS(db, in.LocalASID); err != nil {
		return row, err
	}
	rid := strings.TrimSpace(in.RouterID)
	if err := validRouterID(rid); err != nil {
		return row, err
	}
	row.DeviceID = in.DeviceID
	row.LocalASID = in.LocalASID
	row.RouterID = rid
	return row, nil
}

func ListTables(db *gorm.DB) ([]models.PeeringTable, error) {
	var rows []models.PeeringTable
	err := db.Order("device_id, vrf_name, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetTable(db *gorm.DB, id uint) (*models.PeeringTable, error) {
	var row models.PeeringTable
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "table not found")
	}
	return &row, nil
}

func CreateTable(db *gorm.DB, in TableInput) (*models.PeeringTable, error) {
	row, err := fillTable(db, models.PeeringTable{}, in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "table already exists")
	}
	return &row, nil
}

func UpdateTable(db *gorm.DB, id uint, in TableInput) (*models.PeeringTable, error) {
	cur, err := GetTable(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillTable(db, *cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "table already exists")
	}
	return &row, nil
}

func DeleteTable(db *gorm.DB, id uint) error {
	if _, err := GetTable(db, id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringGroup{}, "table_id = ?", id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringSession{}, "table_id = ?", id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringTable{}, id).Error
}

func fillTable(db *gorm.DB, row models.PeeringTable, in TableInput) (models.PeeringTable, error) {
	if err := requireRow(db, &models.Device{}, in.DeviceID, "device not found"); err != nil {
		return row, err
	}
	vrf := strings.TrimSpace(in.VRFName)
	if err := validVRFName(vrf); err != nil {
		return row, err
	}
	row.DeviceID = in.DeviceID
	row.VRFName = vrf
	row.IpamVRFID = in.IpamVRFID
	return row, nil
}

func ListIX(db *gorm.DB) ([]models.PeeringIX, error) {
	var rows []models.PeeringIX
	err := db.Order("name, id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetIX(db *gorm.DB, id uint) (*models.PeeringIX, error) {
	var row models.PeeringIX
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "ix not found")
	}
	return &row, nil
}

func CreateIX(db *gorm.DB, in IXInput) (*models.PeeringIX, error) {
	row, err := fillIX(db, models.PeeringIX{}, in)
	if err != nil {
		return nil, err
	}
	want := row.Enabled
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "slug is already used")
	}
	if err := writeEnabled(db, &row, want); err != nil {
		return nil, err
	}
	return &row, nil
}

func UpdateIX(db *gorm.DB, id uint, in IXInput) (*models.PeeringIX, error) {
	cur, err := GetIX(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillIX(db, *cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "slug is already used")
	}
	return &row, nil
}

func DeleteIX(db *gorm.DB, id uint) error {
	if _, err := GetIX(db, id); err != nil {
		return err
	}
	var lanIDs []uint
	if err := db.Model(&models.PeeringIXLAN{}).Where("ix_id = ?", id).Pluck("id", &lanIDs).Error; err != nil {
		return err
	}
	if len(lanIDs) > 0 {
		if err := referenced(db, &models.PeeringIXAttachment{}, "ix_lan_id IN ?", lanIDs); err != nil {
			return err
		}
	}
	return db.Delete(&models.PeeringIX{}, id).Error
}

func fillIX(db *gorm.DB, row models.PeeringIX, in IXInput) (models.PeeringIX, error) {
	name := strings.TrimSpace(in.Name)
	if err := validLabel(name, 128); err != nil {
		return row, err
	}
	slug := strings.TrimSpace(in.Slug)
	if !ValidName(slug) {
		return row, statusErr(400, "slug is invalid")
	}
	if in.PeeringDB != nil && *in.PeeringDB < 1 {
		return row, statusErr(400, "peeringdb id is invalid")
	}
	impKind, impID, err := normalizePolicy(db, in.ImportKind, in.ImportID, "")
	if err != nil {
		return row, err
	}
	expKind, expID, err := normalizePolicy(db, in.ExportKind, in.ExportID, "")
	if err != nil {
		return row, err
	}
	row.Name = name
	row.Slug = slug
	row.PeeringDBIXID = in.PeeringDB
	row.ImportPolicyKind = impKind
	row.ImportPolicyID = impID
	row.ExportPolicyKind = expKind
	row.ExportPolicyID = expID
	row.Enabled = flag(in.Enabled, true)
	return row, nil
}

func ListIXLANs(db *gorm.DB, ixID uint) ([]models.PeeringIXLAN, error) {
	if _, err := GetIX(db, ixID); err != nil {
		return nil, err
	}
	var rows []models.PeeringIXLAN
	err := db.Where("ix_id = ?", ixID).Order("id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetIXLAN(db *gorm.DB, id uint) (*models.PeeringIXLAN, error) {
	var row models.PeeringIXLAN
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "ix lan not found")
	}
	return &row, nil
}

func CreateIXLAN(db *gorm.DB, ixID uint, in IXLANInput) (*models.PeeringIXLAN, error) {
	if _, err := GetIX(db, ixID); err != nil {
		return nil, err
	}
	row, err := fillIXLAN(models.PeeringIXLAN{IXID: ixID}, in)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "ix lan already exists")
	}
	return &row, nil
}

func UpdateIXLAN(db *gorm.DB, id uint, in IXLANInput) (*models.PeeringIXLAN, error) {
	cur, err := GetIXLAN(db, id)
	if err != nil {
		return nil, err
	}
	row, err := fillIXLAN(*cur, in)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	row.IXID = cur.IXID
	if err := sessionsStillInsideLAN(db, &row); err != nil {
		return nil, err
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "ix lan already exists")
	}
	return &row, nil
}

func DeleteIXLAN(db *gorm.DB, id uint) error {
	if _, err := GetIXLAN(db, id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringIXAttachment{}, "ix_lan_id = ?", id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringIXLAN{}, id).Error
}

func fillIXLAN(row models.PeeringIXLAN, in IXLANInput) (models.PeeringIXLAN, error) {
	p4, err := optionalPrefix(in.Prefix4, "ipv4")
	if err != nil {
		return row, err
	}
	p6, err := optionalPrefix(in.Prefix6, "ipv6")
	if err != nil {
		return row, err
	}
	if p4 == "" && p6 == "" {
		return row, statusErr(400, "lan prefix is missing")
	}
	if err := validOptASN(in.RSASN); err != nil {
		return row, err
	}
	if in.PeeringDB != nil && *in.PeeringDB < 1 {
		return row, statusErr(400, "peeringdb id is invalid")
	}
	row.PeeringDBIXLANID = in.PeeringDB
	row.Prefix4 = p4
	row.Prefix6 = p6
	row.RSASN = in.RSASN
	return row, nil
}

func ListIXAttachments(db *gorm.DB, lanID uint) ([]models.PeeringIXAttachment, error) {
	if _, err := GetIXLAN(db, lanID); err != nil {
		return nil, err
	}
	var rows []models.PeeringIXAttachment
	err := db.Where("ix_lan_id = ?", lanID).Order("id").Find(&rows).Error
	return orEmpty(rows), err
}

func GetIXAttachment(db *gorm.DB, id uint) (*models.PeeringIXAttachment, error) {
	var row models.PeeringIXAttachment
	if err := db.First(&row, id).Error; err != nil {
		return nil, notFound(err, "attachment not found")
	}
	return &row, nil
}

func CreateIXAttachment(db *gorm.DB, lanID uint, in IXAttachmentInput) (*models.PeeringIXAttachment, error) {
	lan, err := GetIXLAN(db, lanID)
	if err != nil {
		return nil, err
	}
	row, err := fillAttachment(db, models.PeeringIXAttachment{IXLANID: lanID}, lan, in, 0)
	if err != nil {
		return nil, err
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, conflict(err, "attachment already exists")
	}
	return &row, nil
}

func UpdateIXAttachment(db *gorm.DB, id uint, in IXAttachmentInput) (*models.PeeringIXAttachment, error) {
	cur, err := GetIXAttachment(db, id)
	if err != nil {
		return nil, err
	}
	lan, err := GetIXLAN(db, cur.IXLANID)
	if err != nil {
		return nil, err
	}
	row, err := fillAttachment(db, *cur, lan, in, id)
	if err != nil {
		return nil, err
	}
	row.ID = cur.ID
	row.IXLANID = cur.IXLANID
	if err := sessionsStillMatchAttachment(db, &row, lan); err != nil {
		return nil, err
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, conflict(err, "attachment already exists")
	}
	return &row, nil
}

func DeleteIXAttachment(db *gorm.DB, id uint) error {
	if _, err := GetIXAttachment(db, id); err != nil {
		return err
	}
	if err := referenced(db, &models.PeeringSession{}, "ix_attachment_id = ?", id); err != nil {
		return err
	}
	return db.Delete(&models.PeeringIXAttachment{}, id).Error
}

func fillAttachment(db *gorm.DB, row models.PeeringIXAttachment, lan *models.PeeringIXLAN, in IXAttachmentInput, self uint) (models.PeeringIXAttachment, error) {
	if err := requireInterface(db, in.DeviceID, in.InterfaceID); err != nil {
		return row, err
	}
	if err := interfaceExclusive(db, in.InterfaceID, 0, self); err != nil {
		return row, err
	}
	ip4, err := optionalHost(in.LocalIP4, "ipv4")
	if err != nil {
		return row, err
	}
	ip6, err := optionalHost(in.LocalIP6, "ipv6")
	if err != nil {
		return row, err
	}
	if err := localInside(ip4, lan.Prefix4, "local address is outside the ix lan"); err != nil {
		return row, err
	}
	if err := localInside(ip6, lan.Prefix6, "local address is outside the ix lan"); err != nil {
		return row, err
	}
	row.DeviceID = in.DeviceID
	row.InterfaceID = in.InterfaceID
	row.LocalIP4 = ip4
	row.LocalIP6 = ip6
	return row, nil
}

func sessionsStillInsideLAN(db *gorm.DB, lan *models.PeeringIXLAN) error {
	var atts []models.PeeringIXAttachment
	if err := db.Where("ix_lan_id = ?", lan.ID).Find(&atts).Error; err != nil {
		return err
	}
	for i := range atts {
		if err := localInside(atts[i].LocalIP4, lan.Prefix4, "local address is outside the ix lan"); err != nil {
			return err
		}
		if err := localInside(atts[i].LocalIP6, lan.Prefix6, "local address is outside the ix lan"); err != nil {
			return err
		}
		if err := sessionsStillMatchAttachment(db, &atts[i], lan); err != nil {
			return err
		}
	}
	return nil
}

func sessionsStillMatchAttachment(db *gorm.DB, att *models.PeeringIXAttachment, lan *models.PeeringIXLAN) error {
	var sessions []models.PeeringSession
	if err := db.Where("ix_attachment_id = ?", att.ID).Find(&sessions).Error; err != nil {
		return err
	}
	for i := range sessions {
		table, err := GetTable(db, sessions[i].TableID)
		if err != nil {
			return err
		}
		if sessions[i].PeerIP4 != "" {
			if err := ixPeerOK(sessions[i].PeerIP4, "ipv4", lan, att, table.DeviceID); err != nil {
				return err
			}
		}
		if sessions[i].PeerIP6 != "" {
			if err := ixPeerOK(sessions[i].PeerIP6, "ipv6", lan, att, table.DeviceID); err != nil {
				return err
			}
		}
	}
	return nil
}

func optionalPrefix(raw, family string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	p, err := ParseFilterPrefix(raw, family)
	if err != nil {
		return "", err
	}
	return p.String(), nil
}

func optionalHost(raw, family string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	addr, err := parseHost(raw, family)
	if err != nil {
		return "", err
	}
	return addr.String(), nil
}

func parseHost(raw, family string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return netip.Addr{}, statusErr(400, "address is invalid")
	}
	if family == "ipv4" && !addr.Is4() {
		return netip.Addr{}, statusErr(400, "address is not ipv4")
	}
	if family == "ipv6" && !addr.Is6() {
		return netip.Addr{}, statusErr(400, "address is not ipv6")
	}
	return addr, nil
}

func localInside(addr, prefix, msg string) error {
	if addr == "" {
		return nil
	}
	if prefix == "" {
		return statusErr(400, "lan prefix is missing")
	}
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		return statusErr(400, "lan prefix is invalid")
	}
	a, err := netip.ParseAddr(addr)
	if err != nil {
		return statusErr(400, "address is invalid")
	}
	if !p.Contains(a) {
		return statusErr(400, msg)
	}
	return nil
}

func ixPeerOK(peer, family string, lan *models.PeeringIXLAN, att *models.PeeringIXAttachment, tableDevice uint) error {
	if att.DeviceID != tableDevice {
		return statusErr(400, "table device does not match the attachment")
	}
	prefix := lan.Prefix4
	local := att.LocalIP4
	if family == "ipv6" {
		prefix = lan.Prefix6
		local = att.LocalIP6
	}
	if prefix == "" {
		return statusErr(400, "ix lan has no prefix for this family")
	}
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		return statusErr(400, "lan prefix is invalid")
	}
	addr, err := parseHost(peer, family)
	if err != nil {
		return err
	}
	if !p.Contains(addr) {
		return statusErr(400, "peer address is outside the ix lan")
	}
	if local != "" {
		own, err := netip.ParseAddr(local)
		if err != nil {
			return statusErr(400, "address is invalid")
		}
		if addr == own {
			return statusErr(400, "peer address equals the local address")
		}
	}
	return nil
}

func validASN(n int64) error {
	if n < 1 || uint64(n) > 4294967295 {
		return statusErr(400, "asn is out of range")
	}
	return nil
}

func validOptASN(n *int64) error {
	if n == nil {
		return nil
	}
	return validASN(*n)
}

func validLabel(s string, max int) error {
	if s == "" {
		return statusErr(400, "name is empty")
	}
	if len([]rune(s)) > max {
		return statusErr(400, "name is too long")
	}
	if strings.ContainsAny(s, "\r\n") {
		return statusErr(400, "name is invalid")
	}
	return nil
}

func validVRFName(s string) error {
	if len([]rune(s)) > 255 {
		return statusErr(400, "vrf name is too long")
	}
	if strings.ContainsAny(s, "\r\n\"'!?") {
		return statusErr(400, "vrf name has a forbidden character")
	}
	return nil
}

func validRouterID(s string) error {
	if s == "" {
		return nil
	}
	if _, err := netip.ParseAddr(s); err != nil {
		return statusErr(400, "router id is invalid")
	}
	return nil
}

func validGTSM(n *int) error {
	if n == nil {
		return nil
	}
	if *n < 1 || *n > 254 {
		return statusErr(400, "gtsm_hops must be 1..254")
	}
	return nil
}

func validOptionalRelationship(s string) error {
	if s == "" || validRelationship(s) {
		return nil
	}
	return statusErr(400, "relationship is invalid")
}

func flag(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func orEmpty[T any](rows []T) []T {
	if rows == nil {
		return []T{}
	}
	return rows
}

func notFound(err error, msg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return statusErr(404, msg)
	}
	return err
}

func requireRow(db *gorm.DB, model any, id uint, msg string) error {
	if id == 0 {
		return statusErr(404, msg)
	}
	err := db.First(model, id).Error
	return notFound(err, msg)
}

func referenced(db *gorm.DB, model any, query string, args ...any) error {
	var n int64
	if err := db.Model(model).Where(query, args...).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return statusErr(409, "object is still referenced")
	}
	return nil
}

func requireInterface(db *gorm.DB, deviceID, interfaceID uint) error {
	if err := requireRow(db, &models.Device{}, deviceID, "device not found"); err != nil {
		return err
	}
	var iface models.Interface
	if err := db.First(&iface, interfaceID).Error; err != nil {
		return notFound(err, "interface not found")
	}
	if iface.DeviceID != deviceID {
		return statusErr(400, "interface is on another device")
	}
	return nil
}

func interfaceExclusive(db *gorm.DB, interfaceID, exceptPNI, exceptAtt uint) error {
	var pnis int64
	q := db.Model(&models.PeeringPNI{}).Where("interface_id = ?", interfaceID)
	if exceptPNI != 0 {
		q = q.Where("id <> ?", exceptPNI)
	}
	if err := q.Count(&pnis).Error; err != nil {
		return err
	}
	if pnis > 0 {
		return statusErr(409, "interface already used as a pni")
	}
	var atts int64
	q = db.Model(&models.PeeringIXAttachment{}).Where("interface_id = ?", interfaceID)
	if exceptAtt != 0 {
		q = q.Where("id <> ?", exceptAtt)
	}
	if err := q.Count(&atts).Error; err != nil {
		return err
	}
	if atts > 0 {
		return statusErr(409, "interface already used as an ix attachment")
	}
	return nil
}

func normalizePolicy(db *gorm.DB, kind string, id *uint, family string) (string, *uint, error) {
	kind = strings.TrimSpace(kind)
	if id != nil && *id == 0 {
		id = nil
	}
	if kind == "" && id == nil {
		return "", nil, nil
	}
	if kind == "" || id == nil {
		return "", nil, statusErr(400, "policy kind and id are both required")
	}
	if kind != KindPrefixList && kind != KindRouteMap {
		return "", nil, statusErr(400, "policy kind is invalid")
	}
	if kind == KindPrefixList {
		row, err := getList(db, *id)
		if err != nil {
			return "", nil, err
		}
		if family != "" && row.Family != family {
			return "", nil, statusErr(400, "policy family does not match")
		}
	} else if _, err := getMap(db, *id); err != nil {
		return "", nil, err
	}
	return kind, id, nil
}

func writeEnabled(db *gorm.DB, row any, want bool) error {
	if want {
		return nil
	}
	if err := db.Model(row).UpdateColumn("enabled", false).Error; err != nil {
		return err
	}
	switch v := row.(type) {
	case *models.PeeringIX:
		v.Enabled = false
	case *models.PeeringPNI:
		v.Enabled = false
	case *models.PeeringSession:
		v.Enabled = false
	}
	return nil
}
