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
