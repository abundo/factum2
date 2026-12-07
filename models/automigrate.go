package models

import "gorm.io/gorm"

// AutoMigrateAll creates the application schema via GORM. Used only by
// in-memory SQLite tests (util.MigrateDatabase's non-postgres branch).
// Production schema is internal/dbmigrate/sql, not this list.
func AutoMigrateAll(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&User{},
		&Role{},
		&LdapRoleMapping{},
		&LdapServer{},
		&PasswordResetToken{},

		&Device{},
		&VirtualChassis{},
		&Interface{},
		&InterfaceTemplate{},
		&Address{},
		&Tag{},
		&Connection{},
		&Site{},
		&Manufacturer{},
		&DeviceType{},
		&Rack{},
		&DevicePlacement{},
		&FloorPlan{},
		&FloorPlanRack{},
		&FloorPlanAnnotation{},
		&ConnectionViewLayout{},
		&Platform{},
		&DeviceRole{},
		&InterfaceType{},
		&AlarmTimeperiodChoice{},
		&OpticalKindMap{},
		&OpticalPort{},
		&OpticalXConnect{},
		&ServicePath{},
		&ServiceHop{},
		&MaintenanceWindow{},
		&MaintenanceResource{},
		&MaintenanceNotification{},
		&CustomerContact{},

		&Customer{},
		&Contact{},
		&Product{},

		&IpamNamespace{},
		&IpamNamespacePrefix{},
		&IpamVRF{},
		&IpamPrefix{},
		&IpamASNRange{},
		&IpamASN{},
		&IpamRouteTarget{},

		&DnsSOATemplate{},
		&DnsDNSSECPolicy{},
		&DnsTemplate{},
		&DnsTemplateNameserver{},
		&DnsZone{},
		&DnsZoneRecord{},

		&CertAccount{},
		&CertChallenge{},
		&Certificate{},
		&CertificateDomain{},

		&Service{},
		&Agreement{},

		&Settings{},
		&LibrenmsPendingDelete{},
		&WorkerNode{},
		&DeviceSyncAuth{},
		&RadiusClient{},
		&RadiusPolicy{},
		&RadiusEvent{},
		&LdapOU{},
		&RoleMember{},
		&Link{},
		&Job{},
		&JobTask{},
		&JobTaskEvent{},
		&JobSchedule{},

		&ConfigScope{},
		&ConfigCLIFeature{},
		&ConfigVariableDef{},
		&ConfigAssignment{},
		&ServiceType{},
		&ServiceConnectionType{},
		&ConfigMacro{},
		&ServiceEndpoint{},

		&PeeringLocalAS{},
		&PeeringRouter{},
		&PeeringTable{},
		&PeeringPrefixList{},
		&PeeringPrefixEntry{},
		&PeeringRouteMap{},
		&PeeringRouteMapClause{},
		&PeeringIX{},
		&PeeringIXLAN{},
		&PeeringIXAttachment{},
		&PeeringPNI{},
		&PeeringGroup{},
		&PeeringSession{},
		&PeeringRelationshipPolicy{},
		&PeeringSpoofACL{},
		&PeeringFetchSource{},
		&PeeringFetchRun{},
		&PeeringListChange{},
		&PeeringDevicePush{},
		&PeeringFetchRequest{},
		&PeeringCandidate{},
	); err != nil {
		return err
	}
	// Partial unique indexes GORM tags cannot express. Postgres has these
	// in the goose baseline; sqlite tests still need them here.
	for _, s := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_customers_lime_source_id ON customers (source, source_id) WHERE source = 'lime' AND source_id IS NOT NULL AND source_id != ''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_services_lime_source_id ON services (source, source_id) WHERE source = 'lime' AND source_id IS NOT NULL AND source_id != ''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_contacts_lime_source_id ON contacts (source, source_id) WHERE source = 'lime' AND source_id IS NOT NULL AND source_id != ''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_devices_netbox_id_vm ON devices (vm, netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_device_types_manufacturer_model ON device_types (manufacturer_id, model)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_manufacturers_netbox_id ON manufacturers (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_device_types_netbox_id ON device_types (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_platforms_netbox_id ON platforms (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_device_roles_netbox_id ON device_roles (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_device_roles_slug_factum ON device_roles (slug) WHERE source != 'netbox'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_device_roles_slug_netbox ON device_roles (slug) WHERE source = 'netbox'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_interfaces_device_id_netbox_id ON interfaces (device_id, netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_interfaces_device_id_name ON interfaces (device_id, name)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_interface_templates_netbox_id ON interface_templates (netbox_id) WHERE netbox_id != 0`,
		`DROP INDEX IF EXISTS idx_sites_netbox_id`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_sites_netbox_kind_id ON sites (netbox_kind, netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_config_scopes_netbox_kind_id ON config_scopes (netbox_kind, netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_vrfs_netbox_id ON ipam_vrfs (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_prefixes_netbox_id ON ipam_prefixes (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_asn_ranges_netbox_id ON ipam_asn_ranges (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_asns_netbox_id ON ipam_asns (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_route_targets_netbox_id ON ipam_route_targets (netbox_id) WHERE netbox_id != 0`,
		`DROP INDEX IF EXISTS idx_ipam_alloc_ns_pfx`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_alloc_ns_pfx ON ipam_prefixes (namespace_id, prefix) WHERE COALESCE(netbox_id, 0) = 0`,
		`DROP INDEX IF EXISTS idx_ipam_vrf_ns_name`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_vrfs_name ON ipam_vrfs (name) WHERE NOT is_default`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_racks_netbox_id ON racks (netbox_id) WHERE netbox_id != 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_prefix_entry_canon ON peering_prefix_entry (list_id, prefix, COALESCE(ge, -1), COALESCE(le, -1))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_device_push_canon ON peering_device_push (device_id, object_kind, object_id, COALESCE(change_id, 0))`,
	} {
		if err := db.Exec(s).Error; err != nil {
			return err
		}
	}
	return nil
}
