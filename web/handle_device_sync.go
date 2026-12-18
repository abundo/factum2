package web

import (
	"net/http"
	"strings"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

// DeviceSyncAuthEntry is one entry of DeviceSyncConfigResponse.Auth - the
// REST-facing shape of models.DeviceSyncAuth (minus Name, which is the map
// key instead).
type DeviceSyncAuthEntry struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	SNMPCommunity string `json:"snmp_community"`
}

// DeviceSyncConfigResponse is what internal/device-sync's FetchRemoteConfig
// parses - keep the JSON tags in sync with that type.
type DeviceSyncConfigResponse struct {
	util.CommonConfig
	VRFInGlobal   []string          `json:"vrf_in_global"`
	DeviceStates  []string          `json:"device_states"`
	DeviceIgnore  []string          `json:"device_ignore"`
	VlanGroupName string            `json:"vlan_group_name"`
	InventoryMaps map[string]string `json:"inventory_maps"`
	// ServiceSources is nil when Settings.DeviceSyncServiceSources is nil
	// (every implemented source). An empty slice means sync no services.
	ServiceSources *[]string `json:"service_sources"`
	// Workers is how many devices one run handles at once. Always at least
	// 1; an unset Settings.DeviceSyncWorkers is models.DefaultDeviceSyncWorkers.
	Workers int                            `json:"workers"`
	Auth    map[string]DeviceSyncAuthEntry `json:"auth"`
	// NetboxEnabled is true when device-sync should open a NetBox client.
	// A false flag or missing URL/token leaves it false.
	NetboxEnabled bool `json:"netbox_enabled"`
	// PrefixNamespace is where discovered prefixes are ensured. Empty skips that.
	PrefixNamespace string `json:"prefix_namespace"`
	// TemplateSLAs is every interface template that has an
	// alarm_timeperiod default. Device-sync copies it onto an interface
	// it creates. NetBox-synced templates are included: the SLA column
	// is Factum's.
	TemplateSLAs []DeviceSyncTemplateSLA `json:"template_slas"`
}

// DeviceSyncTemplateSLA is one port default from interface_templates.
type DeviceSyncTemplateSLA struct {
	DeviceTypeID    uint   `json:"device_type_id"`
	Name            string `json:"name"`
	AlarmTimeperiod string `json:"alarm_timeperiod"`
}

// splitLines splits a newline-separated Settings field (see
// Settings.DeviceSyncVRFInGlobal and friends) into a trimmed, non-empty
// []string - the REST-facing shape internal/device-sync's config expects.
func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// serviceSourceList converts Settings.DeviceSyncServiceSources into the
// REST allow-list. Nil stays nil (sync every implemented source). An empty
// string becomes an empty slice so device-sync can tell "unset" from "none".
func serviceSourceList(raw *string) *[]string {
	if raw == nil {
		return nil
	}
	lines := splitLines(*raw)
	if lines == nil {
		lines = []string{}
	}
	return &lines
}

// ApiDeviceSyncConfig returns everything factum2-device-sync-cli needs to
// run: the default domain and VRFInGlobal/DeviceStates/DeviceIgnore lists
// from the database-backed Settings row, per-device credentials from
// the models.DeviceSyncAuth table, and cfgmgmt inventory maps
// (sync_source → netbox_type). Device-sync talks to this over REST
// (util.WithoutHubSocket), not /api/config/service-types. The Netbox
// client itself isn't served here - that's /api/netbox-config
// (web.ApiNetboxConfig), which device-sync fetches separately.
func (ctrl *Controller) ApiDeviceSyncConfig(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	var authRows []models.DeviceSyncAuth
	if err := ctrl.DB.Find(&authRows).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	auth := make(map[string]DeviceSyncAuthEntry, len(authRows))
	for _, row := range authRows {
		auth[row.Name] = DeviceSyncAuthEntry{
			Username:      row.Username,
			Password:      row.Password,
			SNMPCommunity: row.SNMPCommunity,
		}
	}

	types, err := cfgmgmt.ListServiceTypes(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	var tmplRows []models.InterfaceTemplate
	if err := ctrl.DB.Where("alarm_timeperiod <> ''").Order("device_type_id, name").Find(&tmplRows).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	slas := make([]DeviceSyncTemplateSLA, 0, len(tmplRows))
	for _, row := range tmplRows {
		slas = append(slas, DeviceSyncTemplateSLA{
			DeviceTypeID:    row.DeviceTypeID,
			Name:            row.Name,
			AlarmTimeperiod: row.AlarmTimeperiod,
		})
	}

	return c.JSON(http.StatusOK, DeviceSyncConfigResponse{
		CommonConfig:    util.NewCommonConfig(settings),
		VRFInGlobal:     splitLines(settings.DeviceSyncVRFInGlobal),
		DeviceStates:    splitLines(settings.DeviceSyncDeviceStates),
		DeviceIgnore:    splitLines(settings.DeviceSyncDeviceIgnore),
		VlanGroupName:   settings.DeviceSyncVlanGroupName,
		InventoryMaps:   cfgmgmt.InventoryMaps(types),
		ServiceSources:  serviceSourceList(settings.DeviceSyncServiceSources),
		Workers:         models.DeviceSyncWorkerCount(settings.DeviceSyncWorkers),
		Auth:            auth,
		TemplateSLAs:    slas,
		NetboxEnabled:   netboxConfigured(settings),
		PrefixNamespace: settings.DeviceSyncPrefixNamespace,
	})
}

// ApiDeviceSyncAuthCreate/ApiDeviceSyncAuthUpdate replace the generic
// SecureCRUDHandler for DeviceSyncAuth's write side: Password is json:"-"
// on the model (so GetAll/GetOne never leak it), but that same tag makes it
// invisible to SecureCRUDHandler's DTO<->model JSON round-trip in both
// directions - same reasoning as ApiWorkerNodeCreate/Update for
// WorkerNode.Token.
func (ctrl *Controller) ApiDeviceSyncAuthCreate(c *echo.Context) error {
	var dto models.DeviceSyncAuthDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}

	auth := models.DeviceSyncAuth{
		Name:          dto.Name,
		Username:      dto.Username,
		Password:      dto.Password,
		SNMPCommunity: dto.SNMPCommunity,
	}
	if err := ctrl.DB.Create(&auth).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, auth)
}

func (ctrl *Controller) ApiDeviceSyncAuthUpdate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var auth models.DeviceSyncAuth
	if err := ctrl.DB.First(&auth, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}

	var dto models.DeviceSyncAuthDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}

	auth.Name = dto.Name
	auth.Username = dto.Username
	auth.SNMPCommunity = dto.SNMPCommunity
	// An empty password means "unchanged" (see DeviceSyncAuthDTO.Password's
	// doc comment) - the frontend leaves the field blank unless the operator
	// is actually changing it.
	if dto.Password != "" {
		auth.Password = dto.Password
	}

	if err := ctrl.DB.Save(&auth).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, auth)
}

// ApiDeviceSyncAuthToken returns one DeviceSyncAuth row's stored password.
// Kept separate from GetAll/GetOne (models.DeviceSyncAuth.Password is
// json:"-", so neither ever includes it) so a bulk list/detail fetch never
// carries secrets - used to prefill the admin UI's password field so its
// own eye icon can show it, same pattern as ApiWorkerNodeToken.
func (ctrl *Controller) ApiDeviceSyncAuthPassword(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var auth models.DeviceSyncAuth
	if err := ctrl.DB.First(&auth, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	return c.JSON(http.StatusOK, map[string]any{"password": auth.Password})
}
