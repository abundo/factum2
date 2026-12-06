package models

import (
	"encoding/json"
	"time"
)

// Peering catalog folder under global/_catalog. CLI objects for peering
// live in a child folder per object, then one node per platform. They are
// not service types and not baseline CLI.
const ConfigCatalogPeeringName = "peering"

// PeeringLocalAS is an ASN this network originates from. It is not an
// ipam_asns row. IpamASNID is a display link when a mirror row matches.
type PeeringLocalAS struct {
	FactumModel
	ASN         int64  `json:"asn" gorm:"not null;uniqueIndex"`
	Name        string `json:"name" gorm:"not null;type:varchar(64)"`
	IpamASNID   *uint  `json:"ipam_asn_id"`
	Description string `json:"description" gorm:"type:text;not null;default:''"`
}

func (PeeringLocalAS) TableName() string { return "peering_local_as" }

// PeeringRouter is the BGP process on one device.
type PeeringRouter struct {
	FactumModel
	DeviceID  uint   `json:"device_id" gorm:"not null;uniqueIndex"`
	LocalASID uint   `json:"local_as_id" gorm:"not null;index"`
	RouterID  string `json:"router_id" gorm:"type:text"`
}

func (PeeringRouter) TableName() string { return "peering_router" }

// PeeringTable is one routing table on a device. An empty VRFName is the
// global table.
type PeeringTable struct {
	FactumModel
	DeviceID  uint   `json:"device_id" gorm:"not null;uniqueIndex:idx_peering_table_device_vrf"`
	VRFName   string `json:"vrf_name" gorm:"not null;type:varchar(255);default:'';uniqueIndex:idx_peering_table_device_vrf"`
	IpamVRFID *uint  `json:"ipam_vrf_id"`
	LocalASID *uint  `json:"local_as_id"`
}

func (PeeringTable) TableName() string { return "peering_table" }

// PeeringPrefixList is a named IPv4 or IPv6 list. Origin is manual, irr,
// or rpki_manual.
type PeeringPrefixList struct {
	FactumModel
	Name          string `json:"name" gorm:"not null;type:varchar(64);uniqueIndex"`
	Family        string `json:"family" gorm:"not null;type:varchar(4)"`
	Origin        string `json:"origin" gorm:"not null;type:varchar(16)"`
	ASSet         string `json:"as_set" gorm:"type:varchar(128)"`
	MaxLen        int    `json:"max_len" gorm:"not null"`
	AcceptedHash  string `json:"accepted_hash" gorm:"type:varchar(64);not null;default:''"`
	AcceptedCount int    `json:"accepted_count" gorm:"not null;default:0"`
}

func (PeeringPrefixList) TableName() string { return "peering_prefix_list" }

// PeeringPrefixEntry is one accepted prefix. Seq is the stored order.
// Render rewrites sequence numbers before they reach the router.
type PeeringPrefixEntry struct {
	FactumModel
	ListID uint   `json:"list_id" gorm:"not null;index"`
	Prefix string `json:"prefix" gorm:"not null;type:text"`
	GE     *int   `json:"ge"`
	LE     *int   `json:"le"`
	Seq    int    `json:"seq" gorm:"not null"`
	Source string `json:"source" gorm:"not null;type:varchar(16)"`
}

func (PeeringPrefixEntry) TableName() string { return "peering_prefix_entry" }

// PeeringRouteMap is a named route-map for one address family.
type PeeringRouteMap struct {
	FactumModel
	Name   string `json:"name" gorm:"not null;type:varchar(64);uniqueIndex"`
	Family string `json:"family" gorm:"not null;type:varchar(4)"`
}

func (PeeringRouteMap) TableName() string { return "peering_route_map" }

// PeeringRouteMapClause is one ordered clause. A null match is permit-all
// and is legal only as the last clause of a transit inbound map.
type PeeringRouteMapClause struct {
	FactumModel
	RouteMapID        uint   `json:"route_map_id" gorm:"not null;index"`
	Seq               int    `json:"seq" gorm:"not null"`
	Action            string `json:"action" gorm:"not null;type:varchar(8)"`
	MatchPrefixListID *uint  `json:"match_prefix_list_id"`
	SetLocalPref      *int   `json:"set_local_pref"`
	SetPrepend        *int   `json:"set_prepend"`
	SetCommunity      string `json:"set_community" gorm:"type:varchar(64)"`
}

func (PeeringRouteMapClause) TableName() string { return "peering_route_map_clause" }

// PeeringIX is an internet exchange. Policy ids point at a prefix-list or
// a route-map. The database does not enforce that polymorphic reference.
type PeeringIX struct {
	FactumModel
	Name             string `json:"name" gorm:"not null;type:varchar(128)"`
	Slug             string `json:"slug" gorm:"not null;type:varchar(64);uniqueIndex"`
	PeeringDBIXID    *int64 `json:"peeringdb_ix_id" gorm:"column:peeringdb_ix_id;uniqueIndex"`
	ImportPolicyKind string `json:"import_policy_kind" gorm:"type:varchar(16)"`
	ImportPolicyID   *uint  `json:"import_policy_id"`
	ExportPolicyKind string `json:"export_policy_kind" gorm:"type:varchar(16)"`
	ExportPolicyID   *uint  `json:"export_policy_id"`
	Enabled          bool   `json:"enabled" gorm:"not null;default:true"`
}

func (PeeringIX) TableName() string { return "peering_ix" }

// PeeringIXLAN is one peering LAN on an exchange.
type PeeringIXLAN struct {
	FactumModel
	IXID             uint   `json:"ix_id" gorm:"not null;index"`
	PeeringDBIXLANID *int64 `json:"peeringdb_ixlan_id" gorm:"column:peeringdb_ixlan_id;uniqueIndex"`
	Prefix4          string `json:"prefix4" gorm:"type:text"`
	Prefix6          string `json:"prefix6" gorm:"type:text"`
	RSASN            *int64 `json:"rs_asn" gorm:"column:rs_asn"`
}

func (PeeringIXLAN) TableName() string { return "peering_ix_lan" }

// PeeringIXAttachment is one router port on an IX LAN.
type PeeringIXAttachment struct {
	FactumModel
	IXLANID     uint   `json:"ix_lan_id" gorm:"column:ix_lan_id;not null;uniqueIndex:idx_peering_ix_attachment_port"`
	DeviceID    uint   `json:"device_id" gorm:"not null;uniqueIndex:idx_peering_ix_attachment_port"`
	InterfaceID uint   `json:"interface_id" gorm:"not null;uniqueIndex:idx_peering_ix_attachment_port"`
	LocalIP4    string `json:"local_ip4" gorm:"type:text"`
	LocalIP6    string `json:"local_ip6" gorm:"type:text"`
}

func (PeeringIXAttachment) TableName() string { return "peering_ix_attachment" }

// PeeringPNI is one private interconnect, one address family.
type PeeringPNI struct {
	FactumModel
	Name        string `json:"name" gorm:"not null;type:varchar(128)"`
	DeviceID    uint   `json:"device_id" gorm:"not null;index"`
	InterfaceID uint   `json:"interface_id" gorm:"not null;index"`
	LocalIP     string `json:"local_ip" gorm:"not null;type:text"`
	PeerIP      string `json:"peer_ip" gorm:"not null;type:text"`
	Family      string `json:"family" gorm:"not null;type:varchar(4)"`
	RemoteASN   *int64 `json:"remote_asn"`
	Enabled     bool   `json:"enabled" gorm:"not null;default:true"`
}

func (PeeringPNI) TableName() string { return "peering_pni" }

// PeeringGroup is a peer group inside one routing table. Null knobs are
// unset. A session inherits a knob only when its own column is null.
type PeeringGroup struct {
	FactumModel
	TableID          uint   `json:"table_id" gorm:"not null;uniqueIndex:idx_peering_group_table_name"`
	Name             string `json:"name" gorm:"not null;type:varchar(64);uniqueIndex:idx_peering_group_table_name"`
	RemoteASN        *int64 `json:"remote_asn"`
	MD5Secret        string `json:"-" gorm:"type:text"`
	GTSMHops         *int   `json:"gtsm_hops"`
	BFDEnabled       *bool  `json:"bfd_enabled"`
	BFDMinTxMs       *int   `json:"bfd_min_tx_ms"`
	BFDMinRxMs       *int   `json:"bfd_min_rx_ms"`
	BFDMultiplier    *int   `json:"bfd_multiplier"`
	ImportPolicyKind string `json:"import_policy_kind" gorm:"type:varchar(16)"`
	ImportPolicyID   *uint  `json:"import_policy_id"`
	ExportPolicyKind string `json:"export_policy_kind" gorm:"type:varchar(16)"`
	ExportPolicyID   *uint  `json:"export_policy_id"`
	GracefulRestart  *bool  `json:"graceful_restart"`
	GRRestartSec     *int   `json:"gr_restart_sec"`
	GRStaleSec       *int   `json:"gr_stale_sec"`
	Relationship     string `json:"relationship" gorm:"type:varchar(16)"`
	Multihop         *bool  `json:"multihop"`
}

func (PeeringGroup) TableName() string { return "peering_group" }

// PeeringSession is one eBGP neighbor. Null knobs inherit from the group.
type PeeringSession struct {
	FactumModel
	TableID           uint       `json:"table_id" gorm:"not null;uniqueIndex:idx_peering_session_table_peer"`
	GroupID           *uint      `json:"group_id"`
	Kind              string     `json:"kind" gorm:"not null;type:varchar(8)"`
	IXAttachmentID    *uint      `json:"ix_attachment_id"`
	PNIID             *uint      `json:"pni_id"`
	Family            string     `json:"family" gorm:"not null;type:varchar(4)"`
	PeerIP            string     `json:"peer_ip" gorm:"not null;type:text;uniqueIndex:idx_peering_session_table_peer"`
	RemoteASN         *int64     `json:"remote_asn"`
	MD5Secret         string     `json:"-" gorm:"type:text"`
	MD5Clear          bool       `json:"md5_clear" gorm:"not null;default:false"`
	GTSMHops          *int       `json:"gtsm_hops"`
	BFDEnabled        *bool      `json:"bfd_enabled"`
	BFDMinTxMs        *int       `json:"bfd_min_tx_ms"`
	BFDMinRxMs        *int       `json:"bfd_min_rx_ms"`
	BFDMultiplier     *int       `json:"bfd_multiplier"`
	ImportPolicyKind  string     `json:"import_policy_kind" gorm:"type:varchar(16)"`
	ImportPolicyID    *uint      `json:"import_policy_id"`
	ExportPolicyKind  string     `json:"export_policy_kind" gorm:"type:varchar(16)"`
	ExportPolicyID    *uint      `json:"export_policy_id"`
	GracefulRestart   *bool      `json:"graceful_restart"`
	GRRestartSec      *int       `json:"gr_restart_sec"`
	GRStaleSec        *int       `json:"gr_stale_sec"`
	Relationship      string     `json:"relationship" gorm:"type:varchar(16)"`
	Multihop          *bool      `json:"multihop"`
	MaxPrefix         *int       `json:"max_prefix"`
	MaxPrefixSource   string     `json:"max_prefix_source" gorm:"not null;type:varchar(16);default:manual"`
	MaxPrefixAction   string     `json:"max_prefix_action" gorm:"not null;type:varchar(16);default:warning"`
	Enabled           bool       `json:"enabled" gorm:"not null;default:true"`
	Description       string     `json:"description" gorm:"not null;type:varchar(128);default:''"`
	PeeringDBNetixlan *int64     `json:"peeringdb_netixlan_id" gorm:"column:peeringdb_netixlan_id"`
	PushState         string     `json:"push_state" gorm:"not null;type:varchar(16);default:none"`
	PushedAt          *time.Time `json:"pushed_at"`
	LastError         string     `json:"last_error" gorm:"type:text"`
}

func (PeeringSession) TableName() string { return "peering_session" }

// PeeringRelationshipPolicy is the default policy for a relationship and
// direction when the session, group, and IX do not set one.
type PeeringRelationshipPolicy struct {
	FactumModel
	Relationship string `json:"relationship" gorm:"not null;type:varchar(16);uniqueIndex:idx_peering_relationship_policy_dir"`
	Direction    string `json:"direction" gorm:"not null;type:varchar(3);uniqueIndex:idx_peering_relationship_policy_dir"`
	ObjectKind   string `json:"object_kind" gorm:"not null;type:varchar(16)"`
	ObjectID     uint   `json:"object_id" gorm:"not null"`
}

func (PeeringRelationshipPolicy) TableName() string { return "peering_relationship_policy" }

// PeeringSpoofACL is a BCP 38 list for one PNI. Kind ix is rejected.
type PeeringSpoofACL struct {
	FactumModel
	Name         string `json:"name" gorm:"not null;type:varchar(64);uniqueIndex"`
	Kind         string `json:"kind" gorm:"not null;type:varchar(8)"`
	PNIID        uint   `json:"pni_id" gorm:"not null;uniqueIndex"`
	Family       string `json:"family" gorm:"not null;type:varchar(4)"`
	PrefixListID uint   `json:"prefix_list_id" gorm:"not null;index"`
}

func (PeeringSpoofACL) TableName() string { return "peering_spoof_acl" }

// PeeringFetchSource is one IRR. Kind selects the host in code. There is
// no operator-supplied URL.
type PeeringFetchSource struct {
	FactumModel
	Kind     string `json:"kind" gorm:"not null;type:varchar(16);uniqueIndex"`
	Enabled  bool   `json:"enabled" gorm:"not null"`
	Position int    `json:"position" gorm:"not null"`
}

func (PeeringFetchSource) TableName() string { return "peering_fetch_source" }

// PeeringFetchRun is one expansion of one prefix-list.
type PeeringFetchRun struct {
	FactumModel
	ListID        uint       `json:"list_id" gorm:"not null;index"`
	StartedAt     *time.Time `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	Status        string     `json:"status" gorm:"not null;type:varchar(16)"`
	PrefixCount   int        `json:"prefix_count" gorm:"not null;default:0"`
	CanonicalHash string     `json:"canonical_hash" gorm:"type:varchar(64);not null;default:''"`
	Error         string     `json:"error" gorm:"type:text;not null;default:''"`
}

func (PeeringFetchRun) TableName() string { return "peering_fetch_run" }

// PeeringListChange is a pending or decided IRR diff. Payload is the
// candidate set. Accept copies it onto peering_prefix_entry.
type PeeringListChange struct {
	FactumModel
	ListID       uint            `json:"list_id" gorm:"not null;index"`
	RunID        *uint           `json:"run_id"`
	State        string          `json:"state" gorm:"not null;type:varchar(16)"`
	BeforeHash   string          `json:"before_hash" gorm:"type:varchar(64);not null;default:''"`
	AfterHash    string          `json:"after_hash" gorm:"type:varchar(64);not null;default:''"`
	Added        int             `json:"added" gorm:"not null;default:0"`
	Removed      int             `json:"removed" gorm:"not null;default:0"`
	Payload      json.RawMessage `json:"payload" gorm:"serializer:json"`
	NotifyStatus string          `json:"notify_status" gorm:"not null;type:varchar(16);default:pending"`
	AcceptedBy   string          `json:"accepted_by" gorm:"type:varchar(64)"`
	AcceptedAt   *time.Time      `json:"accepted_at"`
}

func (PeeringListChange) TableName() string { return "peering_list_change" }

// PeeringDevicePush is per-device progress for one rendered object.
type PeeringDevicePush struct {
	FactumModel
	DeviceID   uint       `json:"device_id" gorm:"not null;index"`
	ObjectKind string     `json:"object_kind" gorm:"not null;type:varchar(16)"`
	ObjectID   uint       `json:"object_id" gorm:"not null"`
	ChangeID   *uint      `json:"change_id"`
	State      string     `json:"state" gorm:"not null;type:varchar(16)"`
	PushedAt   *time.Time `json:"pushed_at"`
	LastError  string     `json:"last_error" gorm:"type:text;not null;default:''"`
}

func (PeeringDevicePush) TableName() string { return "peering_device_push" }

// PeeringFetchRequest queues one list, or every IRR list when ListID is nil.
type PeeringFetchRequest struct {
	FactumModel
	ListID *uint  `json:"list_id"`
	State  string `json:"state" gorm:"not null;type:varchar(16)"`
}

func (PeeringFetchRequest) TableName() string { return "peering_fetch_request" }

// PeeringCandidate is a PeeringDB suggestion. Accept is what creates a session.
type PeeringCandidate struct {
	FactumModel
	NetixlanID  int64  `json:"netixlan_id" gorm:"not null;uniqueIndex"`
	ASN         int64  `json:"asn" gorm:"not null"`
	IXID        *uint  `json:"ix_id"`
	IXLANID     *int64 `json:"ixlan_id"`
	IPAddr4     string `json:"ipaddr4" gorm:"column:ipaddr4;type:text;not null;default:''"`
	IPAddr6     string `json:"ipaddr6" gorm:"column:ipaddr6;type:text;not null;default:''"`
	Speed       int    `json:"speed" gorm:"not null;default:0"`
	Operational bool   `json:"operational" gorm:"not null;default:false"`
	State       string `json:"state" gorm:"not null;type:varchar(16)"`
}

func (PeeringCandidate) TableName() string { return "peering_candidate" }
