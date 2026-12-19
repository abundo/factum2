package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	VRFSourceFactum = "factum"
	VRFSourceNetbox = "netbox"
)

// IPAM is a factum-native prefix inventory, independent of NetBox's
// ipam.IPAddress rows (models.Address). A namespace is one unique address
// space; VRFs carve that space without overlap; allowed prefixes bound
// what may be allocated.

// IpamNamespace is one unique address space. Two namespaces may both hold
// 10.0.0.0/8. Created with a default VRF; allowed prefixes (pools) are
// added separately. The empty-name namespace is implicit: its prefixes
// and extra VRFs appear at the forest root so operators who do not use
// namespaces can allocate there directly.
type IpamNamespace struct {
	FactumModel
	Name        string `json:"name" gorm:"uniqueIndex;not null;type:varchar(255)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
}

func (IpamNamespace) TableName() string { return "ipam_namespaces" }

type IpamNamespaceDTO struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// IpamNamespacePrefix is an allowed pool for a namespace. 0.0.0.0/0 and
// ::/0 mean any prefix of that family. Prefix is stored masked and
// canonical (10.1.2.3/24 → 10.1.2.0/24).
type IpamNamespacePrefix struct {
	FactumModel
	NamespaceID uint   `json:"namespace_id" gorm:"uniqueIndex:idx_ipam_ns_pool;not null"`
	Prefix      string `json:"prefix" gorm:"uniqueIndex:idx_ipam_ns_pool;type:varchar(80);not null"`
	Family      int    `json:"family"`
}

func (IpamNamespacePrefix) TableName() string { return "ipam_namespace_prefixes" }

type IpamNamespacePrefixDTO struct {
	ID          uint   `json:"id"`
	NamespaceID uint   `json:"namespace_id"`
	Prefix      string `json:"prefix"`
}

// IpamVRF is a routing domain inside a namespace. Factum-created
// prefixes are unique across VRFs of the same namespace: once a prefix
// is allocated to one VRF, no other VRF may take it or anything that
// overlaps it. The namespace named Netbox is the exception: NetBox sync
// stores one VRF per NetBox VRF there, and the same CIDR may exist in
// the global table and in several VRFs. Extra VRF names are unique
// across all namespaces; each namespace still has its own default VRF
// (named "default"), which is created with the namespace and cannot be
// deleted.
type IpamVRF struct {
	FactumModel
	NamespaceID uint   `json:"namespace_id" gorm:"index;not null"`
	Name        string `json:"name" gorm:"not null;type:varchar(255)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	IsDefault   bool   `json:"is_default"`
	// EnforceUnique mirrors NetBox Unique IP Space. When true, sync keeps
	// one exact prefix per VRF. When false, the same CIDR may be stored
	// more than once in that VRF. The global table (the namespace default
	// VRF) does not use this flag.
	EnforceUnique bool `json:"enforce_unique"`
	// RD is the BGP route distinguisher (e.g. "65000:1").
	RD string `json:"rd" gorm:"type:varchar(255)"`
	// ImportRT / ExportRT are route-targets, comma-separated when there
	// are several (NetBox import_targets / export_targets).
	ImportRT string `json:"import_rt" gorm:"type:text"`
	ExportRT string `json:"export_rt" gorm:"type:text"`
	// Source is "netbox" when upserted from sync or written back to
	// NetBox, "factum" when created in the UI. NetBox rows can be edited
	// here; the edit is pushed to NetBox. They cannot be deleted here.
	Source   string `json:"source" gorm:"type:varchar(32)"`
	NetboxID uint   `json:"netbox_id"`
}

func (IpamVRF) TableName() string { return "ipam_vrfs" }

func (v *IpamVRF) BeforeCreate(tx *gorm.DB) error {
	if v.Source == "" {
		if v.NetboxID != 0 {
			v.Source = VRFSourceNetbox
		} else {
			v.Source = VRFSourceFactum
		}
	}
	return nil
}

func (v IpamVRF) IsLocal() bool {
	return v.Source != VRFSourceNetbox
}

type IpamVRFIDTO struct {
	ID          uint   `json:"id"`
	NamespaceID uint   `json:"namespace_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RD          string `json:"rd"`
	ImportRT    string `json:"import_rt"`
	ExportRT    string `json:"export_rt"`
}

// IpamPrefix is one CIDR in one VRF. Factum-created rows are unique on
// (namespace, prefix). Rows synced from NetBox are unique on netbox_id
// and may repeat a CIDR inside the Netbox namespace. Parent/child
// relationships are computed from containment within one VRF, not stored.
// DHCP fields are used when Settings.DhcpEnabled is on; turning that
// flag off only hides the UI — values stay on the row.
type IpamPrefix struct {
	FactumModel
	NamespaceID uint   `json:"namespace_id" gorm:"index;not null"`
	VRFID       uint   `json:"vrf_id" gorm:"index;not null"`
	Prefix      string `json:"prefix" gorm:"type:varchar(80);not null"`
	Family      int    `json:"family"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	// Status, Role, IsPool, and Comment are copied from NetBox
	// (ipam.prefix status, role, is_pool, comments). Status is the choice
	// value (active, container, reserved, deprecated). Role is the role
	// name. CustomerID is the Factum customer for the NetBox tenant.
	Status     string `json:"status" gorm:"type:varchar(64)"`
	Role       string `json:"role" gorm:"type:varchar(255)"`
	IsPool     bool   `json:"is_pool"`
	CustomerID *uint  `json:"customer_id" gorm:"index"`
	Comment    string `json:"comment" gorm:"type:text"`
	// DhcpEnabled is the per-prefix "run a DHCP server here" checkbox.
	DhcpEnabled bool `json:"dhcp_enabled"`
	// DhcpRangeStart/End are the dynamic pool. Both empty is static-only.
	// When set they must sit inside Prefix.
	DhcpRangeStart string `json:"dhcp_range_start" gorm:"type:varchar(80)"`
	DhcpRangeEnd   string `json:"dhcp_range_end" gorm:"type:varchar(80)"`
	// DhcpGateway empty means "first usable address in the prefix"
	// (network + 1 for IPv4 /30 or shorter).
	DhcpGateway string `json:"dhcp_gateway" gorm:"type:varchar(80)"`
	// DhcpDnsServers is newline-separated. Empty means use the global
	// default (Settings.DhcpDnsServers).
	DhcpDnsServers string `json:"dhcp_dns_servers" gorm:"type:text"`
	// Source is "netbox" when upserted from sync or written back to
	// NetBox, "factum" when allocated in the UI. NetBox rows can be
	// edited here; description, status, role, is a pool, customer, and
	// comment are pushed to NetBox. They cannot be deleted here.
	// NetboxID is the ipam.prefix id; uniqueness is a partial index
	// WHERE netbox_id != 0.
	Source   string `json:"source" gorm:"type:varchar(32)"`
	NetboxID uint   `json:"netbox_id"`
}

func (IpamPrefix) TableName() string { return "ipam_prefixes" }

func (p *IpamPrefix) BeforeCreate(tx *gorm.DB) error {
	if p.Source == "" {
		if p.NetboxID != 0 {
			p.Source = VRFSourceNetbox
		} else {
			p.Source = VRFSourceFactum
		}
	}
	return nil
}

func (p IpamPrefix) IsLocal() bool {
	return p.Source != VRFSourceNetbox
}

// IpamASNRange is one NetBox ipam.ASNRange. Factum does not allocate from
// it; the row is a mirror. A Factum-local row (netbox_id 0) is left alone.
type IpamASNRange struct {
	FactumModel
	Name        string `json:"name" gorm:"type:varchar(255);not null"`
	Slug        string `json:"slug" gorm:"type:varchar(255)"`
	RIR         string `json:"rir" gorm:"type:varchar(255)"`
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
	Tenant      string `json:"tenant" gorm:"type:varchar(255)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	Source      string `json:"source" gorm:"type:varchar(32)"`
	NetboxID    uint   `json:"netbox_id"`
}

func (IpamASNRange) TableName() string { return "ipam_asn_ranges" }

func (r *IpamASNRange) BeforeCreate(tx *gorm.DB) error {
	if r.Source == "" {
		if r.NetboxID != 0 {
			r.Source = VRFSourceNetbox
		} else {
			r.Source = VRFSourceFactum
		}
	}
	return nil
}

// IpamASN is one NetBox ipam.ASN. ASN is the number (1 … 2^32-1). The same
// number is unique in NetBox; Factum still keys the mirror on netbox_id.
type IpamASN struct {
	FactumModel
	ASN         int64  `json:"asn"`
	RIR         string `json:"rir" gorm:"type:varchar(255)"`
	Role        string `json:"role" gorm:"type:varchar(255)"`
	Tenant      string `json:"tenant" gorm:"type:varchar(255)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	Sites       string `json:"sites" gorm:"type:text"`
	Source      string `json:"source" gorm:"type:varchar(32)"`
	NetboxID    uint   `json:"netbox_id"`
}

func (IpamASN) TableName() string { return "ipam_asns" }

func (a *IpamASN) BeforeCreate(tx *gorm.DB) error {
	if a.Source == "" {
		if a.NetboxID != 0 {
			a.Source = VRFSourceNetbox
		} else {
			a.Source = VRFSourceFactum
		}
	}
	return nil
}

// IpamRouteTarget is one NetBox ipam.RouteTarget. Name is the target
// (for example 65000:100). VRF import/export lists still store those
// names on the VRF row; this table is the catalog.
type IpamRouteTarget struct {
	FactumModel
	Name        string `json:"name" gorm:"type:varchar(255);not null"`
	Tenant      string `json:"tenant" gorm:"type:varchar(255)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	Source      string `json:"source" gorm:"type:varchar(32)"`
	NetboxID    uint   `json:"netbox_id"`
}

func (IpamRouteTarget) TableName() string { return "ipam_route_targets" }

func (r *IpamRouteTarget) BeforeCreate(tx *gorm.DB) error {
	if r.Source == "" {
		if r.NetboxID != 0 {
			r.Source = VRFSourceNetbox
		} else {
			r.Source = VRFSourceFactum
		}
	}
	return nil
}

// IpamIPRange is a contiguous address range that is not a prefix.
// NAT and FHRP are out of scope. Source is "netbox" when synced.
type IpamIPRange struct {
	FactumModel
	StartAddress  string `json:"start_address" gorm:"type:varchar(80);not null"`
	EndAddress    string `json:"end_address" gorm:"type:varchar(80);not null"`
	Size          int64  `json:"size"`
	VRF           string `json:"vrf" gorm:"type:varchar(255)"`
	Status        string `json:"status" gorm:"type:varchar(64)"`
	Role          string `json:"role" gorm:"type:varchar(255)"`
	Description   string `json:"description" gorm:"type:varchar(255)"`
	Comments      string `json:"comments" gorm:"type:text"`
	Tenant        string `json:"tenant" gorm:"type:varchar(255)"`
	MarkPopulated bool   `json:"mark_populated"`
	MarkUtilized  bool   `json:"mark_utilized"`
	Source        string `json:"source" gorm:"type:varchar(32)"`
	NetboxID      uint   `json:"netbox_id"`
}

func (IpamIPRange) TableName() string { return "ipam_ip_ranges" }

func (r *IpamIPRange) BeforeCreate(tx *gorm.DB) error {
	if r.Source == "" {
		if r.NetboxID != 0 {
			r.Source = VRFSourceNetbox
		} else {
			r.Source = VRFSourceFactum
		}
	}
	return nil
}

// JournalEntry is one note on a device or virtual machine.
type JournalEntry struct {
	FactumModel
	DeviceID  uint       `json:"device_id" gorm:"index;not null"`
	NetboxID  uint       `json:"netbox_id"`
	Kind      string     `json:"kind" gorm:"type:varchar(32)"`
	Comments  string     `json:"comments" gorm:"type:text"`
	CreatedBy string     `json:"created_by" gorm:"type:varchar(255)"`
	Created   *time.Time `json:"created"`
}

func (JournalEntry) TableName() string { return "journal_entries" }

// ImageAttachment is a picture attached to a device, rack, or site.
// ImageURL is the NetBox media URL, served through the Factum proxy.
type ImageAttachment struct {
	FactumModel
	ObjectKind  string `json:"object_kind" gorm:"type:varchar(32);index:idx_image_attachments_object;not null"`
	ObjectID    uint   `json:"object_id" gorm:"index:idx_image_attachments_object;not null"`
	NetboxID    uint   `json:"netbox_id"`
	Name        string `json:"name" gorm:"type:varchar(255)"`
	ImageURL    string `json:"image_url" gorm:"type:text"`
	ImageHeight int    `json:"image_height"`
	ImageWidth  int    `json:"image_width"`
}

func (ImageAttachment) TableName() string { return "image_attachments" }

const (
	AttachmentDevice = "device"
	AttachmentRack   = "rack"
	AttachmentSite   = "site"
)

type IpamPrefixDTO struct {
	ID             uint   `json:"id"`
	NamespaceID    uint   `json:"namespace_id"`
	VRFID          uint   `json:"vrf_id"`
	Prefix         string `json:"prefix"`
	Description    string `json:"description"`
	DhcpEnabled    bool   `json:"dhcp_enabled"`
	DhcpRangeStart string `json:"dhcp_range_start"`
	DhcpRangeEnd   string `json:"dhcp_range_end"`
	DhcpGateway    string `json:"dhcp_gateway"`
	DhcpDnsServers string `json:"dhcp_dns_servers"`
}
