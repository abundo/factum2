package models

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

// import "github.com/abundo/factum2/internal/netboxtool"

// --------------------------------------------------------------------------
//	Netbox
// --------------------------------------------------------------------------

type Device struct {
	FactumModel
	// Netbox's dcim.Device and virtualization.VirtualMachine tables have
	// independent ID sequences, so NetboxID is only unique per VM value,
	// never globally - see internal/netbox.syncDevice.
	// Local (Factum-created) devices keep NetboxID=0; uniqueness is a
	// partial index WHERE netbox_id <> 0 so many local rows can coexist.
	VM       bool   `json:"vm"`
	NetboxID uint   `json:"netbox_id"`
	Name     string `json:"name" gorm:"type:varchar(255)"`
	Comments string `json:"comments" gorm:"type:text"`
	// Description is NetBox's short description, distinct from Comments.
	Description string `json:"description" gorm:"type:text"`
	// Serial, AssetTag, and Airflow are physical-device fields. Empty on a VM
	// unless NetBox stored a serial on the virtual machine.
	Serial   string `json:"serial" gorm:"type:varchar(255)"`
	AssetTag string `json:"asset_tag" gorm:"type:varchar(255)"`
	Airflow  string `json:"airflow" gorm:"type:varchar(64)"`
	// OOBIP is the out-of-band management address. Empty when unset.
	OOBIP string `json:"oob_ip" gorm:"column:oob_ip;type:varchar(80)"`
	// LocationName is the NetBox location. Empty when the device has none.
	LocationName     string `json:"location_name" gorm:"type:varchar(255)"`
	LocationNetboxID uint   `json:"location_netbox_id"`
	// RackName, RackFace, and RackPosition mirror the NetBox rack placement.
	// The authoritative mount for Factum is device_placements.
	RackName     string  `json:"rack_name" gorm:"type:varchar(255)"`
	RackFace     string  `json:"rack_face" gorm:"type:varchar(16)"`
	RackPosition float64 `json:"rack_position"`
	// Cluster fields are set on a virtual machine. Empty on a physical device.
	ClusterNetboxID uint   `json:"cluster_netbox_id"`
	ClusterName     string `json:"cluster_name" gorm:"type:varchar(255)"`
	ClusterType     string `json:"cluster_type" gorm:"type:varchar(255)"`
	ClusterGroup    string `json:"cluster_group" gorm:"type:varchar(255)"`
	// HostNetboxID is the NetBox device that runs this VM. HostDeviceID is
	// the matching Factum device, 0 when that host is not in inventory.
	HostNetboxID uint   `json:"host_netbox_id"`
	HostDeviceID uint   `json:"host_device_id" gorm:"index"`
	HostName     string `json:"host_name" gorm:"type:varchar(255)"`
	// Tenant is the NetBox tenant name. Empty when unset.
	Tenant         string `json:"tenant" gorm:"type:varchar(255)"`
	Enabled        bool   `json:"enabled"`
	Manufacturer   string `json:"manufacturer" gorm:"type:varchar(255)"`
	ManufacturerID uint   `json:"manufacturer_id"`
	ModelName      string `json:"model_name" gorm:"type:varchar(255)"`
	ModelID        uint   `json:"model_id"`
	// DeviceTypeID is the Factum catalog row (models.DeviceType), not
	// NetBox's device-type id (that is ModelID). 0 if unset.
	DeviceTypeID  uint   `json:"device_type_id" gorm:"index"`
	Platform      string `json:"platform" gorm:"type:varchar(255)"`
	PlatformID    uint   `json:"platform_id"`
	PrimaryIPv4   string `json:"primary_ipv4" gorm:"type:varchar(255)"`
	PrimaryIPv4ID uint   `json:"primary_ipv4_id"`
	PrimaryIPv6   string `json:"primary_ipv6" gorm:"type:varchar(255)"`
	PrimaryIPv6ID uint   `json:"primary_ipv6_id"`
	Role          string `json:"role" gorm:"type:varchar(255)"`
	RoleID        uint   `json:"role_id"`
	Site          string `json:"site" gorm:"type:varchar(255)"`
	SiteID        uint   `json:"site_id"`
	Status        string `json:"status" gorm:"type:varchar(255)"`
	// Latitude/Longitude are the device's own GPS coordinates if Netbox has
	// them, else inherited from its site - nil if neither is set. See
	// internal/netbox.syncDevice.
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`

	// VirtualChassisID is the Factum virtual_chassis row. 0 when this
	// device is not a member. The NetBox master of that chassis is the
	// shelf controller; every other member is one degree.
	VirtualChassisID uint `json:"virtual_chassis_id" gorm:"index"`
	// VCPosition is the NetBox member position. 0 when not a member.
	VCPosition int `json:"vc_position"`
	// VCPriority is the NetBox member priority. 0 when unset.
	VCPriority int `json:"vc_priority"`
	// VirtualChassis is filled for the device API. Not stored.
	VirtualChassis *VirtualChassisRef `json:"virtual_chassis,omitempty" gorm:"-"`

	// StartOnBoot is NetBox virtualization.VirtualMachine.start_on_boot:
	// on, off, or laststate. Empty on a physical device.
	StartOnBoot string `json:"start_on_boot" gorm:"type:varchar(32)"`
	// VCPUs is the virtual CPU count. 0 means unset. NetBox stores two
	// decimal places. The column tag is required: GORM would name this
	// field v_cpus, and migration 00056 creates vcpus.
	VCPUs float64 `json:"vcpus" gorm:"column:vcpus"`
	// Memory is RAM in megabytes. 0 means unset.
	Memory int `json:"memory"`
	// Disk is disk size in megabytes. 0 means unset.
	Disk int `json:"disk"`

	// OpticalKind is computed on every NetBox sync (CF then role map).
	// Always assigned on the upsert struct so UpdateAll cannot zero it.
	OpticalKind string `json:"optical_kind" gorm:"type:varchar(32);index"`
	// OpticalKindCF is the normalized NetBox custom-field value from the
	// last sync ("" if missing/invalid). Persisted so mapping CRUD can
	// re-resolve without calling NetBox.
	OpticalKindCF string `json:"optical_kind_cf" gorm:"type:varchar(32)"`

	// LibrenmsID is the LibreNMS device id taken from the NetBox destination
	// custom field (librenms:<id>). Sync also accepts the legacy
	// librenms_id and librenms_device_id fields until those are removed.
	LibrenmsID uint `json:"librenms_id"`

	// SNMPCommunity is the first snmp.community_ro string in the device's
	// rendered NetBox config context. Empty means the destination default
	// (Prometheus auth public_v2, or the Icinga and LibreNMS community
	// lists). A device-local context replaces the inherited list.
	SNMPCommunity string `json:"snmp_community" gorm:"type:text"`

	// NetconfPort is netconf.port from the same rendered config context.
	// 0 means unset; a NETCONF driver then dials 830. Always assigned on
	// the NetBox upsert so UpdateAll clears a port that disappeared.
	NetconfPort int `json:"netconf_port"`

	// ConfigContext is the rendered NetBox config context (device type,
	// role, platform, site, and the device's own data, already merged).
	// {} when NetBox has none. Jet templates read it as
	// .Device.ConfigContext.
	ConfigContext json.RawMessage `json:"config_context" gorm:"type:jsonb;serializer:json"`

	// Custom fields
	CfAlarmTimeperiod  string      `json:"cf_alarm_timeperiod" gorm:"type:varchar(255)"`
	CfAlarmDestination string      `json:"cf_alarm_destination" gorm:"type:varchar(255)"`
	CfAlarmInterfaces  bool        `json:"cf_alarm_interfaces"`
	CfBackupOxidized   bool        `json:"cf_backup_oxidized"`
	CfConnectionMethod string      `json:"cf_connection_method" gorm:"type:varchar(255)"`
	CfLocation         string      `json:"cf_location" gorm:"type:varchar(255)"`
	CfMonitorGrafana   bool        `json:"cf_monitor_grafana"`
	CfMonitorIcinga    bool        `json:"cf_monitor_icinga"`
	CfMonitorLibrenms  bool        `json:"cf_monitor_librenms"`
	CfSource           string      `json:"cf_source" gorm:"type:varchar(255)"`
	CfSourceID         uint        `json:"cf_source_id"`
	Interfaces         []Interface `json:"interfaces"` // gorm:"constraint:OnUpdate:CASCADE,OnDelete:SET NULL;"`
	Tags               []Tag       `json:"tags"`
}

type Interface struct {
	FactumModel
	DeviceID uint `json:"device_id" gorm:"index"`
	// NetboxID uniqueness is a partial index WHERE netbox_id <> 0 so many
	// Factum-local interfaces (netbox_id=0) can coexist on one device.
	NetboxID    uint   `json:"netbox_id"`
	Name        string `json:"name" gorm:"type:varchar(255)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	Enabled     bool   `json:"enabled"`
	VRF         string `json:"vrf" gorm:"type:varchar(255)"`
	CfRole      string `json:"cf_role" gorm:"type:varchar(255)"`
	// CfAlarmTimeperiod is the interface's alarm_timeperiod custom field
	// (the SLA choice). Copied from the device-type template when the
	// interface is created, then owned by the NetBox interface.
	CfAlarmTimeperiod string `json:"cf_alarm_timeperiod" gorm:"type:varchar(255)"`
	// Type is Netbox's interface type (e.g. "1000base-t") - mirrors
	// netboxtool.NBInterface.Type.
	Type string `json:"type" gorm:"type:varchar(255)"`
	// CableID is the Netbox ID of the cable terminated on this interface,
	// 0 if none - mirrors netboxtool.NBInterface.CableID.
	CableID uint `json:"cable_id"`
	// Label is Netbox's free-text interface label, distinct from Name -
	// mirrors netboxtool.NBInterface.Label.
	Label string `json:"label" gorm:"type:varchar(255)"`
	// ParentID is the Netbox ID of this interface's parent interface, 0 if
	// none - mirrors netboxtool.NBInterface.ParentID.
	ParentID uint `json:"parent_id"`
	// ParentInterfaceID is the Factum id of that parent. 0 if none.
	// Kept beside ParentID so a local subinterface can point at its
	// parent when both NetBox ids are 0.
	ParentInterfaceID uint `json:"parent_interface_id"`
	// BridgeID is the Netbox ID of the bridge this interface is a member
	// of, 0 if none. LagID is the Netbox ID of the LAG, 0 if none.
	BridgeID uint `json:"bridge_id"`
	LagID    uint `json:"lag_id"`
	// BridgeInterfaceID and LagInterfaceID are the Factum ids for the
	// same relationships. BridgeID and LagID stay NetBox ids.
	BridgeInterfaceID uint `json:"bridge_interface_id"`
	LagInterfaceID    uint `json:"lag_interface_id"`
	// UntaggedVLAN/TaggedVLANs are VIDs (not Netbox IDs), mirroring
	// netboxtool.NBInterface.UntaggedVLAN/TaggedVLANs. UntaggedVLAN is 0 if
	// unset.
	UntaggedVLAN int   `json:"untagged_vlan"`
	TaggedVLANs  []int `json:"tagged_vlans" gorm:"serializer:json"`
	// VLANNames maps VID -> Netbox VLAN name for this interface's untagged
	// and tagged VLANs, copied from netboxtool.NBInterface.VLANNames on
	// sync. Used by the VLAN matrix to label columns.
	VLANNames map[int]string `json:"vlan_names,omitempty" gorm:"serializer:json"`
	// SwitchportMode is "access", "trunk" or "dot1q-tunnel" (Q-in-Q), mirroring
	// drivers.Interface.SwitchportMode - only meaningful on global-VLAN
	// platforms (EOS, VRP, Cisco SMB), "" if not a switchport or unknown.
	SwitchportMode string `json:"switchport_mode" gorm:"type:varchar(255)"`
	// MACAddress, MTU, Speed, Duplex, and WWN are copied from NetBox.
	// Speed is kbps, matching NetBox. 0 means unset.
	MACAddress    string `json:"mac_address" gorm:"column:mac_address;type:varchar(32)"`
	MTU           int    `json:"mtu" gorm:"column:mtu"`
	Speed         int    `json:"speed"`
	Duplex        string `json:"duplex" gorm:"type:varchar(16)"`
	WWN           string `json:"wwn" gorm:"column:wwn;type:varchar(32)"`
	MgmtOnly      bool   `json:"mgmt_only"`
	MarkConnected bool   `json:"mark_connected"`

	LibrenmsID uint `json:"librenms_id"`

	// runtime data
	LineProtocolStatus string `gorm:"-"`
	InterfaceStatus    string `gorm:"-"`

	Addresses []Address `json:"addresses"` // gorm:"constraint:OnUpdate:CASCADE,OnDelete:SET NULL;"`
	Tags      []Tag     `json:"tags"`

	// Services lists the factum services terminating on this interface,
	// assembled by fetchDevices (web/handle_dcim.go) - not a DB relation
	// on Interface itself. Terminations come from service_endpoints; when
	// a per-VLAN subinterface exists, the service is attached to that
	// subinterface row instead of the physical port.
	Services []InterfaceServiceRef `json:"services,omitempty" gorm:"-"`
	// Optical is assembled by fetchDevices — not a DB relation on Interface.
	Optical *OpticalPort `json:"optical,omitempty" gorm:"-"`
}

// SwitchportModeToNetboxMode maps a driver/factum SwitchportMode value
// ("access", "trunk", "dot1q-tunnel") to Netbox's interface "mode" field
// ("access", "tagged", "q-in-q") - used when pushing a device-read
// switchport config to Netbox (internal/device-sync, and the interfaces/
// vlans web endpoint). "" (not a switchport) clears Netbox's mode.
func SwitchportModeToNetboxMode(mode string) any {
	switch mode {
	case "access":
		return "access"
	case "trunk":
		return "tagged"
	case "dot1q-tunnel":
		return "q-in-q"
	default:
		return nil
	}
}

// NetboxModeToSwitchportMode is the inverse of SwitchportModeToNetboxMode,
// used when syncing Netbox's interface "mode" into factum's own
// Interface.SwitchportMode (internal/netbox's syncInterfaces). Netbox's
// "tagged-all" (an untagged VLAN plus every VLAN in the assigned group,
// tagged) has no equivalent in this codebase's switchport vocabulary, so it
// maps to "trunk" like "tagged" does - both write "switchport trunk allowed
// vlan ..." in this codebase's driver-write direction.
func NetboxModeToSwitchportMode(mode string) string {
	switch mode {
	case "access":
		return "access"
	case "tagged", "tagged-all":
		return "trunk"
	case "q-in-q":
		return "dot1q-tunnel"
	default:
		return ""
	}
}

// InterfaceServiceRef is the minimal service info needed to link to and
// label a service from an interface listing, without pulling in the whole
// Service record.
type InterfaceServiceRef struct {
	ID        uint   `json:"id"`
	ServiceID string `json:"service_id"`
}

type Address struct {
	FactumModel
	AddressID uint `json:"address_id"`
	// InterfaceID is the port this address is assigned to. 0 means the
	// address is not connected to a device.
	InterfaceID uint   `json:"interface_id" gorm:"index"`
	NetboxID    uint   `json:"netbox_id"`
	Address     string `json:"address" gorm:"type:varchar(80)"`
	Status      string `json:"status" gorm:"type:varchar(64)"`
	Description string `json:"description" gorm:"type:varchar(255)"`
	Comments    string `json:"comments" gorm:"type:text"`
	// PrefixID is the most-specific allocated ipam_prefixes row that
	// contains this address. Prefix length and VRF are read from that
	// row rather than parsed from Address / the denormalized VRF name.
	PrefixID *uint `json:"prefix_id" gorm:"index"`
	// DNSName is Netbox ipam.IPAddress.dns_name, validated at Netbox sync.
	DNSName string `json:"dns_name" gorm:"type:varchar(255)"`
	// VRF is the name of the VRF this address belongs to, "" for
	// global/default VRF - mirrors netboxtool.NBAddress.VRF. Kept in
	// sync with the related prefix's VRF when PrefixID is set.
	VRF string `json:"vrf" gorm:"type:varchar(255)"`
	// Role is Netbox's native ipam.IPAddress.role (e.g. "anycast"), not a
	// custom field - hence no Cf prefix, unlike Interface.CfRole.
	Role string `json:"role" gorm:"type:varchar(255)"`
}

// AddressCreateDTO is the writable subset of Address. NetboxID is never
// accepted from the client — Factum-created rows stay NetboxID=0.
type AddressCreateDTO struct {
	InterfaceID uint   `json:"interface_id"`
	Address     string `json:"address"`
	DNSName     string `json:"dns_name"`
	VRF         string `json:"vrf"`
	Role        string `json:"role"`
	PrefixID    *uint  `json:"prefix_id"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Comments    string `json:"comments"`
	// Management, when set, assigns or clears this address as the device's
	// primary IPv4 or IPv6 (Device.PrimaryIPv4ID / PrimaryIPv6ID). nil
	// leaves the existing primary assignment unchanged (aside from
	// keeping the denormalized address string in sync).
	Management *bool `json:"management"`
	// Netbox also creates or updates the address in NetBox. An address that
	// already has a NetBox id is always written there.
	Netbox bool `json:"netbox"`
}

// Connection is a direct interface-to-interface cable. NetBox-synced rows
// keep NetboxID set (partial unique index WHERE netbox_id <> 0) and are
// read-only here. Factum-created cables keep NetboxID=0 and can be
// created, retimed, and deleted from the Connections page.
type Connection struct {
	FactumModel
	// NetboxID uniqueness is a partial index WHERE netbox_id <> 0 so many
	// Factum-local cables (netbox_id=0) can coexist.
	NetboxID     uint   `json:"netbox_id"`
	DeviceAID    uint   `json:"device_a_id" gorm:"index"`
	InterfaceAID uint   `json:"interface_a_id" gorm:"index"`
	DeviceBID    uint   `json:"device_b_id" gorm:"index"`
	InterfaceBID uint   `json:"interface_b_id" gorm:"index"`
	Label        string `json:"label" gorm:"type:varchar(255)"`
	// Cable attributes copied from NetBox. Front and rear ports and patch
	// panels are not stored: a connection is one interface-to-interface cable.
	CableType   string  `json:"cable_type" gorm:"column:cable_type;type:varchar(64)"`
	Status      string  `json:"status" gorm:"type:varchar(32)"`
	Color       string  `json:"color" gorm:"type:varchar(16)"`
	Length      float64 `json:"length"`
	LengthUnit  string  `json:"length_unit" gorm:"type:varchar(8)"`
	Description string  `json:"description" gorm:"type:varchar(255)"`
	Comments    string  `json:"comments" gorm:"type:text"`
	Tenant      string  `json:"tenant" gorm:"type:varchar(255)"`
}

// ConnectionWriteDTO is the body for POST/PUT /api/dcim/connections.
// Device IDs are taken from the chosen interfaces, not the client.
type ConnectionWriteDTO struct {
	InterfaceAID uint    `json:"interface_a_id"`
	InterfaceBID uint    `json:"interface_b_id"`
	Label        string  `json:"label"`
	CableType    string  `json:"cable_type"`
	Status       string  `json:"status"`
	Color        string  `json:"color"`
	Length       float64 `json:"length"`
	LengthUnit   string  `json:"length_unit"`
	Description  string  `json:"description"`
	Comments     string  `json:"comments"`
	Tenant       string  `json:"tenant"`
}

const (
	SiteSourceFactum = "factum"
	SiteSourceNetbox = "netbox"

	// SiteNetboxKind* is the NetBox object a synced row came from.
	// Factum-created sites leave this empty. Region/site/location IDs
	// occupy separate NetBox sequences, so uniqueness is (kind, id).
	SiteNetboxKindRegion   = "region"
	SiteNetboxKindSite     = "site"
	SiteNetboxKindLocation = "location"
)

// Site is one node in the Organization sites tree. NetBox regions, sites
// and locations all map onto this table (parented the same way they nest
// in NetBox); operators can also create sites here (source=factum). GPS
// is optional — the network map only plots rows that have coordinates.
// The same hierarchy is mirrored into the config tree for Provisioning.
type Site struct {
	FactumModel
	ParentID        *uint   `json:"parent_id" gorm:"index"`
	Name            string  `json:"name" gorm:"type:varchar(255);not null"`
	Slug            string  `json:"slug" gorm:"type:varchar(255)"`
	Source          string  `json:"source" gorm:"type:varchar(32)"`
	NetboxKind      string  `json:"netbox_kind" gorm:"type:varchar(32)"`
	NetboxID        uint    `json:"netbox_id"`
	Latitude        float64 `json:"latitude"`
	Longitude       float64 `json:"longitude"`
	Status          string  `json:"status" gorm:"type:varchar(64)"`
	Facility        string  `json:"facility" gorm:"type:varchar(255)"`
	TimeZone        string  `json:"time_zone" gorm:"type:varchar(64)"`
	Description     string  `json:"description" gorm:"type:varchar(255)"`
	PhysicalAddress string  `json:"physical_address" gorm:"type:text"`
	ShippingAddress string  `json:"shipping_address" gorm:"type:text"`
	Comments        string  `json:"comments" gorm:"type:text"`
	Tenant          string  `json:"tenant" gorm:"type:varchar(255)"`
	// ASNs is a comma-separated list of ASN numbers assigned to the site.
	ASNs string `json:"asns" gorm:"column:asns;type:text"`
}

// SiteDTO is the create/update body for /api/sites. Source/NetboxKind/
// NetboxID are sync-managed and excluded so a caller cannot fake a NetBox
// origin or rewrite the import key. Netbox asks Factum to create the site
// in NetBox as well. A child of a site that already exists in NetBox is
// always created there, whether or not Netbox is set.
type SiteDTO struct {
	ID              uint    `json:"id"`
	ParentID        *uint   `json:"parent_id"`
	Name            string  `json:"name"`
	Latitude        float64 `json:"latitude"`
	Longitude       float64 `json:"longitude"`
	Netbox          bool    `json:"netbox"`
	Status          string  `json:"status"`
	Facility        string  `json:"facility"`
	TimeZone        string  `json:"time_zone"`
	Description     string  `json:"description"`
	PhysicalAddress string  `json:"physical_address"`
	ShippingAddress string  `json:"shipping_address"`
	Comments        string  `json:"comments"`
	Tenant          string  `json:"tenant"`
	ASNs            string  `json:"asns"`
}

func (s *Site) BeforeCreate(tx *gorm.DB) error {
	if strings.TrimSpace(s.Slug) == "" {
		s.Slug = Slugify(s.Name)
	}
	if s.Source == "" {
		if s.NetboxID != 0 {
			s.Source = SiteSourceNetbox
		} else {
			s.Source = SiteSourceFactum
		}
	}
	if s.NetboxID != 0 && s.NetboxKind == "" {
		s.NetboxKind = SiteNetboxKindSite
	}
	return nil
}

func (s *Site) BeforeUpdate(tx *gorm.DB) error {
	if strings.TrimSpace(s.Slug) == "" {
		s.Slug = Slugify(s.Name)
	}
	return nil
}

func (s Site) HasCoordinates() bool {
	return s.Latitude != 0 || s.Longitude != 0
}

func (s Site) IsLocal() bool {
	return s.Source != SiteSourceNetbox
}

// Manufacturer is the shared DCIM catalog (NetBox dcim.Manufacturer).
// Source is "netbox" when upserted from sync, "factum" when created in the UI.
type Manufacturer struct {
	FactumModel
	Name     string `json:"name" gorm:"type:varchar(255);uniqueIndex;not null"`
	Slug     string `json:"slug" gorm:"type:varchar(255);uniqueIndex;not null"`
	Source   string `json:"source" gorm:"type:varchar(32)"`
	NetboxID uint   `json:"netbox_id"`
}

type ManufacturerDTO struct {
	ID     uint   `json:"id"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Netbox bool   `json:"netbox"`
}

func (m *Manufacturer) BeforeCreate(tx *gorm.DB) error {
	if strings.TrimSpace(m.Slug) == "" {
		m.Slug = Slugify(m.Name)
	}
	if m.Source == "" {
		m.Source = "factum"
	}
	return nil
}

func (m *Manufacturer) BeforeUpdate(tx *gorm.DB) error {
	if strings.TrimSpace(m.Slug) == "" {
		m.Slug = Slugify(m.Name)
	}
	return nil
}

// DeviceType is the shared DCIM catalog (NetBox dcim.DeviceType).
type DeviceType struct {
	FactumModel
	ManufacturerID uint   `json:"manufacturer_id" gorm:"index;not null"`
	Model          string `json:"model" gorm:"type:varchar(255);not null"`
	Slug           string `json:"slug" gorm:"type:varchar(255);not null"`
	PlatformID     uint   `json:"platform_id" gorm:"index"`
	// VM marks this catalog row as a virtual machine. NetBox sync sets it
	// from the device being imported (virtualization.VirtualMachine).
	VM       bool   `json:"vm"`
	Source   string `json:"source" gorm:"type:varchar(32)"`
	NetboxID uint   `json:"netbox_id"`
	// HeightTicks is physical height in half-U ticks (2 ticks = 1U).
	// nil means unknown — never treat as 1U.
	HeightTicks *int   `json:"height_ticks"`
	FullDepth   *bool  `json:"full_depth"`
	FrontImage  string `json:"front_image" gorm:"type:varchar(512)"`
	RearImage   string `json:"rear_image" gorm:"type:varchar(512)"`
}

type DeviceTypeDTO struct {
	ID             uint   `json:"id"`
	ManufacturerID uint   `json:"manufacturer_id"`
	Model          string `json:"model"`
	Slug           string `json:"slug"`
	PlatformID     uint   `json:"platform_id"`
	VM             bool   `json:"vm"`
	HeightTicks    *int   `json:"height_ticks"`
	FullDepth      *bool  `json:"full_depth"`
	FrontImage     string `json:"front_image"`
	RearImage      string `json:"rear_image"`
	Netbox         bool   `json:"netbox"`
}

func (d *DeviceType) BeforeCreate(tx *gorm.DB) error {
	if strings.TrimSpace(d.Slug) == "" {
		d.Slug = Slugify(d.Model)
	}
	if d.Source == "" {
		d.Source = "factum"
	}
	return nil
}

func (d *DeviceType) BeforeUpdate(tx *gorm.DB) error {
	if strings.TrimSpace(d.Slug) == "" {
		d.Slug = Slugify(d.Model)
	}
	return nil
}

func (d *DeviceType) BeforeDelete(tx *gorm.DB) error {
	return tx.Where("device_type_id = ?", d.ID).Delete(&InterfaceTemplate{}).Error
}

// InterfaceTemplate is a port defined on a DeviceType (NetBox
// dcim.InterfaceTemplate). Copied onto a device when that device is
// created locally, and shown under DCIM → Device types.
// AlarmTimeperiod is the default SLA for that port. NetBox templates
// cannot store it, so it stays on this Factum row even when the rest of
// the template is synced from NetBox.
type InterfaceTemplate struct {
	FactumModel
	DeviceTypeID    uint   `json:"device_type_id" gorm:"uniqueIndex:idx_interface_templates_type_name;not null"`
	Name            string `json:"name" gorm:"uniqueIndex:idx_interface_templates_type_name;type:varchar(255);not null"`
	Type            string `json:"type" gorm:"type:varchar(255)"`
	Label           string `json:"label" gorm:"type:varchar(255)"`
	Description     string `json:"description" gorm:"type:varchar(255)"`
	AlarmTimeperiod string `json:"alarm_timeperiod" gorm:"type:varchar(255)"`
	Source          string `json:"source" gorm:"type:varchar(32)"`
	NetboxID        uint   `json:"netbox_id"`
}

type InterfaceTemplateDTO struct {
	ID              uint   `json:"id"`
	DeviceTypeID    uint   `json:"device_type_id"`
	Name            string `json:"name"`
	Type            string `json:"type"`
	Label           string `json:"label"`
	Description     string `json:"description"`
	AlarmTimeperiod string `json:"alarm_timeperiod"`
}

func (t *InterfaceTemplate) BeforeCreate(tx *gorm.DB) error {
	if t.Source == "" {
		t.Source = "factum"
	}
	return nil
}

// InterfaceCreateDTO is the POST/PUT /api/dcim/interfaces body for a
// Factum-local device interface (NetboxID stays 0).
type InterfaceCreateDTO struct {
	ID          uint   `json:"id"`
	DeviceID    uint   `json:"device_id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description"`
	VRF         string `json:"vrf"`
	Enabled     *bool  `json:"enabled"`
	MACAddress  string `json:"mac_address"`
	MTU         *int   `json:"mtu"`
	Speed       *int   `json:"speed"`
	Duplex      string `json:"duplex"`
	WWN         string `json:"wwn"`
	MgmtOnly    *bool  `json:"mgmt_only"`
}

// Platform is the shared DCIM catalog (NetBox dcim.Platform).
// Slug is what drivers match on (eos, sros, vrp, …).
type Platform struct {
	FactumModel
	Name           string `json:"name" gorm:"type:varchar(255);uniqueIndex;not null"`
	Slug           string `json:"slug" gorm:"type:varchar(255);uniqueIndex;not null"`
	ManufacturerID uint   `json:"manufacturer_id"`
	Source         string `json:"source" gorm:"type:varchar(32)"`
	NetboxID       uint   `json:"netbox_id"`
}

type PlatformDTO struct {
	ID             uint   `json:"id"`
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	ManufacturerID uint   `json:"manufacturer_id"`
	Netbox         bool   `json:"netbox"`
}

// NormalizeConfigContext returns a JSON object. Empty, null, and
// anything that is not an object become {}.
func NormalizeConfigContext(raw json.RawMessage) json.RawMessage {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || !json.Valid(b) || b[0] != '{' {
		return json.RawMessage(`{}`)
	}
	return append(json.RawMessage(nil), b...)
}

func (d *Device) BeforeCreate(tx *gorm.DB) error {
	d.ConfigContext = NormalizeConfigContext(d.ConfigContext)
	return nil
}

func (p *Platform) BeforeCreate(tx *gorm.DB) error {
	if strings.TrimSpace(p.Slug) == "" {
		p.Slug = Slugify(p.Name)
	}
	if p.Source == "" {
		p.Source = "factum"
	}
	return nil
}

func (p *Platform) BeforeUpdate(tx *gorm.DB) error {
	if strings.TrimSpace(p.Slug) == "" {
		p.Slug = Slugify(p.Name)
	}
	return nil
}

// DeviceRole is the shared DCIM catalog (NetBox dcim.DeviceRole).
// Device.Role stays the display name and Device.RoleID stays the NetBox
// role id. A rename during sync updates devices that still point at that id.
type DeviceRole struct {
	FactumModel
	Name        string `json:"name" gorm:"type:varchar(255);not null"`
	Slug        string `json:"slug" gorm:"type:varchar(255);not null"`
	Color       string `json:"color" gorm:"type:varchar(6)"`
	Description string `json:"description" gorm:"type:text"`
	VMRole      bool   `json:"vm_role"`
	Source      string `json:"source" gorm:"type:varchar(32)"`
	NetboxID    uint   `json:"netbox_id"`
}

func (r *DeviceRole) BeforeCreate(tx *gorm.DB) error {
	if strings.TrimSpace(r.Slug) == "" {
		r.Slug = Slugify(r.Name)
	}
	if r.Source == "" {
		r.Source = "factum"
	}
	return nil
}

func (r *DeviceRole) BeforeUpdate(tx *gorm.DB) error {
	if strings.TrimSpace(r.Slug) == "" {
		r.Slug = Slugify(r.Name)
	}
	return nil
}

// DeviceRoleDTO is the write body for DCIM device roles. Netbox asks
// Factum to create or update the role in NetBox. A role already stored
// with source netbox is always written there. Omit Netbox to keep the
// role in Factum only.
type DeviceRoleDTO struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Color       string `json:"color"`
	Description string `json:"description"`
	VMRole      bool   `json:"vm_role"`
	Netbox      bool   `json:"netbox"`
}

// InterfaceType is a DCIM catalog row for NetBox interface.type choices
// (e.g. "1000base-t"). NetBox has no interface-types resource; full sync
// fills this from OPTIONS /api/dcim/interfaces/. Factum-local rows can be
// added in the GUI. Value is what interfaces and templates store.
type InterfaceType struct {
	FactumModel
	Value     string `json:"value" gorm:"type:varchar(255);uniqueIndex;not null"`
	Label     string `json:"label" gorm:"type:varchar(255);not null"`
	Source    string `json:"source" gorm:"type:varchar(32)"`
	SortOrder int    `json:"sort_order"`
}

type InterfaceTypeDTO struct {
	ID        uint   `json:"id"`
	Value     string `json:"value"`
	Label     string `json:"label"`
	SortOrder int    `json:"sort_order"`
}

func (t *InterfaceType) BeforeCreate(tx *gorm.DB) error {
	t.Value = strings.TrimSpace(t.Value)
	if strings.TrimSpace(t.Label) == "" {
		t.Label = t.Value
	}
	if t.Source == "" {
		t.Source = "factum"
	}
	return nil
}

func (t *InterfaceType) BeforeUpdate(tx *gorm.DB) error {
	t.Value = strings.TrimSpace(t.Value)
	if strings.TrimSpace(t.Label) == "" {
		t.Label = t.Value
	}
	return nil
}

// AlarmTimeperiodChoice is one value of the NetBox custom field
// alarm_timeperiod. Full sync copies the field's choice set. Factum-local
// rows are added in the GUI when NetBox integration is off. Value is what
// a template, interface, or device stores.
type AlarmTimeperiodChoice struct {
	FactumModel
	Value     string `json:"value" gorm:"type:varchar(255);uniqueIndex;not null"`
	Label     string `json:"label" gorm:"type:varchar(255);not null"`
	Source    string `json:"source" gorm:"type:varchar(32)"`
	SortOrder int    `json:"sort_order"`
}

type AlarmTimeperiodChoiceDTO struct {
	ID        uint   `json:"id"`
	Value     string `json:"value"`
	Label     string `json:"label"`
	SortOrder int    `json:"sort_order"`
}

func (t *AlarmTimeperiodChoice) BeforeCreate(tx *gorm.DB) error {
	t.Value = strings.TrimSpace(t.Value)
	if strings.TrimSpace(t.Label) == "" {
		t.Label = t.Value
	}
	if t.Source == "" {
		t.Source = "factum"
	}
	return nil
}

func (t *AlarmTimeperiodChoice) BeforeUpdate(tx *gorm.DB) error {
	t.Value = strings.TrimSpace(t.Value)
	if strings.TrimSpace(t.Label) == "" {
		t.Label = t.Value
	}
	return nil
}

var slugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify turns a catalog name into a URL/NetBox-style slug.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugNonAlnum.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// DeviceCreateDTO is the POST/PUT /api/device body. A Factum-only create
// keeps NetboxID 0 and CfSource "factum". CreateInNetbox also writes the
// device to NetBox and stamps those ids. Manufacturer/model/platform
// strings on Device are copied from the catalog rows at create time.
// Pointer bools distinguish omitted (leave existing / default) from false.
// Interfaces are ignored on update. CreateInNetbox on update publishes a
// device that is still only in Factum.
type DeviceCreateDTO struct {
	Name         string `json:"name"`
	DeviceTypeID uint   `json:"device_type_id"`
	PlatformID   uint   `json:"platform_id"`
	SiteID       uint   `json:"site_id"`
	Site         string `json:"site"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	// PrimaryIPv4/PrimaryIPv6 on this DTO are ignored. Primary addresses
	// are assigned by referencing an interface address (management IP).
	PrimaryIPv4 string `json:"primary_ipv4"`
	PrimaryIPv6 string `json:"primary_ipv6"`
	Comments    string `json:"comments"`
	Description string `json:"description"`
	Serial      string `json:"serial"`
	AssetTag    string `json:"asset_tag"`
	Airflow     string `json:"airflow"`
	Tenant      string `json:"tenant"`
	Enabled     *bool  `json:"enabled"`
	// VM is set when this device is a virtual machine. Nil on create means
	// a physical device. A virtual machine has no device type. An update
	// cannot change the flag.
	VM *bool `json:"vm"`
	// StartOnBoot, VCPUs, Memory, and Disk are virtual-machine resources.
	// Nil on update leaves the stored value. 0 clears vcpus, memory, or
	// disk. Memory and disk are megabytes. StartOnBoot is on, off, or
	// laststate; nil on create means off. A physical device clears them.
	StartOnBoot       *string  `json:"start_on_boot"`
	VCPUs             *float64 `json:"vcpus"`
	Memory            *int     `json:"memory"`
	Disk              *int     `json:"disk"`
	ClusterName       string   `json:"cluster_name"`
	ClusterType       string   `json:"cluster_type"`
	ClusterGroup      string   `json:"cluster_group"`
	HostDeviceID      uint     `json:"host_device_id"`
	CfLocation        string   `json:"cf_location"`
	CfMonitorIcinga   *bool    `json:"cf_monitor_icinga"`
	CfMonitorLibrenms *bool    `json:"cf_monitor_librenms"`
	CfMonitorGrafana  *bool    `json:"cf_monitor_grafana"`
	CfBackupOxidized  *bool    `json:"cf_backup_oxidized"`
	CfAlarmInterfaces *bool    `json:"cf_alarm_interfaces"`
	// Alarm timeperiod and destination are the device-level SLA fields.
	// Empty leaves a blank. A linked save also pushes them as NetBox
	// custom fields.
	CfAlarmTimeperiod  string `json:"cf_alarm_timeperiod"`
	CfAlarmDestination string `json:"cf_alarm_destination"`
	// SNMPCommunity, NetconfPort, and ConfigContext are what destinations
	// and Jet templates read. A linked save stores them here. The next
	// NetBox sync rewrites them from the rendered config context.
	SNMPCommunity string          `json:"snmp_community"`
	NetconfPort   int             `json:"netconf_port"`
	ConfigContext json.RawMessage `json:"config_context"`
	OpticalKind   string          `json:"optical_kind"`
	// CreateInNetbox also creates the device, its interfaces, and the
	// addresses below in NetBox. On update it publishes a still-local device.
	CreateInNetbox bool `json:"create_in_netbox"`
	// Interfaces carries addresses to assign after the device type's
	// templates are copied. Ignored on update.
	Interfaces []DeviceInterfaceInput `json:"interfaces"`
}

// DeviceInterfaceInput is one interface on a device being created.
// Name matches a device-type template, or is created when it does not.
type DeviceInterfaceInput struct {
	Name      string               `json:"name"`
	Type      string               `json:"type"`
	Addresses []DeviceAddressInput `json:"addresses"`
}

// DeviceAddressInput is one address to put on that interface.
// Primary marks it as the device's primary address for its family.
type DeviceAddressInput struct {
	Address  string `json:"address"`
	DNSName  string `json:"dns_name"`
	VRF      string `json:"vrf"`
	Role     string `json:"role"`
	PrefixID uint   `json:"prefix_id"`
	Primary  bool   `json:"primary"`
}

// Tag is shared by device-tags and interface-tags: exactly one of
// DeviceID/InterfaceID is set, the other is nil (SQL NULL). They are
// pointers rather than plain uint so the unused side is stored as NULL,
// not 0 -- the fk_devices_tags/fk_interfaces_tags constraints reject a
// literal 0 since no device/interface has id 0.
type Tag struct {
	FactumModel
	DeviceID    *uint  `json:"device_id"`
	InterfaceID *uint  `json:"interface_id"`
	NetboxID    uint   `json:"netbox_id"`
	Name        string `json:"name" gorm:"type:varchar(255)"`
}

// IsTag reports whether the device has a tag with the given name.
func (d *Device) IsTag(name string) bool {
	return hasTag(d.Tags, name)
}

// IsTag reports whether the interface has a tag with the given name.
func (i *Interface) IsTag(name string) bool {
	return hasTag(i.Tags, name)
}

func hasTag(tags []Tag, name string) bool {
	for _, t := range tags {
		if t.Name == name {
			return true
		}
	}
	return false
}
