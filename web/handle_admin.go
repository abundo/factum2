package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/abundo/factum2/internal/certs"
	"github.com/abundo/factum2/internal/mail"
	"github.com/abundo/factum2/internal/prometheus"
	"github.com/abundo/factum2/internal/radius"
	"github.com/abundo/factum2/internal/storage"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

// --------------------------------------------------------------------------
//
// # Admin settings
//
// Settings is stored as a single row (id=1); util.GetOrCreateSettings gives
// the frontend a row to edit even before anyone has saved once. It's shared
// with non-web callers (e.g. internal/netbox) that need the same
// database-backed integration credentials this page edits.
//
// --------------------------------------------------------------------------

func (ctrl *Controller) ApiSettingsGet(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if settings.RadiusReply == nil {
		text := radius.DefaultReply
		settings.RadiusReply = &text
	}
	settings.DeviceSyncWorkers = models.DeviceSyncWorkerCount(settings.DeviceSyncWorkers)
	return c.JSON(http.StatusOK, settings)
}

func (ctrl *Controller) ApiSettingsUpdate(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	id := settings.ID
	peeringKey := settings.PeeringDBAPIKey
	peeringNotify := settings.PeeringNotifyTo
	if err := c.Bind(settings); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	settings.ID = id
	// The Factum settings form does not own these. Bind would clear the
	// notify list whenever the page saves, and a json:"-" key stays empty.
	settings.PeeringDBAPIKey = peeringKey
	settings.PeeringNotifyTo = peeringNotify
	if settings.CertsEnabled != nil && *settings.CertsEnabled {
		certs.ApplySettingsDefaults(settings)
	}
	if settings.StorageEnabled != nil && *settings.StorageEnabled {
		storage.ApplySettingsDefaults(settings)
	}
	if err := validateDestinationKeys(settings); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	for _, list := range []string{
		settings.CommonIgnoreInterfaces,
		settings.DnsIgnoreInterfaces,
		settings.IcingaIgnoreInterfaces,
		settings.LibrenmsIgnoreInterfaces,
		settings.OxidizedIgnoreInterfaces,
		settings.PrometheusIgnoreInterfaces,
	} {
		if _, err := prometheus.CompileIgnoreInterfaces(list); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
		}
	}
	for _, list := range []string{
		settings.CommonRolesEnabled,
		settings.DnsRolesEnabled,
		settings.IcingaRolesEnabled,
		settings.LibrenmsRolesEnabled,
		settings.OxidizedRolesEnabled,
		settings.PrometheusRolesEnabled,
	} {
		if err := models.ValidateRegexpList(list); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
		}
	}
	if err := validateBranding(settings.BrandLogo, settings.BrandText); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := radius.ValidateListen(settings.RadiusListen); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := validateInternalLDAP(settings); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := ctrl.assignInternalTLSCertificate(settings, settings.LdapInternalTLSCertificateID); err != nil {
		return ldapErrStatus(c, err)
	}
	if settings.RadiusReply != nil {
		if err := radius.ValidateReply(*settings.RadiusReply); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
		}
	}
	account := strings.TrimSpace(settings.RadiusMachineAccount)
	domain := strings.TrimSpace(settings.RadiusMachineDomain)
	if (account == "") != (settings.RadiusMachinePassword == "") {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "MS-CHAPv2 needs both a computer account and its password"})
	}
	settings.RadiusMachineAccount = account
	settings.RadiusMachineDomain = domain
	settings.DeviceSyncWorkers = models.DeviceSyncWorkerCount(settings.DeviceSyncWorkers)

	if err := saveSettings(ctrl.DB, settings); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, settings)
}

const maxBrandLogoBytes = 400 * 1024
const maxBrandTextLen = 80

// validateDestinationKeys requires each destination file field to be empty
// or a worker.paths key. The filesystem path is not stored here.
func validateDestinationKeys(s *models.Settings) error {
	fields := []struct {
		name  string
		value *string
	}{
		{"dns_dest_file", &s.DnsDestFile},
		{"dns_zones_file", &s.DnsZonesFile},
		{"dhcp_prefixes_file", &s.DhcpPrefixesFile},
		{"certs_lego_yaml", &s.CertsLegoYaml},
		{"certs_env_file", &s.CertsEnvFile},
		{"certs_lego_bin", &s.CertsLegoBin},
		{"certs_lego_storage", &s.CertsLegoStorage},
		{"icinga_hosts_file", &s.IcingaHostsFile},
		{"icinga_users_file", &s.IcingaUsersFile},
		{"icinga_certs_file", &s.IcingaCertsFile},
		{"icinga_interfaces_file", &s.IcingaInterfacesFile},
		{"oxidized_dest_file", &s.OxidizedDestFile},
		{"prometheus_dest_file", &s.PrometheusDestFile},
		{"storage_root", &s.StorageRoot},
	}
	for _, f := range fields {
		trimmed := strings.TrimSpace(*f.value)
		if err := util.ValidateWorkerPathKey(trimmed); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		*f.value = trimmed
	}
	return nil
}

func validateBranding(logo, text string) error {
	if len([]rune(text)) > maxBrandTextLen {
		return fmt.Errorf("brand text must be at most %d characters", maxBrandTextLen)
	}
	if logo == "" {
		return nil
	}
	if len(logo) > maxBrandLogoBytes {
		return fmt.Errorf("brand logo is too large")
	}
	if strings.HasPrefix(logo, "data:image/") {
		return nil
	}
	if strings.HasPrefix(logo, "https://") || strings.HasPrefix(logo, "http://") {
		return nil
	}
	return fmt.Errorf("brand logo must be an image data URL or http(s) URL")
}

// ApiBranding is unauthenticated so the login page and other apps (e.g.
// AbundoPortal) can show the operator-configured logo and text next to
// the Factum wordmark. It returns only those two fields.
func (ctrl *Controller) ApiBranding(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"logo": settings.BrandLogo,
		"text": settings.BrandText,
	})
}

// SettingsTestEmailRequest carries the (possibly-unsaved, currently-in-form)
// SMTP fields plus the recipient address(es) for the admin "Send test email"
// button. To is free-form textarea content, one address (or comma-separated
// addresses) per line - same "one item per line" convention as the
// Ignore*/Roles* textareas elsewhere on this page. SmtpPass is optional: if
// blank, the currently-saved Settings.SmtpPass is used instead, same "omit
// to keep existing value" pattern as LdapTestRequest.BindPassword.
type SettingsTestEmailRequest struct {
	To          string `json:"to"`
	SmtpHost    string `json:"smtp_host"`
	SmtpPort    uint16 `json:"smtp_port"`
	SmtpUser    string `json:"smtp_user"`
	SmtpPass    string `json:"smtp_pass,omitempty"`
	SmtpTLSMode string `json:"smtp_tls_mode"`
	EmailSender string `json:"email_sender"`
}

// ApiSettingsTestEmail sends a test email using the submitted (or saved) SMTP
// settings and reports ok/error as a 200 JSON body rather than a 4xx/5xx
// status - a failed send isn't an application error, it's the answer to the
// question the admin is asking. Same shape as ApiLdapTestConnection.
func (ctrl *Controller) ApiSettingsTestEmail(c *echo.Context) error {
	var req SettingsTestEmailRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}

	recipients := mail.ParseRecipients(req.To)
	if len(recipients) == 0 {
		return c.JSON(http.StatusOK, map[string]any{"ok": false, "error": "at least one recipient address is required"})
	}

	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	cfg := util.CommonConfig{
		SmtpHost:    req.SmtpHost,
		SmtpPort:    req.SmtpPort,
		SmtpUser:    req.SmtpUser,
		SmtpPass:    req.SmtpPass,
		SmtpTLSMode: req.SmtpTLSMode,
		EmailSender: req.EmailSender,
	}
	if cfg.SmtpPass == "" {
		cfg.SmtpPass = settings.SmtpPass
	}

	for _, to := range recipients {
		if err := mail.Send(cfg, cfg.EmailSender, to, "Factum test email", "This is a test email sent from Factum's admin settings page."); err != nil {
			return c.JSON(http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true})
}

// --------------------------------------------------------------------------
//
// # API
//
// --------------------------------------------------------------------------

// Fetch all users
func (ctrl *Controller) ApiListUsers(c *echo.Context) error {
	var response []models.UserDTO
	response = []models.UserDTO{}
	// data := ctrl.GetUser(c)

	var items []models.User
	ctrl.DB.Find(&items)
	for _, item := range items {
		var c models.UserDTO
		c.ID = item.ID
		c.Username = item.Username
		c.Name = item.Name
		c.Mobile = item.Mobile
		response = append(response, c)
	}
	return c.JSON(http.StatusOK, response)
}

// Fetch all roles
func (ctrl *Controller) ApiListRoles(c *echo.Context) error {
	var response []models.RoleDTO
	response = []models.RoleDTO{}
	// data := ctrl.GetUser(c)

	var items []models.Role
	ctrl.DB.Find(&items)
	for _, item := range items {
		var c models.RoleDTO
		c.ID = item.ID
		c.Name = item.Name
		response = append(response, c)
	}
	return c.JSON(http.StatusOK, response)
}
