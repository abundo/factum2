package devicesync

//
// factum2-device-sync-cli fetches its config (vrf_in_global/device_states/
// device_ignore/service_sources/workers/auth, all database-backed - see models.Settings and
// models.DeviceSyncAuth; inventory_maps from cfgmgmt service types) from
// factum2-web over REST. It runs on the primary and skips the hub unix
// socket (util.WithoutHubSocket). The Netbox client itself isn't fetched
// here - internal/netbox.RemoteClient already does that
// (GET /api/netbox-config), and callers use it directly.
//

import "github.com/abundo/factum2/internal/util"

// remoteConfigAuthEntry mirrors web.DeviceSyncAuthEntry.
type remoteConfigAuthEntry struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	SNMPCommunity string `json:"snmp_community"`
}

// remoteConfigResponse mirrors web.DeviceSyncConfigResponse.
type remoteConfigResponse struct {
	util.CommonConfig
	VRFInGlobal     []string                         `json:"vrf_in_global"`
	DeviceStates    []string                         `json:"device_states"`
	DeviceIgnore    []string                         `json:"device_ignore"`
	VlanGroupName   string                           `json:"vlan_group_name"`
	InventoryMaps   map[string]string                `json:"inventory_maps"`
	ServiceSources  *[]string                        `json:"service_sources"`
	Workers         int                              `json:"workers"`
	Auth            map[string]remoteConfigAuthEntry `json:"auth"`
	TemplateSLAs    []remoteTemplateSLA              `json:"template_slas"`
	NetboxEnabled   bool                             `json:"netbox_enabled"`
	PrefixNamespace string                           `json:"prefix_namespace"`
}

// remoteTemplateSLA mirrors web.DeviceSyncTemplateSLA.
type remoteTemplateSLA struct {
	DeviceTypeID    uint   `json:"device_type_id"`
	Name            string `json:"name"`
	AlarmTimeperiod string `json:"alarm_timeperiod"`
}

// FetchRemoteConfig pulls internal/device-sync's config from the primary,
// authenticated with factumConfig.Token.
func FetchRemoteConfig(factumConfig *util.ConfigFactum) (*util.ConfigDeviceSync, error) {
	remote, err := util.FetchRemoteConfig[remoteConfigResponse](factumConfig, "/api/device-sync-config")
	if err != nil {
		return nil, err
	}
	auth := make(map[string]util.ConfigDeviceSyncAuth, len(remote.Auth))
	for name, entry := range remote.Auth {
		auth[name] = util.ConfigDeviceSyncAuth{
			Username:      entry.Username,
			Password:      entry.Password,
			SNMPCommunity: entry.SNMPCommunity,
		}
	}
	slas := make([]util.TemplateSLA, 0, len(remote.TemplateSLAs))
	for _, row := range remote.TemplateSLAs {
		slas = append(slas, util.TemplateSLA{
			DeviceTypeID:    row.DeviceTypeID,
			Name:            row.Name,
			AlarmTimeperiod: row.AlarmTimeperiod,
		})
	}
	return &util.ConfigDeviceSync{
		CommonConfig:    remote.CommonConfig,
		VRFInGlobal:     remote.VRFInGlobal,
		DeviceStates:    remote.DeviceStates,
		DeviceIgnore:    remote.DeviceIgnore,
		VlanGroupName:   remote.VlanGroupName,
		InventoryMaps:   remote.InventoryMaps,
		ServiceSources:  remote.ServiceSources,
		Workers:         remote.Workers,
		Auth:            auth,
		TemplateSLAs:    slas,
		NetboxEnabled:   remote.NetboxEnabled,
		PrefixNamespace: remote.PrefixNamespace,
	}, nil
}
