package models

import (
	"time"

	"gorm.io/gorm"
)

// MonitorTarget is a device (or other resource) scheduled for native polling.
type MonitorTarget struct {
	FactumModel
	ResourceKind  string `json:"resource_kind" gorm:"type:varchar(64);not null;default:device;uniqueIndex:idx_monitor_targets_resource"`
	ResourceID    uint   `json:"resource_id" gorm:"not null;uniqueIndex:idx_monitor_targets_resource"`
	Protocol      string `json:"protocol" gorm:"type:varchar(32);not null;default:snmp"`
	Address       string `json:"address" gorm:"type:varchar(255);not null;default:''"`
	CredentialRef string `json:"credential_ref" gorm:"type:varchar(255);not null;default:''"`
	Enabled       bool   `json:"enabled" gorm:"not null;default:true;index"`
}

func (t *MonitorTarget) BeforeCreate(tx *gorm.DB) error {
	if t.ResourceKind == "" {
		t.ResourceKind = "device"
	}
	if t.Protocol == "" {
		t.Protocol = "snmp"
	}
	return nil
}

// MonitorCheck is one scheduled check against a target (e.g. snmp_ifmib).
type MonitorCheck struct {
	FactumModel
	TargetID        uint   `json:"target_id" gorm:"not null;index"`
	CheckType       string `json:"check_type" gorm:"type:varchar(64);not null;default:snmp_ifmib;index"`
	IntervalSeconds int    `json:"interval_seconds" gorm:"not null;default:60"`
	TimeoutSeconds  int    `json:"timeout_seconds" gorm:"not null;default:10"`
	Config          string `json:"config" gorm:"type:jsonb;not null;default:'{}'"`
	Generation      uint64 `json:"generation" gorm:"not null;default:1"`
	Enabled         bool   `json:"enabled" gorm:"not null;default:true"`
}

func (c *MonitorCheck) BeforeCreate(tx *gorm.DB) error {
	if c.CheckType == "" {
		c.CheckType = "snmp_ifmib"
	}
	if c.IntervalSeconds == 0 {
		c.IntervalSeconds = 60
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = 10
	}
	if c.Config == "" {
		c.Config = "{}"
	}
	if c.Generation == 0 {
		c.Generation = 1
	}
	return nil
}

// MonitorAssignment leases a check to a collector perspective.
// Unique on (check_id, collector_id) so independent perspectives do not collapse.
type MonitorAssignment struct {
	FactumModel
	CheckID          uint       `json:"check_id" gorm:"not null;uniqueIndex:idx_monitor_assignments_check_collector"`
	CollectorID      string     `json:"collector_id" gorm:"type:varchar(128);not null;default:local;uniqueIndex:idx_monitor_assignments_check_collector;index"`
	LeaseUntil       *time.Time `json:"lease_until"`
	Epoch            uint64     `json:"epoch" gorm:"not null;default:1"`
	ConfigGeneration uint64     `json:"config_generation" gorm:"not null;default:1"`
}

func (a *MonitorAssignment) BeforeCreate(tx *gorm.DB) error {
	if a.CollectorID == "" {
		a.CollectorID = "local"
	}
	if a.Epoch == 0 {
		a.Epoch = 1
	}
	if a.ConfigGeneration == 0 {
		a.ConfigGeneration = 1
	}
	return nil
}

// MonitorCheckState is the latest operational state for a check/perspective.
type MonitorCheckState struct {
	FactumModel
	CheckID       uint       `json:"check_id" gorm:"not null;uniqueIndex:idx_monitor_check_states_check_perspective"`
	PerspectiveID string     `json:"perspective_id" gorm:"type:varchar(128);not null;default:local;uniqueIndex:idx_monitor_check_states_check_perspective"`
	State         string     `json:"state" gorm:"type:varchar(32);not null;default:unknown"`
	HardState     string     `json:"hard_state" gorm:"type:varchar(32);not null;default:unknown"`
	LastObserved  *time.Time `json:"last_observed"`
	LastSeq       uint64     `json:"last_seq" gorm:"not null;default:0"`
	Attempt       int        `json:"attempt" gorm:"not null;default:0"`
	Message       string     `json:"message" gorm:"type:text;not null;default:''"`
}

func (s *MonitorCheckState) BeforeCreate(tx *gorm.DB) error {
	if s.PerspectiveID == "" {
		s.PerspectiveID = "local"
	}
	if s.State == "" {
		s.State = "unknown"
	}
	if s.HardState == "" {
		s.HardState = "unknown"
	}
	return nil
}

// MonitorIfaceMap caches the last-seen SNMP ifIndex for a Factum interface.
// Series identity is always Interface.ID (resource_id); ifIndex is advisory.
type MonitorIfaceMap struct {
	FactumModel
	DeviceID    uint       `json:"device_id" gorm:"not null;index:idx_monitor_iface_maps_device_ifindex"`
	InterfaceID uint       `json:"interface_id" gorm:"not null;uniqueIndex:idx_monitor_iface_maps_interface"`
	IfIndex     int        `json:"if_index" gorm:"not null;default:0;index:idx_monitor_iface_maps_device_ifindex"`
	IfName      string     `json:"if_name" gorm:"type:varchar(255);not null;default:''"`
	LastSeen    *time.Time `json:"last_seen"`
}

// MonitorCollector is a registered collector perspective (heartbeat / lease owner).
type MonitorCollector struct {
	FactumModel
	CollectorID       string     `json:"collector_id" gorm:"type:varchar(128);not null;uniqueIndex:idx_monitor_collectors_collector_id"`
	Site              string     `json:"site" gorm:"type:varchar(128);not null;default:''"`
	Capabilities      string     `json:"capabilities" gorm:"type:text;not null;default:''"`
	LastSeen          *time.Time `json:"last_seen" gorm:"index"`
	Version           string     `json:"version" gorm:"type:varchar(64);not null;default:''"`
	DesiredGeneration uint64     `json:"desired_generation" gorm:"not null;default:1"`
}

func (c *MonitorCollector) BeforeCreate(tx *gorm.DB) error {
	if c.CollectorID == "" {
		c.CollectorID = "local"
	}
	if c.DesiredGeneration == 0 {
		c.DesiredGeneration = 1
	}
	return nil
}

// Incident status values (monitor_incidents.status).
const (
	IncidentOpen     = "open"
	IncidentAcked    = "acked"
	IncidentResolved = "resolved"
)

// Outbox status / channel values.
const (
	OutboxPending = "pending"
	OutboxLeased  = "leased"
	OutboxSent    = "sent"
	OutboxDead    = "dead"

	OutboxChannelEmail   = "email"
	OutboxChannelWebhook = "webhook"

	OutboxEventProblem  = "problem"
	OutboxEventRecovery = "recovery"
	OutboxEventAck      = "ack"

	NotificationOwnerIcinga = "icinga"
	NotificationOwnerNative = "native"
	NotificationOwnerNone   = "none"

	SilenceScopeResource    = "resource"
	SilenceScopeCheck       = "check"
	SilenceScopeFingerprint = "fingerprint"
	SilenceScopeGlobal      = "global"
)

// MonitorIncident is one active or historical alert for a fingerprint.
// At most one row with status open|acked per fingerprint (partial unique index).
type MonitorIncident struct {
	FactumModel
	Fingerprint        string     `json:"fingerprint" gorm:"type:varchar(512);not null;index"`
	CheckID            uint       `json:"check_id" gorm:"not null;default:0;index"`
	CheckType          string     `json:"check_type" gorm:"type:varchar(64);not null;default:''"`
	ResourceKind       string     `json:"resource_kind" gorm:"type:varchar(64);not null;default:device"`
	ResourceID         uint       `json:"resource_id" gorm:"not null;default:0;index"`
	PerspectiveID      string     `json:"perspective_id" gorm:"type:varchar(128);not null;default:local"`
	Severity           string     `json:"severity" gorm:"type:varchar(32);not null;default:critical"`
	Status             string     `json:"status" gorm:"type:varchar(32);not null;default:open;index"`
	OpenedAt           time.Time  `json:"opened_at" gorm:"not null"`
	ResolvedAt         *time.Time `json:"resolved_at"`
	LastSeen           *time.Time `json:"last_seen"`
	AckedAt            *time.Time `json:"acked_at"`
	AckedBy            string     `json:"acked_by" gorm:"type:varchar(255);not null;default:''"`
	AckReason          string     `json:"ack_reason" gorm:"type:text;not null;default:''"`
	Message            string     `json:"message" gorm:"type:text;not null;default:''"`
	Site               string     `json:"site" gorm:"type:varchar(255);not null;default:''"`
	NotificationOwner  string     `json:"notification_owner" gorm:"type:varchar(32);not null;default:native"`
}

func (i *MonitorIncident) BeforeCreate(tx *gorm.DB) error {
	if i.ResourceKind == "" {
		i.ResourceKind = "device"
	}
	if i.PerspectiveID == "" {
		i.PerspectiveID = "local"
	}
	if i.Status == "" {
		i.Status = IncidentOpen
	}
	if i.Severity == "" {
		i.Severity = "critical"
	}
	if i.NotificationOwner == "" {
		i.NotificationOwner = NotificationOwnerNative
	}
	if i.OpenedAt.IsZero() {
		i.OpenedAt = time.Now().UTC()
	}
	return nil
}

// MonitorIncidentEvent is an audit / lifecycle row for an incident.
type MonitorIncidentEvent struct {
	FactumModel
	IncidentID uint      `json:"incident_id" gorm:"not null;index"`
	EventTime  time.Time `json:"event_time" gorm:"not null"`
	Actor      string    `json:"actor" gorm:"type:varchar(255);not null;default:''"`
	Action     string    `json:"action" gorm:"type:varchar(64);not null"`
	Details    string    `json:"details" gorm:"type:text;not null;default:''"`
}

// MonitorSilence suppresses notifications for a scope (not raw health history).
// Distinct from MaintenanceWindow; MaintenanceWindowID is an optional cross-link.
type MonitorSilence struct {
	FactumModel
	ScopeKind            string    `json:"scope_kind" gorm:"type:varchar(32);not null;default:resource"`
	ResourceKind         string    `json:"resource_kind" gorm:"type:varchar(64);not null;default:''"`
	ResourceID           uint      `json:"resource_id" gorm:"not null;default:0;index"`
	CheckID              uint      `json:"check_id" gorm:"not null;default:0"`
	Fingerprint          string    `json:"fingerprint" gorm:"type:varchar(512);not null;default:'';index"`
	StartsAt             time.Time `json:"starts_at" gorm:"not null;index"`
	EndsAt               time.Time `json:"ends_at" gorm:"not null"`
	Reason               string    `json:"reason" gorm:"type:text;not null;default:''"`
	Author               string    `json:"author" gorm:"type:varchar(255);not null;default:''"`
	MaintenanceWindowID  *uint     `json:"maintenance_window_id"`
}

func (s *MonitorSilence) BeforeCreate(tx *gorm.DB) error {
	if s.ScopeKind == "" {
		s.ScopeKind = SilenceScopeResource
	}
	return nil
}

// MonitorDependency suppresses child notifications while the parent is failing.
type MonitorDependency struct {
	FactumModel
	ParentKind     string `json:"parent_kind" gorm:"type:varchar(64);not null;uniqueIndex:idx_monitor_dependencies_edge"`
	ParentID       uint   `json:"parent_id" gorm:"not null;uniqueIndex:idx_monitor_dependencies_edge"`
	ChildKind      string `json:"child_kind" gorm:"type:varchar(64);not null;uniqueIndex:idx_monitor_dependencies_edge;index"`
	ChildID        uint   `json:"child_id" gorm:"not null;uniqueIndex:idx_monitor_dependencies_edge"`
	DependencyType string `json:"dependency_type" gorm:"type:varchar(32);not null;default:suppress"`
}

func (d *MonitorDependency) BeforeCreate(tx *gorm.DB) error {
	if d.DependencyType == "" {
		d.DependencyType = "suppress"
	}
	return nil
}

// MonitorOutbox is the transactional notification outbox (lease + retry).
type MonitorOutbox struct {
	FactumModel
	EventType   string     `json:"event_type" gorm:"type:varchar(64);not null"`
	Channel     string     `json:"channel" gorm:"type:varchar(32);not null;default:email"`
	IncidentID  uint       `json:"incident_id" gorm:"not null;default:0"`
	Fingerprint string     `json:"fingerprint" gorm:"type:varchar(512);not null;default:''"`
	Payload     string     `json:"payload" gorm:"type:text;not null;default:'{}'"`
	DeliveryKey string     `json:"delivery_key" gorm:"type:varchar(512);not null;uniqueIndex"`
	AvailableAt time.Time  `json:"available_at" gorm:"not null;index"`
	Attempts    int        `json:"attempts" gorm:"not null;default:0"`
	LeasedUntil *time.Time `json:"leased_until"`
	LeaseOwner  string     `json:"lease_owner" gorm:"type:varchar(128);not null;default:''"`
	Status      string     `json:"status" gorm:"type:varchar(32);not null;default:pending;index"`
	LastError   string     `json:"last_error" gorm:"type:text;not null;default:''"`
	SentAt      *time.Time `json:"sent_at"`
}

func (o *MonitorOutbox) BeforeCreate(tx *gorm.DB) error {
	if o.Channel == "" {
		o.Channel = OutboxChannelEmail
	}
	if o.Status == "" {
		o.Status = OutboxPending
	}
	if o.Payload == "" {
		o.Payload = "{}"
	}
	if o.AvailableAt.IsZero() {
		o.AvailableAt = time.Now().UTC()
	}
	return nil
}

// Dashboard kinds (monitor_dashboards.kind).
const (
	DashboardKindCustom    = "custom"
	DashboardKindBuiltin   = "builtin"
	DashboardKindDevice    = "device"
	DashboardKindInterface = "interface"
	DashboardKindService   = "service"
)

// MonitorDashboard is the head row for a versioned dashboard definition.
type MonitorDashboard struct {
	FactumModel
	Name            string `json:"name" gorm:"type:varchar(255);not null;index"`
	Slug            string `json:"slug" gorm:"type:varchar(128);not null;default:''"`
	OwnerUserID     uint   `json:"owner_user_id" gorm:"not null;default:0;index"`
	CurrentRevision int    `json:"current_revision" gorm:"not null;default:1"`
	Kind            string `json:"kind" gorm:"type:varchar(32);not null;default:custom;index"`
}

func (d *MonitorDashboard) BeforeCreate(tx *gorm.DB) error {
	if d.CurrentRevision == 0 {
		d.CurrentRevision = 1
	}
	if d.Kind == "" {
		d.Kind = DashboardKindCustom
	}
	return nil
}

// MonitorDashboardRevision is an immutable schemaVersioned dashboard document.
type MonitorDashboardRevision struct {
	FactumModel
	DashboardID           uint   `json:"dashboard_id" gorm:"uniqueIndex:idx_monitor_dashboard_revisions_dash_rev;not null;index"`
	Revision              int    `json:"revision" gorm:"uniqueIndex:idx_monitor_dashboard_revisions_dash_rev;not null"`
	AuthorUserID          uint   `json:"author_user_id" gorm:"not null;default:0"`
	DocumentSchemaVersion int    `json:"document_schema_version" gorm:"not null;default:1"`
	Document              string `json:"document" gorm:"type:jsonb;not null;default:'{}'"`
}

func (r *MonitorDashboardRevision) BeforeCreate(tx *gorm.DB) error {
	if r.DocumentSchemaVersion == 0 {
		r.DocumentSchemaVersion = 1
	}
	if r.Document == "" {
		r.Document = "{}"
	}
	return nil
}

// MonitorHardStateInterval is one durable hard-state span for SLA math.
// EndsAt nil means the interval is still open (current hard state).
type MonitorHardStateInterval struct {
	FactumModel
	CheckID       uint       `json:"check_id" gorm:"not null;default:0;index:idx_monitor_hard_state_intervals_check"`
	PerspectiveID string     `json:"perspective_id" gorm:"type:varchar(128);not null;default:local;index:idx_monitor_hard_state_intervals_check"`
	ResourceKind  string     `json:"resource_kind" gorm:"type:varchar(64);not null;default:device;index:idx_monitor_hard_state_intervals_resource"`
	ResourceID    uint       `json:"resource_id" gorm:"not null;default:0;index:idx_monitor_hard_state_intervals_resource"`
	State         string     `json:"state" gorm:"type:varchar(32);not null;default:unknown"`
	StartsAt      time.Time  `json:"starts_at" gorm:"not null;index:idx_monitor_hard_state_intervals_check;index:idx_monitor_hard_state_intervals_resource"`
	EndsAt        *time.Time `json:"ends_at"`
}

func (i *MonitorHardStateInterval) BeforeCreate(tx *gorm.DB) error {
	if i.PerspectiveID == "" {
		i.PerspectiveID = "local"
	}
	if i.ResourceKind == "" {
		i.ResourceKind = "device"
	}
	if i.State == "" {
		i.State = "unknown"
	}
	if i.StartsAt.IsZero() {
		i.StartsAt = time.Now().UTC()
	}
	return nil
}
