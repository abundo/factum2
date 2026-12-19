// Web backend for factum
package web

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/dns"
	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/jobscheduler"
	"github.com/abundo/factum2/internal/maps"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/internal/worker"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

type GuiParams struct {
	cmdbase.Params `embed:""`
	Bind           string `short:"b" default:":8090"`
}

const staticDir = "./web/static"

// staticFS is implemented per build mode: fs_dev.go (default) reads straight
// from disk; fs_release.go (`-tags release`) serves from assets embedded into
// the binary at compile time.

// vueFS is the built Vue frontend (web/static/vue), a subtree of staticFS in
// both build modes, so it needs no build-tag-specific implementation of its
// own.
func vueFS() fs.FS {
	sub, err := fs.Sub(staticFS(), "vue")
	if err != nil {
		panic(err)
	}
	return sub
}

type Controller struct {
	DB                *gorm.DB
	LogHub            *LogHub
	RemoteManager     *worker.RemoteManager
	driverFn          func(device *models.Device, creds deviceCredentialsRequest, settings *models.Settings) (drivers.DriverClient, error)
	netboxFn          func(settings *models.Settings) (serviceNetboxAPI, error)
	interfaceNetboxFn func(settings *models.Settings) (interfaceRefreshNetbox, error)
	// dhcpLeasesFn, if set, replaces the Kea/hub lease fetch used by
	// GET /api/dns/leases (tests).
	dhcpLeasesFn func(ctx context.Context) ([]dns.DHCPLease, error)
	// WiregasmDir is the directory handleWiregasm serves. GUI sets it;
	// tests set it to a temp dir.
	WiregasmDir string
	// netboxDeviceSyncDebounce coalesces NetBox device/interface/IP webhooks
	// into one shared quiet period, then syncs the queued devices one at
	// a time. Zero value uses the default 3s delay.
	netboxDeviceSyncDebounce netboxWebhookDebouncer
	// mapLiveDepsFn, if set, replaces Settings-backed Prometheus/Icinga/
	// LibreNMS read clients for GET /api/maps/:id/state (tests).
	mapLiveDepsFn func() (maps.LiveDeps, error)
}

// ----- GUI -----
func GUI(p *GuiParams) error {
	var err error
	var DB *gorm.DB
	util.Config = &p.Config

	devMode := os.Getenv("APP_ENV") == "development"

	// secureCookies gates the "token" cookie's Secure flag (see
	// setAuthCookie/clearAuthCookie in handle_auth.go). Off only in
	// development, where the server is normally accessed over plain
	// http://localhost and a Secure cookie would just never get sent back.
	secureCookies = !devMode

	// jwtKey signs the API auth token (see auth.go). Always fail-closed:
	// a hardcoded default would let anyone who reads the source forge a
	// valid token for any user. APP_ENV=development does not relax this.
	jwtKey, err = jwtSigningKey(util.Config.Web.JWTSecret)
	if err != nil {
		slog.Error(err.Error())
		return err
	}

	DB, err = util.ConnectDatabase(&util.Config.DB)
	if err != nil {
		return err
	}

	e := echo.New()
	e.HTTPErrorHandler = httpErrorHandler

	// Static files
	e.StaticFS("/static", staticFS())
	e.FileFS("/favicon.ico", "favicon.ico", vueFS())

	// Middleware
	e.Use(middleware.RequestLogger())
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		LimitBytes: 4 << 20,
		Skipper: func(c *echo.Context) bool {
			req := c.Request()
			// Software upload is streamed in chunks. A global cap would
			// reject an image before the first chunk is stored.
			return req.Method == http.MethodPut && req.URL.Path == "/api/software/files"
		},
	}))
	if !devMode {
		e.Use(middleware.Recover())
	}

	// logHub receives a copy of every slog record emitted process-wide (see
	// hubHandler in logstream.go) so the frontend's log window has
	// something to stream - wrapping the handler here, after
	// cmdbase.SetupLog has already run, leaves the normal stderr output
	// untouched.
	logHub := NewLogHub()
	slog.SetDefault(slog.New(newHubHandler(slog.Default().Handler(), logHub)))

	// remoteManager dials out to every enabled models.WorkerNode over the
	// hub transport (internal/worker/hub.go) - see docs/architecture.md
	// "Worker / hub transport" for why the dial direction is reversed from a
	// traditional agent-connects-to-broker model. It's also where agent
	// command output lands (RunAndWait's LogToSlog call feeds the same
	// hubHandler-backed log window as the process's own logs). Run starts
	// after routes and SetAPIHandler so a connected worker never observes
	// a nil API handler. No separate shutdown path since GUI() has none
	// for anything else either (e.Start below blocks until the process
	// exits).
	remoteManager := worker.NewRemoteManager(DB)

	// scheduler fires user-defined JobSchedule rows through the same
	// StartJob path as the Job overview page - one goroutine for the
	// process lifetime, same as RemoteManager above.
	scheduler := jobscheduler.New(DB, func(jobType, triggeredBy string, targets []string) error {
		_, _, err := remoteManager.StartJob(jobType, triggeredBy, targets)
		return err
	})
	go scheduler.Run(context.Background())

	ctrl := Controller{
		DB:            DB,
		LogHub:        logHub,
		RemoteManager: remoteManager,
		WiregasmDir:   resolveWiregasmDir(util.Config.Web.WiregasmDir),
	}

	// Wiregasm (the packet-capture viewer) is installed on disk, not in the
	// Vue bundle. Its own path so the SPA fallback does not answer it.
	e.GET("/wiregasm/:name", ctrl.handleWiregasm)

	// -----------------------------------------------------------------
	// Web pages
	// -----------------------------------------------------------------
	// The Vue SPA (web/static/vue, built from web/frontend) owns every page
	// route, served from "/". "/api/*" and "/static/*" are registered as
	// their own more specific routes below/above, so they take precedence
	// over this wildcard regardless of registration order.

	// Plain StaticFS would 404 on any path with no matching file on disk -
	// e.g. /tenant/customer, which only exists as a Vue Router route, not a
	// real file. RouteNotFound + the HTML5 static middleware option makes
	// unmatched paths fall back to index.html instead, so a browser refresh
	// (F5) on a client-side route works.
	e.RouteNotFound("/*", func(c *echo.Context) error {
		return echo.ErrNotFound
	}, middleware.StaticWithConfig(middleware.StaticConfig{
		Filesystem: vueFS(),
		HTML5:      true,
	}))

	// -----------------------------------------------------------------
	// API
	// -----------------------------------------------------------------
	api := e.Group("/api")

	// ----- API auth -----
	api.POST("/login", ctrl.ApiLogin)
	api.POST("/logout", ctrl.ApiLogout)
	api.POST("/forgot-password", ctrl.ApiForgotPassword)
	api.POST("/reset-password", ctrl.ApiResetPassword)

	// Public: the login page and sidebar footer show this, and the values
	// (git tag / commit / date / Go version) are not sensitive.
	api.GET("/version", ctrl.ApiVersion)

	// Public: custom header branding (logo + text). Same fields as
	// Settings.BrandLogo / BrandText; not a secret.
	api.GET("/branding", ctrl.ApiBranding)

	// Operator Markdown from docs/user/ (same files GitHub Pages publishes).
	// Any logged-in user, including those with no role — /doc is help, not
	// an inventory view.
	api.GET("/docs", ctrl.ApiDocsList, ctrl.RequireAPIAuth)
	api.GET("/docs/:slug", ctrl.ApiDocsGet, ctrl.RequireAPIAuth)

	// ----- API customers -----
	customers_ := NewSecureCRUDHandler[models.Customer, models.CustomerDTO](DB)
	api.GET("/customer/:id", ctrl.ApiCustomerByID, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/customer", ctrl.ApiCustomer, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/customer/:id", ctrl.ApiCustomerUpdate(customers_), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/customer", ctrl.ApiCustomerCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/customer/:id", ctrl.ApiCustomerDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	// ----- API contacts -----
	contacts_ := NewSecureCRUDHandler[models.Contact, models.ContactDTO](DB)
	api.GET("/contact/:id", ctrl.ApiContactByID, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/contact", ctrl.ApiContact, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/contact/:id", ctrl.ApiContactUpdate(contacts_), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/contact", ctrl.ApiContactCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/contact/:id", ctrl.ApiContactDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	// ----- API sites (Organization tree) -----
	api.GET("/sites/tree", ctrl.ApiSiteTree, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/sites/:id", ctrl.ApiSiteGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/sites", ctrl.ApiSiteList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/sites", ctrl.ApiSiteCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/sites/:id", ctrl.ApiSiteUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/sites/:id", ctrl.ApiSiteDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	// ----- API Services -----
	services_ := NewSecureCRUDHandler[models.Service, models.ServiceDTO](DB)
	api.GET("/service/:id", ctrl.ApiServiceByID, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/service", ctrl.APIServiceList, ctrl.RequireAPIAuth, ctrl.RequireRead) // services_.GetAll
	api.PUT("/service/:id", ctrl.ApiServiceUpdate(services_), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/service", ctrl.ApiServiceCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/service/:id", ctrl.ApiServiceDelete(services_), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/service/:id/unrealize", ctrl.ApiServiceUnrealize, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/service/:id/type", ctrl.ApiServiceTypeUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/service/:id/eline", ctrl.ApiServiceElineUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/service/:id/eline/push", ctrl.ApiServiceElinePush, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/service/:id/push", ctrl.ApiServicePush, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/service/:id/endpoints", ctrl.ApiServiceEndpointsGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/service/:id/endpoints", ctrl.ApiServiceEndpointsPut, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/service/:id/path", ctrl.ApiServicePathGet, ctrl.RequireAPIAuth, ctrl.RequireRead, ctrl.RequireOpticalEnabled)
	api.PUT("/service/:id/path", ctrl.ApiServicePathPut, ctrl.RequireAPIAuth, ctrl.RequireWrite, ctrl.RequireOpticalEnabled)

	// ----- API Sync -----
	api.GET("/sync/targets", ctrl.ApiSyncTargets, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/sync/:target", ctrl.ApiSyncTrigger, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/sync/all", ctrl.ApiSyncTriggerAll, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/jobs", ctrl.ApiJobs, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/jobs/:id/tasks/:taskid/events", ctrl.ApiJobTaskEvents, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/worker/status", ctrl.ApiWorkerStatus, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/schedules", ctrl.ApiScheduleList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/schedules/:id", ctrl.ApiScheduleGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/schedules", ctrl.ApiScheduleCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/schedules/:id", ctrl.ApiScheduleUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/schedules/:id", ctrl.ApiScheduleDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	// ----- API: per-service (and common) config for CLI tools that
	// typically run on a different host than the primary
	// (factum2-librenms-cli, factum2-icinga, factum2-dns, factum2-oxidized,
	// factum2-prometheus, factum2-worker agents) -----
	// Not under adminApi: that group's RequireAdmin rejects service-token
	// callers outright (no "user" in context), but these routes need to
	// accept both an admin browsing the API directly and the remote CLI's
	// service token - see RequireAdminOrServiceToken.
	api.GET("/librenms-config", ctrl.ApiLibrenmsConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/librenms/pending-deletes", ctrl.ApiLibrenmsPendingDeleteList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/librenms/pending-deletes/:device_id", ctrl.ApiLibrenmsPendingDeleteUpsert, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/librenms/pending-deletes/:device_id", ctrl.ApiLibrenmsPendingDeleteRemove, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/librenms/pending-deletes/:device_id/delete-next-sync", ctrl.ApiLibrenmsPendingDeleteNextSync, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/icinga-config", ctrl.ApiIcingaConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/icinga/elines", ctrl.ApiIcingaElines, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/dns-config", ctrl.ApiDNSConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/certs-config", ctrl.ApiCertsConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/oxidized-config", ctrl.ApiOxidizedConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/oxidized/nodes", ctrl.ApiOxidizedNodes, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/oxidized/node/config", ctrl.ApiOxidizedNodeConfig, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/oxidized/node/versions", ctrl.ApiOxidizedNodeVersions, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/oxidized/node/version", ctrl.ApiOxidizedNodeVersion, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/oxidized/node/diff", ctrl.ApiOxidizedNodeDiff, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/prometheus-config", ctrl.ApiPrometheusConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	// "factum2-worker run" - streams an NDJSON response, see ApiWorkerRun.
	api.POST("/worker/run", ctrl.ApiWorkerRun, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/netbox-config", ctrl.ApiNetboxConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/device-sync-config", ctrl.ApiDeviceSyncConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.POST("/device-sync/inventory", ctrl.ApiDeviceSyncInventory, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.POST("/device-sync/cable", ctrl.ApiDeviceSyncCable, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.POST("/device-sync/services", ctrl.ApiDeviceSyncServices, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/common-config", ctrl.ApiCommonConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/storage-config", ctrl.ApiStorageConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/radius-config", ctrl.ApiRadiusConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.GET("/ldap-config", ctrl.ApiLdapConfig, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)
	api.POST("/radius-events", ctrl.ApiRadiusEvents, ctrl.RequireAPIAuth, ctrl.RequireAdminOrServiceToken)

	softg := api.Group("/software", ctrl.RequireAPIAuth, ctrl.RequireStorageEnabled)
	softg.GET("/files", ctrl.ApiSoftwareList, ctrl.RequireRead)
	softg.GET("/files/content", ctrl.ApiSoftwareContent, ctrl.RequireRead)
	softg.PUT("/files", ctrl.ApiSoftwareUpload, ctrl.RequireWrite)
	softg.DELETE("/files", ctrl.ApiSoftwareDelete, ctrl.RequireWrite)
	softg.POST("/mkdir", ctrl.ApiSoftwareMkdir, ctrl.RequireWrite)
	softg.POST("/move", ctrl.ApiSoftwareMove, ctrl.RequireWrite)
	softg.POST("/copy", ctrl.ApiSoftwareCopy, ctrl.RequireWrite)

	// ----- Netbox webhook -----
	// Netbox itself calls this - no session cookie or service token, so it
	// isn't behind RequireAPIAuth. Authenticated instead by an HMAC request
	// body signature, see ApiNetboxWebhook.
	api.POST("/netbox-webhook", ctrl.ApiNetboxWebhook)

	// ----- API admin -----
	adminApi := api.Group("/admin")
	adminApi.Use(ctrl.RequireAPIAuth, ctrl.RequireAdmin)

	api.GET("/device/:id/impact", ctrl.ApiDeviceImpact, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/device/:id", ctrl.ApiGetDeviceByID, ctrl.RequireAPIAuth, ctrl.RequireRead)
	// /device/name/:name is registered separately from /device/:id - it has
	// its own path segment count, so the two never collide. The /impact
	// sibling is what factum2-icinga-notifications calls over the worker
	// socket; numeric /device/:id/impact is not on the hub allowlist.
	api.GET("/device/name/:name/impact", ctrl.ApiDeviceImpactByName, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/device/name/:name", ctrl.ApiGetDeviceByName, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/device", ctrl.ApiGetDevices, ctrl.RequireAPIAuth, ctrl.RequireRead)
	// Packet capture mirrors a port over SSH (Arista EOS today) and streams
	// pcap to the browser. Starting one changes the device, so it takes
	// write. The platform list is what the device picker filters on.
	api.GET("/capture/platforms", ctrl.ApiCapturePlatforms, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/capture", ctrl.ApiCapture, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	// Running-config editor. The platform list is what the device picker
	// filters on. Commit writes one context inside a transaction.
	api.GET("/dcim/running-config/platforms", ctrl.ApiRunningConfigPlatforms, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/running-config/:id", ctrl.ApiRunningConfigGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/running-config/:id", ctrl.ApiRunningConfigCommit, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/device", ctrl.ApiDeviceCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/device/:id", ctrl.ApiDeviceUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/device/:id/detach", ctrl.ApiDeviceDetach, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/device/:id", ctrl.ApiDeviceDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	manufacturers_ := NewSecureCRUDHandler[models.Manufacturer, models.ManufacturerDTO](DB)
	api.GET("/dcim/manufacturers", manufacturers_.GetAll, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/manufacturers/:id", manufacturers_.GetOne, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/manufacturers", ctrl.ApiCreateManufacturer, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/manufacturers/:id", ctrl.ApiUpdateManufacturer, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/manufacturers/:id", ctrl.ApiDeleteManufacturer, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	deviceTypes_ := NewSecureCRUDHandler[models.DeviceType, models.DeviceTypeDTO](DB)
	api.GET("/dcim/device-types", deviceTypes_.GetAll, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/device-types/:id", deviceTypes_.GetOne, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/device-types", ctrl.ApiCreateDeviceType, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/device-types/:id", ctrl.ApiDeviceTypeUpdateChecked, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/device-types/:id", ctrl.ApiDeleteDeviceType, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/device-types/:id/interface-templates", ctrl.ApiGetInterfaceTemplates, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/device-types/:id/interface-templates", ctrl.ApiCreateInterfaceTemplate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/interface-templates/:id", ctrl.ApiUpdateInterfaceTemplate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/interface-templates/:id", ctrl.ApiDeleteInterfaceTemplate, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	api.GET("/dcim/interfaces", ctrl.ApiGetDCIMInterfaces, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/interfaces", ctrl.ApiCreateDCIMInterface, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/interfaces/:id", ctrl.ApiUpdateDCIMInterface, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/interfaces/:id", ctrl.ApiDeleteDCIMInterface, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	api.GET("/dcim/media", ctrl.ApiMedia, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/attachments", ctrl.ApiAttachments, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/device/:id/journals", ctrl.ApiDeviceJournals, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/device/:id/journals", ctrl.ApiDeviceJournalCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/device/:id/journals/:journal_id", ctrl.ApiDeviceJournalDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/addresses", ctrl.ApiGetDCIMAddresses, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/addresses", ctrl.ApiCreateDCIMAddress, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/addresses/:id", ctrl.ApiUpdateDCIMAddress, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/addresses/:id", ctrl.ApiDeleteDCIMAddress, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	platforms_ := NewSecureCRUDHandler[models.Platform, models.PlatformDTO](DB)
	api.GET("/dcim/platforms", platforms_.GetAll, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/platforms/:id", platforms_.GetOne, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/platforms", ctrl.ApiCreatePlatform, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/platforms/:id", ctrl.ApiUpdatePlatform, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/platforms/:id", ctrl.ApiDeletePlatform, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	api.GET("/dcim/device-roles", ctrl.ApiGetDeviceRoles, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/device-roles/:id", ctrl.ApiGetDeviceRole, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/device-roles", ctrl.ApiCreateDeviceRole, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/device-roles/:id", ctrl.ApiUpdateDeviceRole, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/device-roles/:id", ctrl.ApiDeleteDeviceRole, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	api.GET("/dcim/interface-types", ctrl.ApiGetInterfaceTypes, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/interface-types/:id", ctrl.ApiGetInterfaceType, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/interface-types", ctrl.ApiCreateInterfaceType, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/interface-types/:id", ctrl.guardFactumCatalog("interface type", ctrl.ApiUpdateInterfaceType), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/interface-types/:id", ctrl.guardFactumCatalog("interface type", ctrl.ApiDeleteInterfaceType), ctrl.RequireAPIAuth, ctrl.RequireWrite)

	api.GET("/dcim/alarm-timeperiods", ctrl.ApiGetAlarmTimeperiods, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/alarm-timeperiods/:id", ctrl.ApiGetAlarmTimeperiod, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/alarm-timeperiods", ctrl.requireNetboxOff(ctrl.ApiCreateAlarmTimeperiod), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/alarm-timeperiods/:id", ctrl.requireNetboxOff(ctrl.guardFactumCatalog("alarm timeperiod", ctrl.ApiUpdateAlarmTimeperiod)), ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/alarm-timeperiods/:id", ctrl.requireNetboxOff(ctrl.guardFactumCatalog("alarm timeperiod", ctrl.ApiDeleteAlarmTimeperiod)), ctrl.RequireAPIAuth, ctrl.RequireWrite)

	api.GET("/dcim/racks", ctrl.ApiDCIMRacksList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/racks", ctrl.ApiDCIMRackCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/racks/:id", ctrl.ApiDCIMRackUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/racks/:id", ctrl.ApiDCIMRackDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/racks/:id/elevation", ctrl.ApiDCIMRackElevation, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/dcim/devices/:id/placement", ctrl.ApiDCIMDevicePlace, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/devices/:id/placement", ctrl.ApiDCIMDeviceUnmount, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/floor-plans", ctrl.ApiDCIMFloorPlanList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/floor-plans", ctrl.ApiDCIMFloorPlanCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/floor-plans/:id", ctrl.ApiDCIMFloorPlanGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/dcim/floor-plans/:id", ctrl.ApiDCIMFloorPlanRename, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/floor-plans/:id/layout", ctrl.ApiDCIMFloorPlanLayout, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/connections/trace", ctrl.ApiDCIMCableTrace, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/connections/graph", ctrl.ApiDCIMConnectionGraph, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/dcim/connections/pair", ctrl.ApiDCIMConnectionPair, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/dcim/connections", ctrl.ApiDCIMConnectionCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.PUT("/dcim/connections/:id", ctrl.ApiDCIMConnectionUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	// NetBox id, not the Factum connection id. device-sync calls this after
	// it has already deleted the cable in NetBox. Registered before :id so
	// the static segment is not parsed as a connection id.
	api.DELETE("/dcim/connections/netbox/:netbox_id", ctrl.ApiDCIMConnectionForgetNetbox, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.DELETE("/dcim/connections/:id", ctrl.ApiDCIMConnectionDelete, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/dcim/connection-view-layouts/:scope", ctrl.ApiDCIMConnectionLayoutGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/dcim/connection-view-layouts/:scope", ctrl.ApiDCIMConnectionLayoutPut, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/maps", ctrl.ApiMapsList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/maps", ctrl.ApiMapsCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/maps/:id/state", ctrl.ApiMapsState, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/maps/:id", ctrl.ApiMapsGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/maps/:id", ctrl.ApiMapsPut, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/monitoring/checks", ctrl.ApiMonitoringChecks, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/monitoring/resources/:kind/:id/status", ctrl.ApiMonitoringResourceStatus, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/monitoring/resources/:kind/:id/dashboard", ctrl.ApiMonitoringResourceDashboard, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/monitoring/resources/:kind/:id/sla", ctrl.ApiMonitoringSLA, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/monitoring/collectors", ctrl.ApiMonitoringCollectors, ctrl.RequireAPIAuth, ctrl.RequireAdmin)
	api.GET("/monitoring/incidents", ctrl.ApiMonitoringIncidents, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/monitoring/incidents/:id", ctrl.ApiMonitoringIncidentGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/monitoring/incidents/:id/ack", ctrl.ApiMonitoringIncidentAck, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/monitoring/silences", ctrl.ApiMonitoringSilencesList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/monitoring/silences", ctrl.ApiMonitoringSilencesCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/monitoring/outbox", ctrl.ApiMonitoringOutbox, ctrl.RequireAPIAuth, ctrl.RequireAdmin)
	api.GET("/monitoring/dashboards", ctrl.ApiMonitoringDashboardsList, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/monitoring/dashboards", ctrl.ApiMonitoringDashboardsCreate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/monitoring/dashboards/:id", ctrl.ApiMonitoringDashboardsGet, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/monitoring/dashboards/:id", ctrl.ApiMonitoringDashboardsPut, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/metrics/range", ctrl.ApiMetricsRange, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/connections", ctrl.ApiGetConnections, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/device/:id/interfaces/refresh", ctrl.ApiDeviceInterfacesRefresh, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/device/:id/interfaces/update", ctrl.ApiDeviceInterfacesUpdate, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/device/:id/interfaces/vlans", ctrl.ApiDeviceInterfacesUpdateVlans, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/topology", ctrl.ApiGetTopology, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/topology/devices", ctrl.ApiGetTopologyDevices, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/topology/geocode", ctrl.ApiTopologyGeocode, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.GET("/topology/places", ctrl.ApiTopologyPlaces, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.POST("/topology/devices/:id/location", ctrl.ApiTopologyDeviceLocation, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.POST("/topology/sites/:id/location", ctrl.ApiTopologySiteLocation, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	certg := api.Group("/certs", ctrl.RequireAPIAuth, ctrl.RequireCertsEnabled)
	certg.POST("/import", ctrl.ApiCertsImport, ctrl.RequireWrite)
	certg.GET("/accounts", ctrl.ApiCertAccountList, ctrl.RequireRead)
	certg.POST("/accounts", ctrl.ApiCertAccountCreate, ctrl.RequireWrite)
	certg.GET("/accounts/:id", ctrl.ApiCertAccountGet, ctrl.RequireRead)
	certg.PUT("/accounts/:id", ctrl.ApiCertAccountUpdate, ctrl.RequireWrite)
	certg.DELETE("/accounts/:id", ctrl.ApiCertAccountDelete, ctrl.RequireWrite)
	certg.GET("/challenges", ctrl.ApiCertChallengeList, ctrl.RequireRead)
	certg.POST("/challenges", ctrl.ApiCertChallengeCreate, ctrl.RequireWrite)
	certg.GET("/challenges/:id", ctrl.ApiCertChallengeGet, ctrl.RequireRead)
	certg.PUT("/challenges/:id", ctrl.ApiCertChallengeUpdate, ctrl.RequireWrite)
	certg.DELETE("/challenges/:id", ctrl.ApiCertChallengeDelete, ctrl.RequireWrite)
	certg.GET("/certificates", ctrl.ApiCertificateList, ctrl.RequireRead)
	certg.POST("/certificates", ctrl.ApiCertificateCreate, ctrl.RequireWrite)
	certg.GET("/certificates/:id", ctrl.ApiCertificateGet, ctrl.RequireRead)
	certg.PUT("/certificates/:id", ctrl.ApiCertificateUpdate, ctrl.RequireWrite)
	certg.DELETE("/certificates/:id", ctrl.ApiCertificateDelete, ctrl.RequireWrite)

	dnsg := api.Group("/dns", ctrl.RequireAPIAuth, ctrl.RequireDnsZonesEnabled)
	dnsg.GET("/soa-templates", ctrl.ApiDnsSOAList, ctrl.RequireRead)
	dnsg.POST("/soa-templates", ctrl.ApiDnsSOACreate, ctrl.RequireWrite)
	dnsg.GET("/soa-templates/:id", ctrl.ApiDnsSOAGet, ctrl.RequireRead)
	dnsg.PUT("/soa-templates/:id", ctrl.ApiDnsSOAUpdate, ctrl.RequireWrite)
	dnsg.DELETE("/soa-templates/:id", ctrl.ApiDnsSOADelete, ctrl.RequireWrite)
	dnsg.GET("/dnssec-policies", ctrl.ApiDnsPolicyList, ctrl.RequireRead)
	dnsg.POST("/dnssec-policies", ctrl.ApiDnsPolicyCreate, ctrl.RequireWrite)
	dnsg.GET("/dnssec-policies/:id", ctrl.ApiDnsPolicyGet, ctrl.RequireRead)
	dnsg.PUT("/dnssec-policies/:id", ctrl.ApiDnsPolicyUpdate, ctrl.RequireWrite)
	dnsg.DELETE("/dnssec-policies/:id", ctrl.ApiDnsPolicyDelete, ctrl.RequireWrite)
	dnsg.GET("/templates", ctrl.ApiDnsTemplateList, ctrl.RequireRead)
	dnsg.POST("/templates", ctrl.ApiDnsTemplateCreate, ctrl.RequireWrite)
	dnsg.GET("/templates/:id", ctrl.ApiDnsTemplateGet, ctrl.RequireRead)
	dnsg.PUT("/templates/:id", ctrl.ApiDnsTemplateUpdate, ctrl.RequireWrite)
	dnsg.DELETE("/templates/:id", ctrl.ApiDnsTemplateDelete, ctrl.RequireWrite)
	dnsg.GET("/zones", ctrl.ApiDnsZoneList, ctrl.RequireRead)
	dnsg.POST("/zones", ctrl.ApiDnsZoneCreate, ctrl.RequireWrite)
	dnsg.GET("/zones/:id", ctrl.ApiDnsZoneGet, ctrl.RequireRead)
	dnsg.PUT("/zones/:id", ctrl.ApiDnsZoneUpdate, ctrl.RequireWrite)
	dnsg.DELETE("/zones/:id", ctrl.ApiDnsZoneDelete, ctrl.RequireWrite)
	dnsg.GET("/leases", ctrl.ApiDnsDhcpLeases, ctrl.RequireRead)

	ipamg := api.Group("/ipam", ctrl.RequireAPIAuth, ctrl.RequireIpamEnabled)
	ipamg.GET("/namespaces", ctrl.ApiIpamNamespaceList, ctrl.RequireRead)
	ipamg.POST("/namespaces", ctrl.ApiIpamNamespaceCreate, ctrl.RequireWrite)
	ipamg.GET("/namespaces/:id", ctrl.ApiIpamNamespaceGet, ctrl.RequireRead)
	ipamg.PUT("/namespaces/:id", ctrl.ApiIpamNamespaceUpdate, ctrl.RequireWrite)
	ipamg.DELETE("/namespaces/:id", ctrl.ApiIpamNamespaceDelete, ctrl.RequireWrite)
	ipamg.GET("/namespaces/:id/pools", ctrl.ApiIpamPoolList, ctrl.RequireRead)
	ipamg.POST("/namespaces/:id/pools", ctrl.ApiIpamPoolCreate, ctrl.RequireWrite)
	ipamg.DELETE("/namespaces/:id/pools/:poolId", ctrl.ApiIpamPoolDelete, ctrl.RequireWrite)
	ipamg.GET("/namespaces/:id/vrfs", ctrl.ApiIpamVRFList, ctrl.RequireRead)
	ipamg.POST("/namespaces/:id/vrfs", ctrl.ApiIpamVRFCreate, ctrl.RequireWrite)
	ipamg.PUT("/namespaces/:id/vrfs/:vrfId", ctrl.ApiIpamVRFUpdate, ctrl.RequireWrite)
	ipamg.DELETE("/namespaces/:id/vrfs/:vrfId", ctrl.ApiIpamVRFDelete, ctrl.RequireWrite)
	ipamg.GET("/namespaces/:id/prefixes", ctrl.ApiIpamPrefixList, ctrl.RequireRead)
	ipamg.POST("/namespaces/:id/prefixes", ctrl.ApiIpamPrefixCreate, ctrl.RequireWrite)
	ipamg.PUT("/namespaces/:id/prefixes/:prefixId", ctrl.ApiIpamPrefixUpdate, ctrl.RequireWrite)
	ipamg.DELETE("/namespaces/:id/prefixes/:prefixId", ctrl.ApiIpamPrefixDelete, ctrl.RequireWrite)
	ipamg.GET("/namespaces/:id/tree", ctrl.ApiIpamTree, ctrl.RequireRead)
	ipamg.GET("/tree", ctrl.ApiIpamForest, ctrl.RequireRead)
	ipamg.GET("/tree/search", ctrl.ApiIpamForestSearch, ctrl.RequireRead)
	ipamg.GET("/vrfs", ctrl.ApiIpamVRFListAll, ctrl.RequireRead)
	ipamg.GET("/prefixes/:prefixId/hosts", ctrl.ApiIpamPrefixHosts, ctrl.RequireRead)
	ipamg.GET("/asn-ranges", ctrl.ApiIpamASNRangeList, ctrl.RequireRead)
	ipamg.GET("/asns", ctrl.ApiIpamASNList, ctrl.RequireRead)
	ipamg.POST("/asns", ctrl.ApiIpamASNCreate, ctrl.RequireWrite)
	ipamg.PUT("/asns/:id", ctrl.ApiIpamASNUpdate, ctrl.RequireWrite)
	ipamg.DELETE("/asns/:id", ctrl.ApiIpamASNDelete, ctrl.RequireWrite)
	ipamg.GET("/ip-ranges", ctrl.ApiIpamIPRangeList, ctrl.RequireRead)
	ipamg.POST("/ip-ranges", ctrl.ApiIpamIPRangeCreate, ctrl.RequireWrite)
	ipamg.PUT("/ip-ranges/:id", ctrl.ApiIpamIPRangeUpdate, ctrl.RequireWrite)
	ipamg.DELETE("/ip-ranges/:id", ctrl.ApiIpamIPRangeDelete, ctrl.RequireWrite)
	ipamg.GET("/route-targets", ctrl.ApiIpamRouteTargetList, ctrl.RequireRead)
	ipamg.POST("/route-targets", ctrl.ApiIpamRouteTargetCreate, ctrl.RequireWrite)
	ipamg.PUT("/route-targets/:id", ctrl.ApiIpamRouteTargetUpdate, ctrl.RequireWrite)
	ipamg.DELETE("/route-targets/:id", ctrl.ApiIpamRouteTargetDelete, ctrl.RequireWrite)

	pg := api.Group("/peering", ctrl.RequireAPIAuth)
	pg.GET("/prefix-lists", ctrl.ApiPeeringPrefixListList, ctrl.RequireRead)
	pg.POST("/prefix-lists", ctrl.ApiPeeringPrefixListCreate, ctrl.RequireWrite)
	pg.GET("/prefix-lists/:id", ctrl.ApiPeeringPrefixListGet, ctrl.RequireRead)
	pg.PUT("/prefix-lists/:id", ctrl.ApiPeeringPrefixListUpdate, ctrl.RequireWrite)
	pg.DELETE("/prefix-lists/:id", ctrl.ApiPeeringPrefixListDelete, ctrl.RequireWrite)
	pg.PUT("/prefix-lists/:id/entries", ctrl.ApiPeeringPrefixEntriesReplace, ctrl.RequireWrite)
	pg.POST("/prefix-lists/:id/fetch", ctrl.ApiPeeringPrefixListFetch, ctrl.RequireWrite)
	pg.POST("/prefix-lists/:id/withdraw", ctrl.ApiPeeringPrefixListWithdraw, ctrl.RequireWrite)
	pg.POST("/prefix-lists/:id/drift", ctrl.ApiPeeringPrefixListDrift, ctrl.RequireWrite)
	pg.GET("/fetch-sources", ctrl.ApiPeeringFetchSourceList, ctrl.RequireRead)
	pg.PUT("/fetch-sources", ctrl.ApiPeeringFetchSourcePut, ctrl.RequireWrite)
	pg.GET("/prefix-lists/:id/changes", ctrl.ApiPeeringPrefixListChanges, ctrl.RequireRead)
	pg.GET("/changes", ctrl.ApiPeeringChangeList, ctrl.RequireRead)
	pg.POST("/changes/:id/accept", ctrl.ApiPeeringChangeAccept, ctrl.RequireWrite)
	pg.POST("/changes/:id/reject", ctrl.ApiPeeringChangeReject, ctrl.RequireWrite)
	pg.GET("/route-maps", ctrl.ApiPeeringRouteMapList, ctrl.RequireRead)
	pg.POST("/route-maps", ctrl.ApiPeeringRouteMapCreate, ctrl.RequireWrite)
	pg.GET("/route-maps/:id", ctrl.ApiPeeringRouteMapGet, ctrl.RequireRead)
	pg.PUT("/route-maps/:id", ctrl.ApiPeeringRouteMapUpdate, ctrl.RequireWrite)
	pg.DELETE("/route-maps/:id", ctrl.ApiPeeringRouteMapDelete, ctrl.RequireWrite)
	pg.PUT("/route-maps/:id/clauses", ctrl.ApiPeeringClausesReplace, ctrl.RequireWrite)
	pg.GET("/relationship-policies", ctrl.ApiPeeringRelationshipList, ctrl.RequireRead)
	pg.PUT("/relationship-policies", ctrl.ApiPeeringRelationshipPut, ctrl.RequireWrite)
	pg.GET("/local-as", ctrl.ApiPeeringLocalASList, ctrl.RequireRead)
	pg.POST("/local-as", ctrl.ApiPeeringLocalASCreate, ctrl.RequireWrite)
	pg.GET("/local-as/:id", ctrl.ApiPeeringLocalASGet, ctrl.RequireRead)
	pg.PUT("/local-as/:id", ctrl.ApiPeeringLocalASUpdate, ctrl.RequireWrite)
	pg.DELETE("/local-as/:id", ctrl.ApiPeeringLocalASDelete, ctrl.RequireWrite)
	pg.GET("/routers", ctrl.ApiPeeringRouterList, ctrl.RequireRead)
	pg.POST("/routers", ctrl.ApiPeeringRouterCreate, ctrl.RequireWrite)
	pg.GET("/routers/:id", ctrl.ApiPeeringRouterGet, ctrl.RequireRead)
	pg.PUT("/routers/:id", ctrl.ApiPeeringRouterUpdate, ctrl.RequireWrite)
	pg.DELETE("/routers/:id", ctrl.ApiPeeringRouterDelete, ctrl.RequireWrite)
	pg.GET("/tables", ctrl.ApiPeeringTableList, ctrl.RequireRead)
	pg.POST("/tables", ctrl.ApiPeeringTableCreate, ctrl.RequireWrite)
	pg.GET("/tables/:id", ctrl.ApiPeeringTableGet, ctrl.RequireRead)
	pg.PUT("/tables/:id", ctrl.ApiPeeringTableUpdate, ctrl.RequireWrite)
	pg.DELETE("/tables/:id", ctrl.ApiPeeringTableDelete, ctrl.RequireWrite)
	pg.POST("/tables/:id/preview", ctrl.ApiPeeringTablePreview, ctrl.RequireWrite)
	pg.POST("/tables/:id/apply", ctrl.ApiPeeringTableApply, ctrl.RequireWrite)
	pg.GET("/ix", ctrl.ApiPeeringIXList, ctrl.RequireRead)
	pg.POST("/ix", ctrl.ApiPeeringIXCreate, ctrl.RequireWrite)
	pg.GET("/ix/:id", ctrl.ApiPeeringIXGet, ctrl.RequireRead)
	pg.PUT("/ix/:id", ctrl.ApiPeeringIXUpdate, ctrl.RequireWrite)
	pg.DELETE("/ix/:id", ctrl.ApiPeeringIXDelete, ctrl.RequireWrite)
	pg.GET("/ix/:id/lans", ctrl.ApiPeeringIXLANList, ctrl.RequireRead)
	pg.POST("/ix/:id/lans", ctrl.ApiPeeringIXLANCreate, ctrl.RequireWrite)
	pg.PUT("/ix-lans/:id", ctrl.ApiPeeringIXLANUpdate, ctrl.RequireWrite)
	pg.DELETE("/ix-lans/:id", ctrl.ApiPeeringIXLANDelete, ctrl.RequireWrite)
	pg.GET("/ix-lans/:id/attachments", ctrl.ApiPeeringIXAttachmentList, ctrl.RequireRead)
	pg.POST("/ix-lans/:id/attachments", ctrl.ApiPeeringIXAttachmentCreate, ctrl.RequireWrite)
	pg.PUT("/ix-attachments/:id", ctrl.ApiPeeringIXAttachmentUpdate, ctrl.RequireWrite)
	pg.DELETE("/ix-attachments/:id", ctrl.ApiPeeringIXAttachmentDelete, ctrl.RequireWrite)
	pg.GET("/pnis", ctrl.ApiPeeringPNIList, ctrl.RequireRead)
	pg.POST("/pnis", ctrl.ApiPeeringPNICreate, ctrl.RequireWrite)
	pg.GET("/pnis/:id", ctrl.ApiPeeringPNIGet, ctrl.RequireRead)
	pg.PUT("/pnis/:id", ctrl.ApiPeeringPNIUpdate, ctrl.RequireWrite)
	pg.DELETE("/pnis/:id", ctrl.ApiPeeringPNIDelete, ctrl.RequireWrite)
	pg.GET("/groups", ctrl.ApiPeeringGroupList, ctrl.RequireRead)
	pg.POST("/groups", ctrl.ApiPeeringGroupCreate, ctrl.RequireWrite)
	pg.GET("/groups/:id", ctrl.ApiPeeringGroupGet, ctrl.RequireRead)
	pg.PUT("/groups/:id", ctrl.ApiPeeringGroupUpdate, ctrl.RequireWrite)
	pg.DELETE("/groups/:id", ctrl.ApiPeeringGroupDelete, ctrl.RequireWrite)
	pg.GET("/sessions", ctrl.ApiPeeringSessionList, ctrl.RequireRead)
	pg.POST("/sessions", ctrl.ApiPeeringSessionCreate, ctrl.RequireWrite)
	pg.GET("/sessions/:id", ctrl.ApiPeeringSessionGet, ctrl.RequireRead)
	pg.PUT("/sessions/:id", ctrl.ApiPeeringSessionUpdate, ctrl.RequireWrite)
	pg.DELETE("/sessions/:id", ctrl.ApiPeeringSessionDelete, ctrl.RequireWrite)
	pg.POST("/sessions/:id/preview", ctrl.ApiPeeringSessionPreview, ctrl.RequireWrite)
	pg.POST("/sessions/:id/apply", ctrl.ApiPeeringSessionApply, ctrl.RequireWrite)
	pg.GET("/candidates", ctrl.ApiPeeringCandidateList, ctrl.RequireRead)
	pg.POST("/candidates/:id/accept", ctrl.ApiPeeringCandidateAccept, ctrl.RequireWrite)
	pg.POST("/candidates/:id/dismiss", ctrl.ApiPeeringCandidateDismiss, ctrl.RequireWrite)
	pg.POST("/peeringdb/refresh", ctrl.ApiPeeringDBRefresh, ctrl.RequireWrite)
	pg.GET("/spoof-acls", ctrl.ApiPeeringSpoofList, ctrl.RequireRead)
	pg.POST("/spoof-acls", ctrl.ApiPeeringSpoofCreate, ctrl.RequireWrite)
	pg.GET("/spoof-acls/:id", ctrl.ApiPeeringSpoofGet, ctrl.RequireRead)
	pg.PUT("/spoof-acls/:id", ctrl.ApiPeeringSpoofUpdate, ctrl.RequireWrite)
	pg.DELETE("/spoof-acls/:id", ctrl.ApiPeeringSpoofDelete, ctrl.RequireWrite)

	cfg := api.Group("/config", ctrl.RequireAPIAuth)
	cfg.GET("/scopes", ctrl.ApiConfigScopeList, ctrl.RequireRead)
	cfg.GET("/scopes/tree", ctrl.ApiConfigScopeTree, ctrl.RequireRead)
	cfg.POST("/scopes", ctrl.ApiConfigScopeCreate, ctrl.RequireWrite)
	cfg.PUT("/scopes/:id", ctrl.ApiConfigScopeUpdate, ctrl.RequireWrite)
	cfg.POST("/scopes/:id/move", ctrl.ApiConfigScopeMove, ctrl.RequireWrite)
	cfg.POST("/scopes/:id/detach", ctrl.ApiConfigScopeDetach, ctrl.RequireWrite)
	cfg.GET("/scopes/:id/features", ctrl.ApiConfigFeatureList, ctrl.RequireRead)
	cfg.POST("/scopes/:id/features", ctrl.ApiConfigFeatureCreate, ctrl.RequireWrite)
	cfg.PUT("/features/:id", ctrl.ApiConfigFeatureUpdate, ctrl.RequireWrite)
	cfg.DELETE("/features/:id", ctrl.ApiConfigFeatureDelete, ctrl.RequireWrite)
	cfg.DELETE("/scopes/:id", ctrl.ApiConfigScopeDelete, ctrl.RequireWrite)
	cfg.GET("/variables", ctrl.ApiConfigVariableList, ctrl.RequireRead)
	cfg.GET("/variables/:id", ctrl.ApiConfigVariableGet, ctrl.RequireRead)
	cfg.POST("/variables", ctrl.ApiConfigVariableCreate, ctrl.RequireWrite)
	cfg.PUT("/variables/:id", ctrl.ApiConfigVariableUpdate, ctrl.RequireWrite)
	cfg.DELETE("/variables/:id", ctrl.ApiConfigVariableDelete, ctrl.RequireWrite)
	cfg.GET("/assignments", ctrl.ApiConfigAssignmentList, ctrl.RequireRead)
	cfg.PUT("/assignments", ctrl.ApiConfigAssignmentUpsert, ctrl.RequireWrite)
	cfg.DELETE("/assignments/:id", ctrl.ApiConfigAssignmentDelete, ctrl.RequireWrite)
	cfg.GET("/resolve", ctrl.ApiConfigResolve, ctrl.RequireRead)
	cfg.GET("/matrix", ctrl.ApiConfigMatrix, ctrl.RequireRead)
	cfg.GET("/resources/free", ctrl.ApiConfigResourcesFree, ctrl.RequireRead)
	cfg.GET("/service-types", ctrl.ApiConfigServiceTypeList, ctrl.RequireRead)
	cfg.GET("/service-types/:id", ctrl.ApiConfigServiceTypeGet, ctrl.RequireRead)
	cfg.POST("/service-types", ctrl.ApiConfigServiceTypeCreate, ctrl.RequireWrite)
	cfg.PUT("/service-types/:id", ctrl.ApiConfigServiceTypeUpdate, ctrl.RequireWrite)
	cfg.DELETE("/service-types/:id", ctrl.ApiConfigServiceTypeDelete, ctrl.RequireWrite)
	cfg.GET("/service-types/:id/connection-types/:ctid/image", ctrl.ApiConfigConnectionTypeImageGet, ctrl.RequireRead)
	cfg.PUT("/service-types/:id/connection-types/:ctid/image", ctrl.ApiConfigConnectionTypeImagePut, ctrl.RequireWrite)
	cfg.GET("/platform-packs", ctrl.ApiConfigLegacyGone, ctrl.RequireRead)
	cfg.GET("/platform-packs/:id", ctrl.ApiConfigLegacyGone, ctrl.RequireRead)
	cfg.POST("/platform-packs", ctrl.ApiConfigLegacyGone, ctrl.RequireWrite)
	cfg.PUT("/platform-packs/:id", ctrl.ApiConfigLegacyGone, ctrl.RequireWrite)
	cfg.DELETE("/platform-packs/:id", ctrl.ApiConfigLegacyGone, ctrl.RequireWrite)
	cfg.GET("/macros", ctrl.ApiConfigMacroList, ctrl.RequireRead)
	cfg.GET("/macros/:id", ctrl.ApiConfigMacroGet, ctrl.RequireRead)
	cfg.POST("/macros", ctrl.ApiConfigMacroCreate, ctrl.RequireWrite)
	cfg.PUT("/macros/:id", ctrl.ApiConfigMacroUpdate, ctrl.RequireWrite)
	cfg.DELETE("/macros/:id", ctrl.ApiConfigMacroDelete, ctrl.RequireWrite)
	cfg.POST("/bundle/export", ctrl.ApiConfigBundleExport, ctrl.RequireRead)
	cfg.POST("/bundle/import", ctrl.ApiConfigBundleImport, ctrl.RequireWrite)
	cfg.GET("/templates", ctrl.ApiConfigLegacyGone, ctrl.RequireRead)
	cfg.GET("/templates/:id", ctrl.ApiConfigLegacyGone, ctrl.RequireRead)
	cfg.POST("/templates", ctrl.ApiConfigLegacyGone, ctrl.RequireWrite)
	cfg.PUT("/templates/:id", ctrl.ApiConfigLegacyGone, ctrl.RequireWrite)
	cfg.DELETE("/templates/:id", ctrl.ApiConfigLegacyGone, ctrl.RequireWrite)
	cfg.POST("/render", ctrl.ApiConfigRender, ctrl.RequireRead)

	opt := api.Group("/optical", ctrl.RequireAPIAuth, ctrl.RequireOpticalEnabled)
	opt.GET("/kind-maps", ctrl.ApiOpticalKindMapList, ctrl.RequireAdmin)
	opt.POST("/kind-maps", ctrl.ApiOpticalKindMapCreate, ctrl.RequireAdmin)
	opt.PUT("/kind-maps/:id", ctrl.ApiOpticalKindMapUpdate, ctrl.RequireAdmin)
	opt.DELETE("/kind-maps/:id", ctrl.ApiOpticalKindMapDelete, ctrl.RequireAdmin)
	opt.GET("/ports/:id", ctrl.ApiOpticalPortGet, ctrl.RequireRead)
	opt.PUT("/ports/:id", ctrl.ApiOpticalPortPut, ctrl.RequireWrite)
	opt.DELETE("/ports/:id", ctrl.ApiOpticalPortDelete, ctrl.RequireWrite)
	opt.GET("/xconnects", ctrl.ApiOpticalXConnectList, ctrl.RequireRead)
	opt.POST("/xconnects", ctrl.ApiOpticalXConnectCreate, ctrl.RequireWrite)
	opt.DELETE("/xconnects/:id", ctrl.ApiOpticalXConnectDelete, ctrl.RequireWrite)
	opt.POST("/trace", ctrl.ApiOpticalTrace, ctrl.RequireRead)
	opt.POST("/retrace-stale", ctrl.ApiOpticalRetraceStale, ctrl.RequireWrite)
	opt.GET("/device/:id/ports", ctrl.ApiDeviceOpticalPorts, ctrl.RequireRead)
	opt.PUT("/device/:id/inventory", ctrl.ApiOpticalDeviceInventoryPut, ctrl.RequireWrite)

	maint := api.Group("/maintenance", ctrl.RequireAPIAuth, ctrl.RequireOpticalEnabled)
	maint.GET("", ctrl.ApiMaintenanceList, ctrl.RequireRead)
	maint.GET("/:id", ctrl.ApiMaintenanceGet, ctrl.RequireRead)
	maint.POST("", ctrl.ApiMaintenanceCreate, ctrl.RequireWrite)
	maint.PUT("/:id", ctrl.ApiMaintenanceUpdate, ctrl.RequireWrite)
	maint.GET("/:id/impact", ctrl.ApiMaintenanceImpact, ctrl.RequireRead)
	maint.POST("/:id/notify", ctrl.ApiMaintenanceNotify, ctrl.RequireWrite)

	api.GET("/contact/:id/customers", ctrl.ApiContactCustomers, ctrl.RequireAPIAuth, ctrl.RequireRead)
	api.PUT("/contact/:id/customers", ctrl.ApiContactCustomersPut, ctrl.RequireAPIAuth, ctrl.RequireWrite)
	api.GET("/customer/:id/contacts", ctrl.ApiCustomerContacts, ctrl.RequireAPIAuth, ctrl.RequireRead)

	// ----- API users -----
	// All five use custom handlers (not the generic CRUD handler): Create/
	// Update hash an incoming password into PasswordHash, List/GetOne
	// preload+flatten the Roles many2many association into UserDTO.RoleIDs -
	// neither can happen through the generic DTO<->JSON<->model round-trip,
	// since both PasswordHash and Roles are json:"-" on the model - and
	// Delete refuses to remove a user holding the "admin" role.
	adminApi.GET("/users", ctrl.ApiUserList)
	adminApi.GET("/users/:id", ctrl.ApiUserGetOne)
	adminApi.PUT("/users/:id", ctrl.ApiUserUpdate)
	adminApi.POST("/users", ctrl.ApiUserCreate)
	adminApi.DELETE("/users/:id", ctrl.ApiUserDelete)

	// ----- API roles -----
	roles_ := NewSecureCRUDHandler[models.Role, models.RoleDTO](DB)
	adminApi.GET("/roles", roles_.GetAll)
	adminApi.GET("/roles/:id", roles_.GetOne)
	adminApi.PUT("/roles/:id", ctrl.ApiRoleUpdate)
	adminApi.POST("/roles", roles_.Create)

	// ----- API worker nodes -----
	// The admin-editable list of remote hosts RemoteManager dials out to
	// (see internal/worker/hub.go) - reconciled against live connections
	// every ~10s, not notified on write, so no extra wiring is needed here
	// beyond the CRUD handlers. GetAll/GetOne use the generic handler
	// (Token is json:"-", so it's never leaked); Create/Update are
	// hand-written - see ApiWorkerNodeCreate's doc comment.
	workerNodes_ := NewSecureCRUDHandler[models.WorkerNode, models.WorkerNodeDTO](DB)
	adminApi.GET("/worker-nodes", workerNodes_.GetAll)
	adminApi.GET("/worker-nodes/:id", workerNodes_.GetOne)
	adminApi.GET("/worker-nodes/:id/token", ctrl.ApiWorkerNodeToken)
	adminApi.PUT("/worker-nodes/:id", ctrl.ApiWorkerNodeUpdate)
	adminApi.POST("/worker-nodes", ctrl.ApiWorkerNodeCreate)

	adminApi.GET("/radius/clients", ctrl.ApiRadiusClients)
	adminApi.GET("/radius/clients/:id/secret", ctrl.ApiRadiusClientSecret)
	adminApi.POST("/radius/clients", ctrl.ApiRadiusClientCreate)
	adminApi.PUT("/radius/clients/:id", ctrl.ApiRadiusClientUpdate)
	adminApi.DELETE("/radius/clients/:id", ctrl.ApiRadiusClientDelete)
	adminApi.GET("/radius/policies", ctrl.ApiRadiusPolicies)
	adminApi.POST("/radius/policies", ctrl.ApiRadiusPolicyCreate)
	adminApi.PUT("/radius/policies/:id", ctrl.ApiRadiusPolicyUpdate)
	adminApi.DELETE("/radius/policies/:id", ctrl.ApiRadiusPolicyDelete)
	adminApi.GET("/radius/device-roles", ctrl.ApiRadiusDeviceRoles)
	adminApi.GET("/radius/events", ctrl.ApiRadiusEvents)

	// ----- API device-sync credentials -----
	// The admin-editable list of per-device login credentials
	// internal/device-sync uses (see web/handle_device_sync.go's
	// ApiDeviceSyncConfig) - same shape as worker nodes above: GetAll/GetOne/
	// Delete use the generic handler (Password is json:"-", so it's never
	// leaked); Create/Update are hand-written.
	deviceSyncAuth_ := NewSecureCRUDHandler[models.DeviceSyncAuth, models.DeviceSyncAuthDTO](DB)
	adminApi.GET("/device-sync-auth", deviceSyncAuth_.GetAll)
	adminApi.GET("/device-sync-auth/:id", deviceSyncAuth_.GetOne)
	adminApi.GET("/device-sync-auth/:id/password", ctrl.ApiDeviceSyncAuthPassword)
	adminApi.PUT("/device-sync-auth/:id", ctrl.ApiDeviceSyncAuthUpdate)
	adminApi.POST("/device-sync-auth", ctrl.ApiDeviceSyncAuthCreate)
	adminApi.DELETE("/device-sync-auth/:id", deviceSyncAuth_.Delete)

	// ----- API settings -----
	adminApi.GET("/settings", ctrl.ApiSettingsGet)
	adminApi.PUT("/settings", ctrl.ApiSettingsUpdate)
	adminApi.GET("/peering-settings", ctrl.ApiPeeringSettingsGet)
	adminApi.PUT("/peering-settings", ctrl.ApiPeeringSettingsPut)
	adminApi.POST("/settings/test-email", ctrl.ApiSettingsTestEmail)

	// ----- API: external OpenLDAP / AD servers (Admin -> Directory) -----
	adminApi.GET("/ldap/servers", ctrl.ApiLdapServers)
	adminApi.POST("/ldap/servers", ctrl.ApiLdapServerCreate)
	adminApi.PUT("/ldap/servers/reorder", ctrl.ApiLdapServersReorder)
	adminApi.PUT("/ldap/servers/:id", ctrl.ApiLdapServerUpdate)
	adminApi.DELETE("/ldap/servers/:id", ctrl.ApiLdapServerDelete)
	adminApi.POST("/ldap/test", ctrl.ApiLdapTestConnection)

	// ----- API: LDAP/AD tree browse (Directory Authorization tab, group picker) -----
	adminApi.GET("/ldap/browse", ctrl.ApiLdapBrowse)

	// Directory page: read the tree for AD and OpenLDAP. Writes (people and
	// groups) are refused unless the server type is OpenLDAP-compatible and
	// ldap_writeback is set in the config file.
	adminApi.GET("/ldap/directory", ctrl.ApiLdapDirectoryStatus)
	adminApi.GET("/ldap/entry", ctrl.ApiLdapEntry)
	adminApi.POST("/ldap/people", ctrl.ApiLdapPersonCreate)
	adminApi.PUT("/ldap/people", ctrl.ApiLdapPersonUpdate)
	adminApi.DELETE("/ldap/people", ctrl.ApiLdapPersonDelete)
	adminApi.POST("/ldap/groups", ctrl.ApiLdapGroupCreate)
	adminApi.PUT("/ldap/groups", ctrl.ApiLdapGroupUpdate)
	adminApi.DELETE("/ldap/groups", ctrl.ApiLdapGroupDelete)

	adminApi.GET("/ldap/internal", ctrl.ApiLdapInternalGet)
	adminApi.PUT("/ldap/internal", ctrl.ApiLdapInternalUpdate)
	adminApi.POST("/ldap/ous", ctrl.ApiLdapOUCreate)
	adminApi.PUT("/ldap/ous/:id", ctrl.ApiLdapOUUpdate)
	adminApi.DELETE("/ldap/ous/:id", ctrl.ApiLdapOUDelete)
	adminApi.PUT("/ldap/place", ctrl.ApiLdapPlace)
	adminApi.PUT("/ldap/roles/:id/members", ctrl.ApiRoleMembersUpdate)

	// ----- API: LDAP group -> role mappings (Directory Authorization tab) -----
	ldapRoleMappings_ := NewSecureCRUDHandler[models.LdapRoleMapping, models.LdapRoleMappingDTO](DB)
	adminApi.GET("/ldap-role-mappings", ldapRoleMappings_.GetAll)
	adminApi.GET("/ldap-role-mappings/:id", ldapRoleMappings_.GetOne)
	adminApi.PUT("/ldap-role-mappings/:id", ldapRoleMappings_.Update)
	adminApi.POST("/ldap-role-mappings", ldapRoleMappings_.Create)
	adminApi.DELETE("/ldap-role-mappings/:id", ldapRoleMappings_.Delete)

	// ----- API: dashboard links (Admin -> Settings -> Dashboard) -----
	// GetOne/Update/Delete use the generic handler; List/Create/Reorder are
	// hand-written to maintain Position - see web/handle_links.go.
	links_ := NewSecureCRUDHandler[models.Link, models.LinkDTO](DB)
	adminApi.PUT("/links/reorder", ctrl.ApiLinksReorder)
	adminApi.GET("/links", ctrl.ApiLinksList)
	adminApi.GET("/links/:id", links_.GetOne)
	adminApi.PUT("/links/:id", links_.Update)
	adminApi.POST("/links", ctrl.ApiLinkCreate)
	adminApi.DELETE("/links/:id", links_.Delete)
	// Plain-auth read route so the dashboard (visible to every logged-in
	// user, not just admins) can display the same list.
	api.GET("/links", ctrl.ApiLinksList, ctrl.RequireAPIAuth)

	// ----- API: current user's own profile -----
	api.GET("/me", ctrl.ApiMeGet, ctrl.RequireAPIAuth)
	api.PUT("/me", ctrl.ApiMeUpdate, ctrl.RequireAPIAuth)

	// ----- API: live log stream for the frontend's log window -----
	// Operators run syncs and need the same tail as admins. Viewers stay out:
	// lines can carry hostnames and internal error text.
	api.GET("/logs/ws", ctrl.ApiLogsWebSocket, ctrl.RequireAPIAuth, ctrl.RequireWrite)

	// Without this, an unmatched /api/* request (typo'd endpoint, removed
	// route, ...) would fall through to the "/*" SPA catch-all below and get
	// back a 200 HTML page instead of a 404 - confusing for an API caller
	// expecting JSON.
	api.Any("/*", func(c *echo.Context) error {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "not found"})
	})

	remoteManager.SetAPIHandler(e)
	go remoteManager.Run(context.Background())

	// Start server
	var bind string
	if p.Bind != "" {
		bind = p.Bind
	} else {
		bind = util.Config.Web.Bind
	}
	if err := drivers.InitSSHPoolFromDriver(p.Config.Driver); err != nil {
		return err
	}

	slog.Info("Server started", "bind-listen", bind)
	err = e.Start(bind)
	if err != http.ErrServerClosed {
		slog.Error("Error closing Server", "err", err)
	}
	return err
}
