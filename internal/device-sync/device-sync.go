// syncs interfaces, addresses, VRF-aware address
// dedup, LLDP-discovered cable connections, and on-device services
// (ELINE/ELAN as NetBox L2VPNs, L3VPN as VRFs — kinds come from cfgmgmt
// service types) from live network devices into NetBox. The
// device/interface/address snapshot read for comparison comes from
// factum's own DB (already synced from Netbox by internal/netbox, see
// FactumAPI) rather than Netbox directly - only the actual writes go
// straight to Netbox (see NetboxAPI).
package devicesync

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netbox"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/optical"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"golang.org/x/sync/errgroup"
)

// InventoryAPI writes the columns device-sync owns into Factum. Nil
// skips that write. NetBox writes still run when a NetBox client is passed.
// ServiceLink is one discovered circuit. ServiceID is the existing Factum
// service id. Interfaces are the local attachment names. A missing service
// is left alone.
type ServiceLink struct {
	ServiceID  string   `json:"service_id"`
	Interfaces []string `json:"interfaces"`
}

type InventoryAPI interface {
	ApplyDevice(deviceID uint, live []drivers.Interface, namespace string) error
	EnsureCableByName(deviceA uint, nameA string, deviceB uint, nameB string) error
	AttachServices(deviceID uint, links []ServiceLink) error
}

// SyncOptions controls which devices are synced and how destructive
// changes are confirmed
type SyncOptions struct {
	Name       string // sync only the device with this name, "" for all
	Platform   string // sync only devices with this Netbox platform, "" for all
	Unattended bool   // don't prompt before deleting an interface/address
	// Inventory writes Factum in the same run. Nil keeps the NetBox-only path.
	Inventory InventoryAPI
}

// FactumAPI narrows *factum.FactumClient to what DeviceSync needs, so tests
// can substitute a fake - same shape as NetboxAPI.
type FactumAPI interface {
	// GetDevices returns every device, without interfaces/addresses
	// populated - used only for the device-selection filter pass.
	GetDevices() ([]*models.Device, error)
	// GetDeviceByName returns one device with interfaces/addresses
	// populated.
	GetDeviceByName(name string) (*models.Device, error)
	// GetDevicesWithInterfaces returns every device with interfaces and
	// addresses populated. Prefix creation uses it to name devices that
	// already hold an address in a new /29, /30, or /31.
	GetDevicesWithInterfaces() ([]*models.Device, error)
	// ApplyOpticalInventory persists a driver's optical dump on the device.
	ApplyOpticalInventory(deviceID uint, inv optical.Inventory) (*optical.ApplyResult, error)
	// ForgetNetboxCable drops a connection device-sync has already deleted
	// in NetBox, so the Factum snapshot does not keep the cable id.
	ForgetNetboxCable(netboxID uint) error
}

// devicePair is a factum device (already synced from Netbox) paired with
// its parsed live config and the driver used to fetch it (kept around for
// syncConnections' GetNeighbors call)
type devicePair struct {
	nbDevice *models.Device
	config   *drivers.DeviceConfig
	driver   drivers.DriverClient
}

type DeviceSync struct {
	nb       *NetboxMgr
	factum   FactumAPI
	cfg      *util.ConfigDeviceSync
	reporter jobevent.Reporter
	opts     SyncOptions
	pairs    []devicePair

	// connMu serializes syncConnection: an LLDP-discovered link's two ends
	// belong to two different pairs, each processed by its own
	// forEachPair worker, and both sides read-then-act on the same cable -
	// without this, two workers can race to create/repair/delete it
	// concurrently.
	connMu sync.Mutex

	// promptMu keeps delete prompts and reporter lines from different
	// workers off the same screen line. promptIn is the one stdin reader
	// those prompts share; a fresh bufio.Reader per prompt would discard
	// keystrokes the previous reader had already buffered.
	promptMu sync.Mutex
	promptIn *bufio.Reader

	// deviceCache memoizes factum.GetDeviceByName within one run: it's
	// called both to build each pair's full snapshot (connectDevice) and to
	// resolve LLDP neighbors (syncConnections), and the same device
	// commonly shows up as both - e.g. two routers directly cabled together
	// that are both being synced in this run.
	deviceCache   map[string]*models.Device
	deviceCacheMu sync.Mutex

	// factumPrefixNames is masked CIDR → device names from Factum that
	// hold an address in that prefix. Loaded once, and only when a /29,
	// /30, or /31 is created. Devices connected in this run are left out:
	// their live config is the address list for those names.
	factumPrefixNamesOnce sync.Once
	factumPrefixNames     map[string]map[string]struct{}

	// inventoryMaps is sync_source → netbox_type from cfgmgmt service
	// types (ELINE→evpl, ELAN→vpls, L3VPN→vrf), fetched via
	// /api/device-sync-config. Loaded once per run.
	inventoryMaps map[string]string

	// slaByType is device type id → template port name → alarm_timeperiod.
	// Set once before workers start. Read-only after that.
	slaByType map[uint]map[string]string

	// cables are LLDP pairs noted during syncConnections and written to
	// Factum after ApplyDevice, so a port created in this run can be cabled.
	cables []notedCable
}

type notedCable struct {
	aDev, bDev   uint
	aName, bName string
}

// Sync fetches every eligible device from factum (already synced from
// Netbox), connects to each over its driver, and syncs
// interfaces/addresses/connections/prefixes back to Netbox.
func Sync(api NetboxAPI, factumAPI FactumAPI, cfg *util.ConfigDeviceSync, reporter jobevent.Reporter, opts SyncOptions) error {
	ds := &DeviceSync{
		factum:      factumAPI,
		cfg:         cfg,
		opts:        opts,
		deviceCache: map[string]*models.Device{},
	}
	// One lock for prompts and progress lines. forEachPair runs several
	// devices at once; without it every worker prints "Delete ...? [y/N]"
	// on the same line and they all read stdin together.
	reporter = lockedReporter{inner: reporter, mu: &ds.promptMu}
	ds.reporter = reporter
	if api != nil {
		ds.nb = NewNetboxMgr(api, reporter)
	}
	ds.slaByType = indexTemplateSLAs(templateSLAsOf(cfg))
	return ds.run()
}

// lockedReporter serializes Emit with confirmDelete's prompt so a progress
// line cannot land in the middle of a question.
type lockedReporter struct {
	inner jobevent.Reporter
	mu    *sync.Mutex
}

func (r lockedReporter) Emit(level jobevent.Level, format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inner != nil {
		r.inner.Emit(level, format, args...)
	}
}

func (r lockedReporter) EmitErr(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inner != nil {
		r.inner.EmitErr(err)
	}
}

// factumDevice returns the named device (with interfaces/addresses
// populated) from factum, from ds.deviceCache unless this is the first
// lookup for that name this run.
func (ds *DeviceSync) factumDevice(name string) (*models.Device, error) {
	ds.deviceCacheMu.Lock()
	defer ds.deviceCacheMu.Unlock()
	if d, ok := ds.deviceCache[name]; ok {
		return d, nil
	}
	d, err := ds.factum.GetDeviceByName(name)
	if err != nil {
		return nil, err
	}
	ds.deviceCache[name] = d
	return d, nil
}

func (ds *DeviceSync) run() error {
	ds.reporter.Emit(jobevent.Info, "device-sync started")
	ds.loadInventoryMaps()

	if ds.opts.Platform != "" {
		if _, ok := drivers.SupportedPlatforms[strings.ToLower(ds.opts.Platform)]; !ok {
			ds.reporter.Emit(jobevent.Error, "unknown platform %q", ds.opts.Platform)
			return nil
		}
	}

	devices, err := ds.devicesToSync()
	if err != nil {
		return err
	}

	toConnect, skipped := ds.selectDevices(devices)
	ds.reporter.Emit(jobevent.Info, "device-sync: %d devices from factum, %d selected", len(devices), len(toConnect))
	if len(toConnect) == 0 && len(skipped) > 0 {
		ds.reporter.Emit(jobevent.Warning, "device-sync: no devices selected: %s", formatSkipCounts(skipped))
	}
	ds.connectDevices(toConnect)

	// NetBox phases. Skipped when the integration is off (nil client).
	// Factum still receives the live read below.
	if ds.nb != nil {
		// VLAN group, resolved once up front (not per device) - every VLAN-
		// touching phase below no-ops if VlanGroupName is unset, making VLAN
		// sync opt-in via Settings.
		if ds.cfg.VlanGroupName != "" {
			if _, err := ds.nb.EnsureVlanGroup(ds.cfg.VlanGroupName); err != nil {
				ds.reporter.Emit(jobevent.Error, "resolve netbox vlan group %q: %v", ds.cfg.VlanGroupName, err)
			}
		}

		// VRFs first so interface/address VRF-by-name writes can resolve.
		ds.forEachPair(ds.syncVRFs)

		// Interfaces, order matters: adopt the device's spelling before
		// delete, or a case-only mismatch (Vlan777 vs vlan777) is deleted
		// and created again. Delete still runs before create so a moved
		// interface can't collide with itself. Description/VRF sync last.
		ds.forEachPair(ds.syncInterfaceNames)
		ds.forEachPair(ds.interfacesDelete)
		ds.forEachPair(ds.interfacesCreate)
		ds.forEachPair(ds.syncInterfaceValues)

		// Vlans: definitions first, then each interface's tagged/untagged
		// assignment (which needs the vlans to already exist in netbox).
		// NOTE: Disabled for now, problem with same VLAN in multiple devices (in same site)
		// ds.forEachPair(ds.syncVlans)
		// ds.forEachPair(ds.syncInterfaceVlans)

		// Addresses, order matters: delete before create before update.
		ds.forEachPair(ds.addressesDelete)
		ds.forEachPair(ds.addressesCreate)
		ds.forEachPair(ds.addressesUpdate)

		// Prefixes for the addresses just synced.
		ds.forEachPair(ds.syncPrefixes)

		// On-device services as Netbox L2VPNs (ELINE→evpl, ELAN→vpls) +
		// terminations on the local AC interface(s). Runs after
		// interfacesCreate so subinterfaces/SAPs already exist in Netbox and
		// can be terminated on. Mapping comes from cfgmgmt service types.
		ds.forEachPair(ds.syncInventoryL2)
	}

	// Connections between devices, based on LLDP. NetBox cables run only
	// when a client is set. Factum cables are flushed after ApplyDevice.
	ds.forEachPair(ds.syncConnections)

	// Open ROADM (and any future OpticalClient): write NetBox optical CFs
	// and persist Factum OpticalPort / OpticalXConnect.
	ds.forEachPair(ds.syncOpticalInventory)

	if err := ds.applyFactum(); err != nil {
		return err
	}

	var writes uint64
	if ds.nb != nil {
		writes = ds.nb.WriteCount()
	}
	ds.reporter.Emit(jobevent.Info, "device-sync: netbox writes %d", writes)
	slog.Info("device-sync finished", "netbox_writes", writes)
	return nil
}

func (ds *DeviceSync) applyFactum() error {
	if ds.opts.Inventory == nil {
		return nil
	}
	namespace := ""
	if ds.cfg != nil {
		namespace = ds.cfg.PrefixNamespace
	}
	for i := range ds.pairs {
		pair := &ds.pairs[i]
		if pair.nbDevice == nil || pair.config == nil {
			continue
		}
		live := make([]drivers.Interface, 0, len(pair.config.Interfaces))
		for _, iface := range pair.config.Interfaces {
			if iface != nil {
				live = append(live, *iface)
			}
		}
		if err := ds.opts.Inventory.ApplyDevice(pair.nbDevice.ID, live, namespace); err != nil {
			ds.reporter.Emit(jobevent.Error, "%s: factum inventory: %v", pair.nbDevice.Name, err)
			return err
		}
		links := discoveredServiceLinks(pair.config)
		if len(links) == 0 {
			continue
		}
		if err := ds.opts.Inventory.AttachServices(pair.nbDevice.ID, links); err != nil {
			ds.reporter.Emit(jobevent.Error, "%s: factum services: %v", pair.nbDevice.Name, err)
			return err
		}
	}
	for _, cable := range ds.cables {
		if err := ds.opts.Inventory.EnsureCableByName(cable.aDev, cable.aName, cable.bDev, cable.bName); err != nil {
			ds.reporter.Emit(jobevent.Error, "factum cable %s %s: %v", cable.aName, cable.bName, err)
			return err
		}
	}
	return nil
}

func discoveredServiceLinks(dc *drivers.DeviceConfig) []ServiceLink {
	attachments := append(elineAttachments(dc), elanAttachments(dc)...)
	links := make([]ServiceLink, 0, len(attachments))
	for _, att := range attachments {
		if att.name == "" || len(att.ifaceNames) == 0 {
			continue
		}
		links = append(links, ServiceLink{ServiceID: att.name, Interfaces: att.ifaceNames})
	}
	return links
}

func (ds *DeviceSync) rememberLLDPCable(aDev uint, aName string, bDev uint, bName string) {
	if ds.opts.Inventory == nil || aDev == 0 || bDev == 0 || aName == "" || bName == "" {
		return
	}
	if aDev > bDev || (aDev == bDev && aName > bName) {
		aDev, bDev = bDev, aDev
		aName, bName = bName, aName
	}
	ds.connMu.Lock()
	defer ds.connMu.Unlock()
	for _, got := range ds.cables {
		if got.aDev == aDev && got.bDev == bDev && got.aName == aName && got.bName == bName {
			return
		}
	}
	ds.cables = append(ds.cables, notedCable{aDev: aDev, bDev: bDev, aName: aName, bName: bName})
}

// devicesToSync returns the devices run() should consider: just the named
// device (a single, server-side-filtered factum query) when opts.Name is
// set, or the full device list otherwise - a --name run has no reason to
// fetch every other device from factum first. This is the shallow list
// (no interfaces/addresses - selectDevices only needs Name/Status/
// Platform); connectDevice fetches each selected device's full snapshot
// separately. selectDevices still applies its usual filters
// (ignore-list/states/platform) to the result either way.
func (ds *DeviceSync) devicesToSync() ([]*models.Device, error) {
	if ds.opts.Name == "" {
		return ds.factum.GetDevices()
	}
	device, err := ds.factum.GetDeviceByName(ds.opts.Name)
	if err != nil {
		ds.reporter.Emit(jobevent.Error, "device %q not found in factum: %v", ds.opts.Name, err)
		return nil, nil
	}
	return []*models.Device{device}, nil
}

// workerLimit is how many devices this run handles at once, both while
// connecting (SSH/NETCONF to the device itself) and in each forEachPair
// phase (REST calls to Netbox). Each phase still runs to completion across
// every pair before the next phase starts (see run()), so this only
// parallelizes independent, same-phase, per-device work. The count is
// Settings.DeviceSyncWorkers; a missing config or a value below 1 keeps
// models.DefaultDeviceSyncWorkers. errgroup treats a limit below 1 as
// unlimited, so this never returns that.
func (ds *DeviceSync) workerLimit() int {
	n := 0
	if ds.cfg != nil {
		n = ds.cfg.Workers
	}
	return models.DeviceSyncWorkerCount(n)
}

// forEachPair runs fn over every pair, up to workerLimit at a time, and
// waits for all of them to finish before returning - callers rely on that to
// sequence phases (run()'s delete-before-create-before-update comments).
// Pairs are independent devices, so this is safe in general; the exceptions
// (netboxtool.Cache, EnsurePrefix's check-then-create, syncConnection's
// cross-pair cable) are locked internally rather than handled here.
func (ds *DeviceSync) forEachPair(fn func(*devicePair)) {
	var g errgroup.Group
	g.SetLimit(ds.workerLimit())
	for i := range ds.pairs {
		pair := &ds.pairs[i]
		g.Go(func() error {
			fn(pair)
			return nil
		})
	}
	g.Wait() //nolint:errcheck // fn never returns an error
}

// selectDevices keeps devices that pass the device-states/ignore-list/
// name/platform filters. skipped counts the rest by reason, with one
// example device name, so a run that syncs nothing says why.
func (ds *DeviceSync) selectDevices(devices []*models.Device) ([]*models.Device, map[string]skipCount) {
	var selected []*models.Device
	skipped := map[string]skipCount{}
	for _, d := range devices {
		reason := ds.rejectReason(d)
		if reason == "" {
			selected = append(selected, d)
			continue
		}
		if reason == "no name" {
			ds.reporter.Emit(jobevent.Error, "factum device id=%d has no name, ignored", d.NetboxID)
		}
		entry := skipped[reason]
		entry.n++
		if entry.example == "" && d.Name != "" {
			entry.example = d.Name
		}
		skipped[reason] = entry
	}
	return selected, skipped
}

type skipCount struct {
	n       int
	example string
}

func formatSkipCounts(skipped map[string]skipCount) string {
	reasons := make([]string, 0, len(skipped))
	for reason := range skipped {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	parts := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		entry := skipped[reason]
		part := fmt.Sprintf("%d %s", entry.n, reason)
		if entry.example != "" {
			part += " (e.g. " + entry.example + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// rejectReason reports why d is not synced. Empty means sync it.
func (ds *DeviceSync) rejectReason(d *models.Device) string {
	if d.Name == "" {
		return "no name"
	}
	if ds.opts.Name != "" && d.Name != ds.opts.Name {
		return "name filter"
	}
	if contains(ds.cfg.DeviceIgnore, d.Name) {
		return "ignore list"
	}
	// NetBox stores the status slug (active, decommissioning). The admin
	// field is labeled with the display form (Active, Decommissioning).
	if len(ds.cfg.DeviceStates) > 0 && !containsFold(ds.cfg.DeviceStates, d.Status) {
		return fmt.Sprintf("status %q", d.Status)
	}
	if ds.opts.Platform != "" && !strings.EqualFold(d.Platform, ds.opts.Platform) {
		return fmt.Sprintf("platform filter %q", d.Platform)
	}
	if _, ok := drivers.SupportedPlatforms[strings.ToLower(d.Platform)]; !ok {
		if strings.TrimSpace(d.Platform) == "" {
			return "no platform"
		}
		return fmt.Sprintf("platform %q", d.Platform)
	}
	return ""
}

// connectDevices connects to every device in devices concurrently, up to
// workerLimit at a time, and sets ds.pairs to the ones that succeeded. Each
// device's own SSH/NETCONF round trip dominates connectDevice's cost, so
// this is the same I/O-bound fan-out as forEachPair - see workerLimit.
// Results are collected into a devices-length slice indexed by position
// rather than appended by whichever goroutine finishes first, so ds.pairs
// ends up in devices' order regardless of which connection was slowest;
// that's not load-bearing for correctness (every later phase fans back out
// over all pairs anyway) but keeps log/output order stable across runs.
func (ds *DeviceSync) connectDevices(devices []*models.Device) {
	results := make([]*devicePair, len(devices))
	var g errgroup.Group
	g.SetLimit(ds.workerLimit())
	for i, d := range devices {
		g.Go(func() error {
			results[i] = ds.connectDevice(d)
			return nil
		})
	}
	g.Wait() //nolint:errcheck // connectDevice never returns an error

	for _, pair := range results {
		if pair != nil {
			ds.pairs = append(ds.pairs, *pair)
		}
	}
}

// connectDevice connects to nbDevice over its platform's driver and parses
// its running config, returning the resulting pair or nil if either step
// failed - errors (auth failure, connect failure, unknown platform, or the
// device vanishing from factum between the shallow list and here) are
// reported and the device is skipped. nbDevice as passed in is the shallow
// (no interfaces/addresses) copy from devicesToSync; connectDevice re-fetches
// the full snapshot from factum before using it, since that's the one place
// in the run a full per-device fetch happens (see ds.factumDevice).
func (ds *DeviceSync) connectDevice(nbDevice *models.Device) *devicePair {
	slog.Debug("connect", "device", nbDevice.Name)
	full, err := ds.factumDevice(nbDevice.Name)
	if err != nil {
		ds.reporter.Emit(jobevent.Error, "%s: fetch from factum: %v", nbDevice.Name, err)
		return nil
	}
	auth, ok := ds.cfg.Auth[full.Name]
	if !ok {
		auth = ds.cfg.Auth["default"]
	}
	platform := strings.ToLower(full.Platform)
	driver, err := drivers.NewDriver(drivers.WithActor(drivers.DriverParam{
		Name:            drivers.DeviceFQDN(full.Name, ds.cfg.DefaultDomain),
		Port:            drivers.NetconfDialPort(platform, full.NetconfPort),
		Platform:        platform,
		Username:        auth.Username,
		Password:        auth.Password,
		SNMPCommunities: snmpCommunities(auth),
	}, "device-sync"))
	if err != nil {
		ds.reporter.Emit(jobevent.Error, "%s: unknown platform %s: %v", full.Name, full.Platform, err)
		return nil
	}
	config, err := driver.GetDeviceConfig()
	if err != nil {
		ds.reporter.Emit(jobevent.Error, "%s: connect/get config: %v", full.Name, err)
		return nil
	}
	if _, ok := driver.(drivers.ExternalInventory); ok {
		ds.reporter.Emit(jobevent.Info, "%s: inventory is managed elsewhere; syncing LLDP cables only", full.Name)
	}
	return &devicePair{nbDevice: full, config: config, driver: driver}
}

// externalInventory reports that another system owns this device's
// interfaces, addresses, and services. LLDP cabling still runs.
func externalInventory(driver drivers.DriverClient) bool {
	if driver == nil {
		return false
	}
	_, ok := driver.(drivers.ExternalInventory)
	return ok
}

// snmpCommunities is the SNMPv2c community LLDP-MIB neighbor reads use.
// One credential row carries one community. Blank means no read.
func snmpCommunities(auth util.ConfigDeviceSyncAuth) []string {
	c := strings.TrimSpace(auth.SNMPCommunity)
	if c == "" {
		return nil
	}
	return []string{c}
}

// ----- Interfaces -----

// syncInterfaceNames gives a NetBox interface the device's spelling when
// the two names are the same interface. Comparison expands a short token
// first (gi5 -> GigabitEthernet5 on IOS, gi5 -> gigabitethernet5 on Cisco
// SMB) and then compares lowercase. Vlan777 and vlan777 match; the NetBox
// name is patched to whichever casing the device uses. A second NetBox
// row that already has the device's exact name is left for interfacesDelete.
func (ds *DeviceSync) syncInterfaceNames(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	platform := pair.nbDevice.Platform
	devByKey := deviceInterfacesByKey(platform, pair.config)
	grouped := map[string][]int{}
	for i := range pair.nbDevice.Interfaces {
		key := interfaceMatchKey(platform, pair.nbDevice.Interfaces[i].Name)
		if key == "" {
			continue
		}
		grouped[key] = append(grouped[key], i)
	}
	for key, idxs := range grouped {
		dev := devByKey[key]
		if dev == nil || dev.Name == "" {
			continue
		}
		pick := -1
		for _, i := range idxs {
			name := pair.nbDevice.Interfaces[i].Name
			if name == dev.Name {
				pick = -1
				break
			}
			if pick < 0 || strings.EqualFold(name, dev.Name) {
				pick = i
			}
		}
		if pick < 0 {
			continue
		}
		nbIface := &pair.nbDevice.Interfaces[pick]
		if err := ds.nb.UpdateInterface(pair.nbDevice, nbIface, map[string]any{"name": dev.Name}); err != nil {
			continue
		}
		nbIface.Name = dev.Name
	}
}

// interfacesDelete removes Netbox interfaces that don't exist in the
// device's parsed config, except ones defined by the device type's
// template: an interface that is part of the device type's template is
// left alone. interfacesCreate adds any template port that is still
// missing. A NetBox interface whose name matches
// a device interface after short-name expansion and a lowercase compare is
// kept, so a rename that did not land is not deleted and recreated. A
// second NetBox row for an interface that already has the device's exact
// name is still deleted.
func (ds *DeviceSync) interfacesDelete(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	platform := pair.nbDevice.Platform
	devByKey := deviceInterfacesByKey(platform, pair.config)
	exactNB := map[string]bool{}
	for _, nbIface := range pair.nbDevice.Interfaces {
		exactNB[nbIface.Name] = true
	}
	var toDelete []string
	for _, nbIface := range pair.nbDevice.Interfaces {
		key := interfaceMatchKey(platform, nbIface.Name)
		if dev := devByKey[key]; dev != nil {
			if nbIface.Name == dev.Name || !exactNB[dev.Name] {
				continue
			}
		}
		toDelete = append(toDelete, nbIface.Name)
	}
	sort.Strings(toDelete)
	if len(toDelete) == 0 {
		return
	}

	templateTypes, err := ds.nb.TemplateInterfaceTypes(pair.nbDevice.Manufacturer, pair.nbDevice.ModelName)
	if err != nil {
		ds.reporter.Emit(jobevent.Warning, "%s: fetch device type interface templates: %v", pair.nbDevice.Name, err)
	}

	deleted := map[string]bool{}
	for _, name := range toDelete {
		if templateDefines(platform, templateTypes, name) {
			continue
		}
		nbIface := findInterfaceByName(platform, pair.nbDevice.Interfaces, name)
		if nbIface == nil {
			continue
		}
		// Deleting the interface deletes its addresses. A primary address
		// has to stay: DNS, monitoring, and management all use it.
		if addr, family := primaryAddressOn(pair.nbDevice, nbIface.Addresses); family != "" {
			ds.reporter.Emit(jobevent.Warning, "%s: refusing to delete interface %s: address %s is the device primary %s",
				pair.nbDevice.Name, name, addr, family)
			continue
		}
		if !ds.confirmDelete("interface", pair.nbDevice.Name, name, "") {
			continue
		}
		if err := ds.nb.DeleteInterface(pair.nbDevice, nbIface); err == nil {
			deleted[name] = true
		}
	}
	if len(deleted) > 0 {
		kept := pair.nbDevice.Interfaces[:0]
		for _, iface := range pair.nbDevice.Interfaces {
			if !deleted[iface.Name] {
				kept = append(kept, iface)
			}
		}
		pair.nbDevice.Interfaces = kept
	}
}

// interfacesCreate creates Netbox interfaces that exist in the device's
// parsed config but not yet in Netbox, then any device-type template port
// that is still missing. A template port the config already names is
// created once, from the config. When an interface being created is
// defined by the device type's template, the template's own type
// (admin/vendor-curated per-port data) is used instead of the driver's
// guessed one - see NetboxMgr.TemplateInterfaceTypes.
func (ds *DeviceSync) interfacesCreate(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	platform := pair.nbDevice.Platform
	nbKeys := map[string]bool{}
	for _, iface := range pair.nbDevice.Interfaces {
		if key := interfaceMatchKey(platform, iface.Name); key != "" {
			nbKeys[key] = true
		}
	}
	var toCreate []string
	for _, iface := range deviceInterfacesByKey(platform, pair.config) {
		if nbKeys[interfaceMatchKey(platform, iface.Name)] {
			continue
		}
		toCreate = append(toCreate, iface.Name)
	}
	sort.Slice(toCreate, func(i, j int) bool {
		ri := interfaceCreateRank(pair.config.InterfacesByName[toCreate[i]])
		rj := interfaceCreateRank(pair.config.InterfacesByName[toCreate[j]])
		if ri != rj {
			return ri < rj
		}
		return toCreate[i] < toCreate[j]
	})

	templates, err := ds.nb.TemplateInterfaces(pair.nbDevice.Manufacturer, pair.nbDevice.ModelName)
	if err != nil {
		ds.reporter.Emit(jobevent.Warning, "%s: fetch device type interface templates: %v", pair.nbDevice.Name, err)
	}
	templateTypes := make(map[string]string, len(templates))
	for _, tmpl := range templates {
		templateTypes[tmpl.Name] = tmpl.Type
	}

	for _, name := range toCreate {
		iface := pair.config.InterfacesByName[name]
		if iface == nil {
			continue
		}
		if iface.VRF != "" {
			if err := ds.ensureVRF(pair.nbDevice.Name, iface.VRF, pair.config); err != nil {
				copied := *iface
				copied.VRF = ""
				iface = &copied
			}
		}
		if templateType, ok := templateTypeFor(platform, templateTypes, name); ok && templateType != iface.Type {
			ifaceCopy := *iface
			ifaceCopy.Type = templateType
			iface = &ifaceCopy
		}
		ds.recordCreatedInterface(pair, platform, iface, nbKeys, ds.templateAlarmTimeperiod(pair, name))
	}

	// Template ports the live config does not mention still belong on the
	// device. interfacesDelete leaves the ones NetBox already has; this
	// creates the ones it does not. A name that matches a config interface
	// (including a short token such as gi0/1) was handled above.
	var missing []netboxtool.NetboxInterfaceTemplate
	seen := map[string]bool{}
	for _, tmpl := range templates {
		name := strings.TrimSpace(tmpl.Name)
		key := interfaceMatchKey(platform, name)
		if key == "" || nbKeys[key] || seen[key] {
			continue
		}
		seen[key] = true
		missing = append(missing, tmpl)
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i].Name < missing[j].Name })
	for _, tmpl := range missing {
		typ := strings.TrimSpace(tmpl.Type)
		if typ == "" {
			typ = "other"
		}
		name := strings.TrimSpace(tmpl.Name)
		ds.recordCreatedInterface(pair, platform, &drivers.Interface{
			Name:        name,
			Type:        typ,
			Description: tmpl.Description,
		}, nbKeys, ds.templateAlarmTimeperiod(pair, name))
	}
}

// recordCreatedInterface writes iface to NetBox and appends the new row to
// the in-memory device so later phases (addresses, template ports) can see
// it without a refetch. nbKeys records the match key so a template port
// that is the same interface is not created again.
func (ds *DeviceSync) recordCreatedInterface(pair *devicePair, platform string, iface *drivers.Interface, nbKeys map[string]bool, sla string) {
	if iface == nil {
		return
	}
	created, err := ds.nb.CreateInterface(pair.nbDevice, iface)
	if err != nil || created == nil {
		return
	}
	if key := interfaceMatchKey(platform, created.Name); key != "" {
		nbKeys[key] = true
	}
	sla = strings.TrimSpace(sla)
	if sla != "" {
		// A failed SLA write leaves the interface in place. NetBox rejects
		// the field until alarm_timeperiod is also assigned to
		// dcim.interface (factum2-netbox check does that).
		_ = ds.nb.UpdateInterface(pair.nbDevice, &models.Interface{NetboxID: created.ID, Name: created.Name}, map[string]any{
			"custom_fields": map[string]any{"alarm_timeperiod": sla},
		})
	}
	// Recorded in-memory (rather than re-fetched) so addressesCreate,
	// which runs right after this phase, can find this interface - see
	// "Replacing RefreshDevice" in the device-sync plan. Bridge and
	// LAG ids are filled when the target was created earlier in this
	// loop (bridges and LAGs sort first) so the value sync below does
	// not write the same membership again.
	row := models.Interface{
		DeviceID:          pair.nbDevice.ID,
		NetboxID:          created.ID,
		Name:              created.Name,
		Description:       iface.Description,
		VRF:               iface.VRF,
		Type:              iface.Type,
		CfAlarmTimeperiod: sla,
	}
	if id, ok := resolveParentID(platform, pair.nbDevice.Interfaces, iface.Parent); ok {
		row.ParentID = id
	}
	if iface.BridgeKnown {
		if id, ok := resolveParentID(platform, pair.nbDevice.Interfaces, iface.Bridge); ok {
			row.BridgeID = id
		}
	}
	if iface.LagKnown {
		if id, ok := resolveParentID(platform, pair.nbDevice.Interfaces, iface.Lag); ok {
			row.LagID = id
		}
	}
	pair.nbDevice.Interfaces = append(pair.nbDevice.Interfaces, row)
}

// interfaceCreateRank creates bridges before LAGs before everything else,
// so a bond enslaved to a bridge and a port enslaved to either can name
// them on the create. Everything else stays in name order.
func interfaceCreateRank(iface *drivers.Interface) int {
	if iface == nil {
		return 2
	}
	switch iface.Type {
	case "bridge":
		return 0
	case "lag":
		return 1
	default:
		return 2
	}
}

// syncInterfaceValues updates description/vrf/type/label/parent on existing
// interfaces. A device VRF is written onto the Netbox interface whenever
// it differs, including when Netbox has none yet: the interface object
// stays, so cables and addresses on it are not removed and re-added. An
// empty device VRF is not pushed: several parsers leave VRF blank when
// they have no opinion, and that must not clear a VRF an operator set in
// Netbox. Type is compared against the device type's own template (not
// the driver's guessed type; syncInterfaceValues only runs against
// interfaces that already exist in Netbox, so whatever created them,
// admin-curated template data is the more trustworthy source of truth)
// and corrected when it differs. Label/Parent are only ever pushed when
// the driver has an opinion (deviceIface.Label/Parent set) and never
// cleared from empty, since most interfaces (anything but an SR OS SAP,
// see srosAddSapInterface) have no opinion on either and Netbox may
// carry admin-set values there. Bridge and Lag are written when the
// driver sets BridgeKnown or LagKnown, and an empty name then clears
// the NetBox membership.
func (ds *DeviceSync) syncInterfaceValues(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	templateTypes, err := ds.nb.TemplateInterfaceTypes(pair.nbDevice.Manufacturer, pair.nbDevice.ModelName)
	if err != nil {
		ds.reporter.Emit(jobevent.Warning, "%s: fetch device type interface templates: %v", pair.nbDevice.Name, err)
	}

	for i := range pair.nbDevice.Interfaces {
		nbIface := &pair.nbDevice.Interfaces[i]
		deviceIface := pair.deviceInterface(nbIface.Name)
		if deviceIface == nil {
			continue
		}
		changes := map[string]any{}
		if nbIface.Description != deviceIface.Description {
			changes["description"] = deviceIface.Description
		}
		if deviceIface.VRF != "" && nbIface.VRF != deviceIface.VRF {
			if err := ds.ensureVRF(pair.nbDevice.Name, deviceIface.VRF, pair.config); err == nil {
				changes["vrf"] = map[string]string{"name": deviceIface.VRF}
			}
		}
		if templateType, ok := templateTypeFor(pair.nbDevice.Platform, templateTypes, nbIface.Name); ok && templateType != nbIface.Type {
			changes["type"] = templateType
		}
		if deviceIface.Label != "" && nbIface.Label != deviceIface.Label {
			changes["label"] = deviceIface.Label
		}
		if deviceIface.Parent != "" {
			if id, ok := resolveParentID(pair.nbDevice.Platform, pair.nbDevice.Interfaces, deviceIface.Parent); ok {
				if nbIface.ParentID != id {
					changes["parent"] = id
				}
			} else {
				ds.reporter.Emit(jobevent.Warning, "%s: interface %s: parent %s not found in netbox, skipping parent sync", pair.nbDevice.Name, nbIface.Name, deviceIface.Parent)
			}
		}
		ds.applyMembership(pair, nbIface, changes, "bridge", deviceIface.BridgeKnown, deviceIface.Bridge, nbIface.BridgeID)
		ds.applyMembership(pair, nbIface, changes, "lag", deviceIface.LagKnown, deviceIface.Lag, nbIface.LagID)
		if len(changes) > 0 {
			ds.nb.UpdateInterface(pair.nbDevice, nbIface, changes)
		}
	}
}

// ----- Addresses -----

// normalizeVRF returns "" if vrf is in vrfInGlobal (addresses in those VRFs
// are allocated in the global table to avoid duplicates - see the
// vrf_in_global config comment), otherwise vrf unchanged.
func normalizeVRF(vrf string, vrfInGlobal []string) string {
	if contains(vrfInGlobal, vrf) {
		return ""
	}
	return vrf
}

// addressMatch reports whether two addresses (one from Netbox, one parsed
// from the device) represent the same address+VRF.
func addressMatch(nbAddr netip.Prefix, nbVRF string, devAddr netip.Prefix, devVRF string, vrfInGlobal []string) bool {
	if nbAddr != devAddr {
		return false
	}
	return normalizeVRF(nbVRF, vrfInGlobal) == normalizeVRF(devVRF, vrfInGlobal)
}

// matchDeviceAddress returns the index of a device address with the same
// prefix as nbPrefix. exact requires the VRFs to match too (after
// vrf_in_global normalization). Indexes in claimed are skipped.
func matchDeviceAddress(nbPrefix netip.Prefix, nbVRF string, devAddrs []drivers.InterfaceAddress, vrfInGlobal []string, claimed map[int]bool, exact bool) (int, bool) {
	for i, devAddr := range devAddrs {
		if claimed[i] || devAddr.Address != nbPrefix {
			continue
		}
		if exact && normalizeVRF(nbVRF, vrfInGlobal) != normalizeVRF(devAddr.VRF, vrfInGlobal) {
			continue
		}
		return i, true
	}
	return 0, false
}

// ensureVRF finds or creates vrfName in Netbox so a later interface or
// address write can refer to it by name. RD and description come from the
// parsed VRF when the device has one. vrf_in_global does not apply here:
// that list only decides whether an address is stored in the global table.
func (ds *DeviceSync) ensureVRF(deviceName, vrfName string, dc *drivers.DeviceConfig) error {
	if vrfName == "" {
		return nil
	}
	var rd, desc string
	if dc != nil {
		if v := dc.VRFs[vrfName]; v != nil {
			rd, desc = v.RD, v.Description
		}
	}
	_, err := ds.nb.EnsureVRF(deviceName, vrfName, rd, desc)
	return err
}

// retargetAddressVRF PATCHes nbAddr onto the VRF the device has for the
// same prefix. The Netbox address id is unchanged, so a primary_ip4 /
// primary_ip6 that points at it stays put. A failed update leaves the
// address in place.
func (ds *DeviceSync) retargetAddressVRF(pair *devicePair, nbIface *models.Interface, nbAddr *models.Address, devAddr drivers.InterfaceAddress) {
	want := normalizeVRF(devAddr.VRF, ds.cfg.VRFInGlobal)
	var payload any
	if want != "" {
		if err := ds.ensureVRF(pair.nbDevice.Name, want, pair.config); err != nil {
			return
		}
		payload = map[string]string{"name": want}
	}
	if err := ds.nb.UpdateAddress(pair.nbDevice, nbIface, nbAddr, map[string]any{"vrf": payload}); err != nil {
		return
	}
	nbAddr.VRF = want
}

// addressesDelete removes Netbox addresses that don't exist on the
// device. The same prefix in a different VRF is not a removal: the
// existing address is patched onto the device VRF. Deleting it and
// creating a new one would allocate a new Netbox IP id, and the device's
// primary_ip4/primary_ip6 (the "primary IP for the device" flag) points
// at that id, and losing it drops the management address that LibreNMS,
// Icinga, and the other dests key off.
//
// An address that already is primary_ip4 or primary_ip6 is never
// deleted, including in an unattended run. The device no longer has it
// in its config, but removing the NetBox row drops DNS and management
// access. The operator has to clear or move the primary first.
func (ds *DeviceSync) addressesDelete(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	for i := range pair.nbDevice.Interfaces {
		nbIface := &pair.nbDevice.Interfaces[i]
		deviceIface := pair.deviceInterface(nbIface.Name)
		deletedIDs := map[uint]bool{}
		// dev index claimed by a Netbox address that already matches
		// prefix+VRF, so a second Netbox row for the same prefix is not
		// retargeted onto it and is deleted instead. exact is the Netbox
		// address indexes that won that claim.
		claimed := map[int]bool{}
		exact := map[int]bool{}
		if deviceIface != nil {
			for j := range nbIface.Addresses {
				nbAddr := &nbIface.Addresses[j]
				nbPrefix, err := netip.ParsePrefix(nbAddr.Address)
				if err != nil {
					continue
				}
				if idx, ok := matchDeviceAddress(nbPrefix, nbAddr.VRF, deviceIface.IPAddresses, ds.cfg.VRFInGlobal, claimed, true); ok {
					claimed[idx] = true
					exact[j] = true
				}
			}
		}
		for j := range nbIface.Addresses {
			nbAddr := &nbIface.Addresses[j]
			if exact[j] {
				continue
			}
			nbPrefix, err := netip.ParsePrefix(nbAddr.Address)
			if err != nil {
				continue
			}
			if deviceIface != nil {
				if idx, ok := matchDeviceAddress(nbPrefix, nbAddr.VRF, deviceIface.IPAddresses, ds.cfg.VRFInGlobal, claimed, false); ok {
					claimed[idx] = true
					ds.retargetAddressVRF(pair, nbIface, nbAddr, deviceIface.IPAddresses[idx])
					continue
				}
			}
			if family := primaryAddressFamily(pair.nbDevice, nbAddr); family != "" {
				ds.reporter.Emit(jobevent.Warning, "%s: interface %s: refusing to delete address %s: it is the device primary %s",
					pair.nbDevice.Name, nbIface.Name, nbAddr.Address, family)
				continue
			}
			ds.reportAddressDeleteReason(pair.nbDevice.Name, nbIface, nbAddr, deviceIface)
			if !ds.confirmDelete("address", pair.nbDevice.Name, nbAddr.Address, "interface "+nbIface.Name) {
				continue
			}
			if err := ds.nb.DeleteAddress(pair.nbDevice, nbIface, nbAddr); err == nil {
				deletedIDs[nbAddr.NetboxID] = true
			}
		}
		if len(deletedIDs) > 0 {
			kept := nbIface.Addresses[:0]
			for _, addr := range nbIface.Addresses {
				if !deletedIDs[addr.NetboxID] {
					kept = append(kept, addr)
				}
			}
			nbIface.Addresses = kept
		}
	}
}

// primaryAddressFamily reports "IPv4" or "IPv6" when addr is that
// device's primary address, or "" when it is not. PrimaryIPv4ID and
// PrimaryIPv6ID are whichever id last wrote them: the NetBox ipam id
// (netbox sync) or the Factum address row id (DCIM). When the id is 0,
// the denormalized address string is the only reference. A non-zero id
// that matches neither addr.ID nor addr.NetboxID is not this row, even
// when the address text is the same — a second NetBox row for the same
// prefix can still be removed.
func primaryAddressFamily(device *models.Device, addr *models.Address) string {
	if device == nil || addr == nil {
		return ""
	}
	v4, parsed := addressIsIPv4(addr.Address)
	if !parsed || v4 {
		if primaryRefersTo(device.PrimaryIPv4ID, device.PrimaryIPv4, addr) {
			return "IPv4"
		}
	}
	if !parsed || !v4 {
		if primaryRefersTo(device.PrimaryIPv6ID, device.PrimaryIPv6, addr) {
			return "IPv6"
		}
	}
	return ""
}

func addressIsIPv4(address string) (v4 bool, ok bool) {
	pfx, err := netip.ParsePrefix(address)
	if err != nil {
		return false, false
	}
	return pfx.Addr().Is4(), true
}

func primaryRefersTo(id uint, text string, addr *models.Address) bool {
	if id != 0 {
		if addr.ID != 0 && id == addr.ID {
			return true
		}
		if addr.NetboxID != 0 && id == addr.NetboxID {
			return true
		}
		return false
	}
	return text != "" && text == addr.Address
}

// primaryAddressOn returns the first address in addrs that is the
// device's primary, and which family it is.
func primaryAddressOn(device *models.Device, addrs []models.Address) (string, string) {
	for i := range addrs {
		if family := primaryAddressFamily(device, &addrs[i]); family != "" {
			return addrs[i].Address, family
		}
	}
	return "", ""
}

// reportAddressDeleteReason explains, before addressesDelete removes it, why
// nbAddr (on nbIface) didn't match any prefix still configured on the
// device. deviceIface is nil when the interface itself is gone from the
// device's config. A same-prefix VRF change is not reported here; that
// address is patched in place by retargetAddressVRF.
func (ds *DeviceSync) reportAddressDeleteReason(deviceName string, nbIface *models.Interface, nbAddr *models.Address, deviceIface *drivers.Interface) {
	nbVRF := nbAddr.VRF
	if nbVRF == "" {
		nbVRF = "-"
	}
	if deviceIface == nil {
		ds.reporter.Emit(jobevent.Info, "%s: interface %s: no longer exists in the device's config, deleting netbox address %s (vrf=%s)",
			deviceName, nbIface.Name, nbAddr.Address, nbVRF)
		return
	}
	if len(deviceIface.IPAddresses) == 0 {
		ds.reporter.Emit(jobevent.Info, "%s: interface %s: device has no addresses configured, deleting netbox address %s (vrf=%s)",
			deviceName, nbIface.Name, nbAddr.Address, nbVRF)
		return
	}
	have := make([]string, 0, len(deviceIface.IPAddresses))
	for _, devAddr := range deviceIface.IPAddresses {
		vrf := devAddr.VRF
		if vrf == "" {
			vrf = "-"
		}
		have = append(have, fmt.Sprintf("%s (vrf=%s)", devAddr.Address, vrf))
	}
	ds.reporter.Emit(jobevent.Info, "%s: interface %s: netbox address %s (vrf=%s) not found among device's addresses [%s], deleting",
		deviceName, nbIface.Name, nbAddr.Address, nbVRF, strings.Join(have, ", "))
}

// addressesCreate creates Netbox addresses that exist on the device but not
// yet in Netbox
func (ds *DeviceSync) addressesCreate(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	for _, deviceIface := range pair.config.Interfaces {
		nbIface := findInterfaceByName(pair.nbDevice.Platform, pair.nbDevice.Interfaces, deviceIface.Name)
		if nbIface == nil {
			ds.reporter.Emit(jobevent.Error, "%s: netbox interface %s not found for address sync", pair.nbDevice.Name, deviceIface.Name)
			continue
		}
		for _, devAddr := range deviceIface.IPAddresses {
			found := false
			for _, nbAddr := range nbIface.Addresses {
				nbPrefix, err := netip.ParsePrefix(nbAddr.Address)
				if err != nil {
					continue
				}
				if addressMatch(nbPrefix, nbAddr.VRF, devAddr.Address, devAddr.VRF, ds.cfg.VRFInGlobal) {
					found = true
					break
				}
			}
			if found {
				continue
			}
			extra := map[string]any{}
			var role, vrf string
			if strings.Contains(strings.ToLower(nbIface.Description), "anycast") {
				extra["role"] = "anycast"
				role = "anycast"
			}
			if devAddr.VRF != "" && !contains(ds.cfg.VRFInGlobal, devAddr.VRF) {
				if err := ds.ensureVRF(pair.nbDevice.Name, devAddr.VRF, pair.config); err != nil {
					continue
				}
				extra["vrf"] = map[string]string{"name": devAddr.VRF}
				vrf = devAddr.VRF
			}
			created, err := ds.nb.CreateAddress(pair.nbDevice, nbIface, devAddr.Address.String(), extra)
			if err != nil {
				continue
			}
			// Recorded in-memory - see interfacesCreate's comment.
			nbIface.Addresses = append(nbIface.Addresses, models.Address{
				InterfaceID: nbIface.ID,
				NetboxID:    created.NetboxID,
				Address:     devAddr.Address.String(),
				VRF:         vrf,
				Role:        role,
			})
		}
	}
}

// addressesUpdate toggles an address's "anycast" role based on whether its
// interface's description mentions "anycast". nbAddr is a pointer into
// pair.nbDevice, so setting nbAddr.Role after a successful update keeps
// pair.nbDevice consistent with Netbox for any later phase - no re-fetch
// needed.
func (ds *DeviceSync) addressesUpdate(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	for i := range pair.nbDevice.Interfaces {
		nbIface := &pair.nbDevice.Interfaces[i]
		anycast := strings.Contains(strings.ToLower(nbIface.Description), "anycast")
		for j := range nbIface.Addresses {
			nbAddr := &nbIface.Addresses[j]
			isAnycast := strings.EqualFold(nbAddr.Role, "anycast")
			switch {
			case isAnycast && !anycast:
				if err := ds.nb.UpdateAddress(pair.nbDevice, nbIface, nbAddr, map[string]any{"role": nil}); err == nil {
					nbAddr.Role = ""
				}
			case !isAnycast && nbAddr.Role == "" && anycast:
				if err := ds.nb.UpdateAddress(pair.nbDevice, nbIface, nbAddr, map[string]any{"role": "anycast"}); err == nil {
					nbAddr.Role = "anycast"
				}
			}
		}
	}
}

// ----- Connections (LLDP-based cables) -----

// syncConnections uses LLDP to find connected devices and syncs Netbox
// cables to match.
func (ds *DeviceSync) syncConnections(pair *devicePair) {
	neighbors, err := pair.driver.GetNeighbors()
	if err != nil {
		ds.reporter.Emit(jobevent.Warning, "%s: get neighbors: %v", pair.nbDevice.Name, err)
		return
	}
	for _, n := range neighbors {
		remoteName := strings.ToLower(n.RemoteName)
		if remoteName == "" {
			ds.reporter.Emit(jobevent.Warning, "%s: interface %s: LLDP remote device did not return any name", pair.nbDevice.Name, n.LocalInterface)
			continue
		}
		if i := strings.Index(remoteName, "."); i >= 0 {
			remoteName = remoteName[:i] // FQDN -> hostname
		}

		remoteDevice, err := ds.factumDevice(remoteName)
		if err != nil {
			continue // unknown remote device, ignore
		}

		localIf := findInterfaceByName(pair.nbDevice.Platform, pair.nbDevice.Interfaces, n.LocalInterface)
		remoteInterface := drivers.ExpandInterfaceName(remoteDevice.Platform, n.RemoteInterface)
		remoteIf := findInterfaceByName(remoteDevice.Platform, remoteDevice.Interfaces, remoteInterface)
		if localIf != nil && remoteIf != nil && ds.shouldSkipLLDPCabling(pair.nbDevice, remoteDevice, localIf, remoteIf) {
			ds.reporter.Emit(jobevent.Info, "%s: interface %s: LLDP neighbor ignored: optical/fiber handoff", pair.nbDevice.Name, n.LocalInterface)
			continue
		}
		if !models.IsOpticalKind(pair.nbDevice.OpticalKind) && !models.IsOpticalKind(remoteDevice.OpticalKind) {
			ds.rememberLLDPCable(pair.nbDevice.ID, n.LocalInterface, remoteDevice.ID, remoteInterface)
		}
		if localIf == nil {
			if ds.nb != nil {
				ds.reporter.Emit(jobevent.Warning, "%s: LLDP local interface %s does not exist in netbox", pair.nbDevice.Name, n.LocalInterface)
			}
			continue
		}
		if remoteIf == nil {
			if ds.nb != nil {
				ds.reporter.Emit(jobevent.Warning, "%s: interface %s: LLDP remote device %s interface %s does not exist in netbox", pair.nbDevice.Name, n.LocalInterface, n.RemoteName, remoteInterface)
			}
			continue
		}
		if ds.nb != nil {
			ds.syncConnection(pair.nbDevice, remoteDevice, localIf, remoteIf)
		}
	}
}

// syncConnection ensures localIf and remoteIf are connected by exactly one
// cable, creating one if neither side has one, deleting a stale duplicate
// if both sides disagree, and repairing whichever termination is wrong
// otherwise.
func (ds *DeviceSync) syncConnection(device, remoteDevice *models.Device, localIf, remoteIf *models.Interface) {
	ds.connMu.Lock()
	defer ds.connMu.Unlock()

	if ds.shouldSkipLLDPCabling(device, remoteDevice, localIf, remoteIf) {
		ds.reporter.Emit(jobevent.Info, "%s: interface %s: LLDP neighbor ignored: optical/fiber handoff", device.Name, localIf.Name)
		return
	}

	// Factum's interface cable_id lags NetBox: a cable delete does not
	// change-log the interface, so the next run can still name a cable
	// that this process (or an operator) already removed. A 404 is that
	// stale id, not a failed sync.
	localID := localIf.CableID
	localCable, err := ds.readCable(localID)
	if err != nil {
		ds.reporter.Emit(jobevent.Error, "%s: interface %s: read connection %d to %s %s: %v", device.Name, localIf.Name, localID, remoteDevice.Name, remoteIf.Name, err)
		return
	}
	if localID != 0 && localCable == nil {
		ds.reporter.Emit(jobevent.Info, "%s: interface %s: connection %d is no longer in netbox", device.Name, localIf.Name, localID)
		localIf.CableID = 0
	}
	remoteID := remoteIf.CableID
	remoteCable, err := ds.readCable(remoteID)
	if err != nil {
		ds.reporter.Emit(jobevent.Error, "%s: interface %s: read connection %d on %s %s: %v", device.Name, localIf.Name, remoteID, remoteDevice.Name, remoteIf.Name, err)
		return
	}
	if remoteID != 0 && remoteCable == nil {
		ds.reporter.Emit(jobevent.Info, "%s: interface %s: connection %d on %s %s is no longer in netbox", device.Name, localIf.Name, remoteID, remoteDevice.Name, remoteIf.Name)
		remoteIf.CableID = 0
	}

	// Keep the local port's cable when both sides have one. The remote
	// port's cable is the one that gets dropped if the two disagree.
	cable := localCable
	if cable == nil {
		cable = remoteCable
	}

	if cable != nil && !netbox.IsLLDPCable(cable) {
		// Manual / optical plant cable — never retarget or delete.
		if !cableJoins(cable, localIf.NetboxID, remoteIf.NetboxID) {
			ds.reporter.Emit(jobevent.Warning, "%s: interface %s: LLDP says %s %s but a manual cable already exists — leaving it",
				device.Name, localIf.Name, remoteDevice.Name, remoteIf.Name)
		}
		return
	}

	other := remoteCable
	if cable == remoteCable {
		other = localCable
	}
	if cable != nil && other != nil && other.NetboxID != cable.NetboxID && netbox.IsLLDPCable(other) {
		if err := ds.nb.DeleteCable(device, remoteDevice, localIf, remoteIf, other); err == nil {
			if ferr := ds.factum.ForgetNetboxCable(other.NetboxID); ferr != nil {
				ds.reporter.Emit(jobevent.Warning, "%s: interface %s: connection %d removed in netbox but not in factum: %v", device.Name, localIf.Name, other.NetboxID, ferr)
			}
			ds.clearCachedCableID(other.NetboxID)
			localIf.CableID = 0
			remoteIf.CableID = 0
			if localCable != nil && localCable.NetboxID == cable.NetboxID {
				localIf.CableID = cable.NetboxID
			}
			if remoteCable != nil && remoteCable.NetboxID == cable.NetboxID {
				remoteIf.CableID = cable.NetboxID
			}
		}
	}

	if cable == nil {
		if id, err := ds.nb.CreateCable(device, remoteDevice, localIf, remoteIf); err == nil && id != 0 {
			ds.noteCable(id, localIf, remoteIf)
		}
		return
	}

	local, remote := 0, 0
	if cable.AInterface == localIf.NetboxID {
		local = 1
	}
	if cable.AInterface == remoteIf.NetboxID {
		remote = 1
	}
	if cable.BInterface == localIf.NetboxID {
		local = 2
	}
	if cable.BInterface == remoteIf.NetboxID {
		remote = 2
	}

	switch {
	case local != 0 && remote != 0:
		ds.noteCable(cable.NetboxID, localIf, remoteIf)
	case local != 0:
		if ds.nb.SetConnectionTermination(remoteDevice, cable, 3-local, remoteIf) == nil {
			ds.noteCable(cable.NetboxID, localIf, remoteIf)
		}
	case remote != 0:
		if ds.nb.SetConnectionTermination(device, cable, 3-remote, localIf) == nil {
			ds.noteCable(cable.NetboxID, localIf, remoteIf)
		}
	}
}

// readCable loads one NetBox cable. A 404 clears that id on every cached
// interface and returns (nil, nil): the factum snapshot is behind NetBox.
func (ds *DeviceSync) readCable(id uint) (*netboxtool.NBCable, error) {
	if id == 0 {
		return nil, nil
	}
	cable, err := ds.nb.api.GetCable(id)
	if err != nil && strings.Contains(err.Error(), "404 Not Found") {
		ds.clearCachedCableID(id)
		return nil, nil
	}
	return cable, err
}

// clearCachedCableID drops a deleted NetBox cable id from the in-memory
// inventory so a later device in this run does not GET it again.
func (ds *DeviceSync) clearCachedCableID(cableID uint) {
	if cableID == 0 {
		return
	}
	ds.deviceCacheMu.Lock()
	defer ds.deviceCacheMu.Unlock()
	for _, d := range ds.deviceCache {
		for i := range d.Interfaces {
			if d.Interfaces[i].CableID == cableID {
				d.Interfaces[i].CableID = 0
			}
		}
	}
}

// noteCable records that a and b now terminate cableID, and clears that
// id from every other cached interface (the end the cable just left).
func (ds *DeviceSync) noteCable(cableID uint, a, b *models.Interface) {
	if cableID == 0 {
		return
	}
	if a != nil {
		a.CableID = cableID
	}
	if b != nil {
		b.CableID = cableID
	}
	ds.deviceCacheMu.Lock()
	defer ds.deviceCacheMu.Unlock()
	for _, d := range ds.deviceCache {
		for i := range d.Interfaces {
			iface := &d.Interfaces[i]
			if iface.CableID != cableID || sameInterface(iface, a) || sameInterface(iface, b) {
				continue
			}
			iface.CableID = 0
		}
	}
}

func sameInterface(a, b *models.Interface) bool {
	if a == nil || b == nil {
		return false
	}
	if a == b {
		return true
	}
	return a.NetboxID != 0 && a.NetboxID == b.NetboxID
}

func cableJoins(cable *netboxtool.NBCable, a, b uint) bool {
	return (cable.AInterface == a && cable.BInterface == b) ||
		(cable.AInterface == b && cable.BInterface == a)
}

func (ds *DeviceSync) shouldSkipLLDPCabling(localDev, remoteDev *models.Device, localIf, remoteIf *models.Interface) bool {
	if models.IsOpticalKind(localDev.OpticalKind) || models.IsOpticalKind(remoteDev.OpticalKind) {
		return true
	}
	if ds.interfaceHasOpticalPort(localIf.ID) || ds.interfaceHasOpticalPort(remoteIf.ID) {
		return true
	}
	if ds.cabledToOptical(localIf) || ds.cabledToOptical(remoteIf) {
		return true
	}
	return false
}

func (ds *DeviceSync) interfaceHasOpticalPort(interfaceID uint) bool {
	if interfaceID == 0 {
		return false
	}
	// Best-effort: factum snapshot may not include OpticalPort; look at
	// whatever we have loaded. Device-sync talks to Factum over HTTP and
	// only has models.Interface — OpticalPort is not on that struct.
	// Skip-by-port is applied when the factum device payload later grows
	// a Ports map; for now kind + far-end cable are the signals.
	return false
}

func (ds *DeviceSync) cabledToOptical(iface *models.Interface) bool {
	if iface == nil || iface.CableID == 0 {
		return false
	}
	cable, err := ds.nb.api.GetCable(iface.CableID)
	if err != nil || cable == nil {
		return false
	}
	other := cable.AInterface
	if other == iface.NetboxID {
		other = cable.BInterface
	}
	// Resolve the far-end device from the in-memory cache if we can.
	ds.deviceCacheMu.Lock()
	defer ds.deviceCacheMu.Unlock()
	for _, d := range ds.deviceCache {
		if !models.IsOpticalKind(d.OpticalKind) {
			continue
		}
		for _, i := range d.Interfaces {
			if i.NetboxID == other {
				return true
			}
		}
	}
	return false
}

// syncOpticalInventory reads GetOpticalInventory when the driver
// implements OpticalClient, writes optical_role custom fields on the
// NetBox device/interfaces, and PUTs the dump to Factum so OpticalPort /
// OpticalXConnect rows exist for the tracer.
func (ds *DeviceSync) syncOpticalInventory(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	oc, ok := pair.driver.(drivers.OpticalClient)
	if !ok {
		return
	}
	inv, err := oc.GetOpticalInventory()
	if err != nil {
		ds.reporter.Emit(jobevent.Warning, "%s: optical inventory: %v", pair.nbDevice.Name, err)
		return
	}
	apply := inv.ApplyInventory()
	ds.writeOpticalCustomFields(pair, apply)

	res, err := ds.factum.ApplyOpticalInventory(pair.nbDevice.ID, apply)
	if err != nil {
		ds.reporter.Emit(jobevent.Warning, "%s: apply optical inventory: %v", pair.nbDevice.Name, err)
		return
	}
	ds.reporter.Emit(jobevent.Info, "%s: optical inventory kind=%s ports=%d xconnects=%d deleted=%d",
		pair.nbDevice.Name, res.Kind, res.PortsUpserted, res.XConnectsUpserted, res.XConnectsDeleted)
	for _, s := range res.PortsSkipped {
		ds.reporter.Emit(jobevent.Warning, "%s: optical port skipped: %s", pair.nbDevice.Name, s)
	}
	for _, s := range res.XConnectsSkipped {
		ds.reporter.Emit(jobevent.Warning, "%s: optical xconnect skipped: %s", pair.nbDevice.Name, s)
	}
}

func (ds *DeviceSync) writeOpticalCustomFields(pair *devicePair, inv optical.Inventory) {
	if ds.nb == nil {
		return
	}
	if inv.Kind != "" && pair.nbDevice.NetboxID != 0 {
		_ = ds.nb.UpdateDevice(pair.nbDevice, map[string]any{
			"custom_fields": map[string]any{"optical_role": inv.Kind},
		})
	}
	byName := make(map[string]*models.Interface, len(pair.nbDevice.Interfaces))
	for i := range pair.nbDevice.Interfaces {
		iface := &pair.nbDevice.Interfaces[i]
		byName[iface.Name] = iface
		byName[strings.ToLower(iface.Name)] = iface
	}
	for _, p := range inv.Ports {
		if p.Role == "" {
			continue
		}
		iface := byName[p.Name]
		if iface == nil {
			iface = byName[strings.ToLower(p.Name)]
		}
		if iface == nil {
			if n := strings.LastIndex(p.Name, "/"); n >= 0 && n < len(p.Name)-1 {
				suf := p.Name[n+1:]
				var hit *models.Interface
				nHit := 0
				for _, cand := range pair.nbDevice.Interfaces {
					name := cand.Name
					if i := strings.LastIndex(name, "/"); i >= 0 {
						name = name[i+1:]
					}
					if strings.EqualFold(name, suf) {
						c := cand
						hit = &c
						nHit++
					}
				}
				if nHit == 1 {
					iface = hit
				}
			}
		}
		if iface == nil || iface.NetboxID == 0 {
			continue
		}
		_ = ds.nb.UpdateInterface(pair.nbDevice, iface, map[string]any{
			"custom_fields": map[string]any{"optical_role": p.Role},
		})
	}
}

// ----- Vlans -----

// vlanIntsEqual reports whether a and b contain the same VIDs, regardless
// of order - TaggedVLANs isn't guaranteed to come back from Netbox/the
// device parsers in a stable order.
func vlanIntsEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[int]int, len(a))
	for _, v := range a {
		set[v]++
	}
	for _, v := range b {
		set[v]--
	}
	for _, count := range set {
		if count != 0 {
			return false
		}
	}
	return true
}

// syncVlans ensures every VLAN referenced by the device's parsed config -
// both explicit GlobalVLANs entries and any VID an interface merely
// references as its untagged/tagged VLAN without a matching global
// declaration (e.g. VRP's "port trunk allow-pass vlan" can list VIDs never
// defined via a "vlan" block) - exists in the configured global Netbox VLAN
// group (Settings.DeviceSyncVlanGroupName), creating as needed. Existing
// vlans that already have a name are left alone (see NetboxMgr.EnsureVlan).
// A no-op if VLAN sync is disabled or the device has no global VLANs
// (bridge-domain platforms never populate GlobalVLANs - see
// drivers.Interface's doc comment).
func (ds *DeviceSync) syncVlans(pair *devicePair) {
	if ds.cfg.VlanGroupName == "" {
		return
	}
	seen := map[int]bool{}
	ensure := func(vid int, name string) {
		if vid == 0 || seen[vid] {
			return
		}
		seen[vid] = true
		if name == "" {
			// Netbox rejects a blank vlan name; VRP's "vlan batch <id-list>"
			// form declares a vlan by ID alone with no name (see
			// vrpParseGlobalVlans), and a VID only ever seen on a trunk's
			// allowed list has no name at all - fall back to a generated
			// one rather than failing the vlan outright.
			name = fmt.Sprintf("VLAN-%d", vid)
		}
		if _, err := ds.nb.EnsureVlan(vid, name); err != nil {
			ds.reporter.Emit(jobevent.Warning, "%s: sync vlan %d: %v", pair.nbDevice.Name, vid, err)
		}
	}
	for _, vlan := range pair.config.GlobalVLANs {
		ensure(vlan.ID, vlan.Name)
	}
	for _, iface := range pair.config.Interfaces {
		ensure(iface.UntaggedVLAN, "")
		for _, vid := range iface.TaggedVLANs {
			ensure(vid, "")
		}
	}
}

// syncInterfaceVlans pushes each interface's untagged/tagged VLAN
// assignment to Netbox when it differs from what factum last synced from
// Netbox (nbIface.UntaggedVLAN/TaggedVLANs). A no-op if VLAN sync is
// disabled.
func (ds *DeviceSync) syncInterfaceVlans(pair *devicePair) {
	if ds.cfg.VlanGroupName == "" {
		return
	}
	for i := range pair.nbDevice.Interfaces {
		nbIface := &pair.nbDevice.Interfaces[i]
		deviceIface := pair.deviceInterface(nbIface.Name)
		if deviceIface == nil {
			continue
		}

		// A q-in-q interface ("dot1q-tunnel" on VRP/EOS/Cisco SMB, same SwitchportMode
		// value both drivers' generic "port link-type"/"switchport mode"
		// parsing already captures verbatim) carries its outer/S-VLAN tag
		// in Netbox's qinq_svlan field instead of untagged_vlan - the two
		// are mutually exclusive in Netbox, same UntaggedVLAN source value
		// either way (see netboxtool's parseDevices, which merges Netbox's
		// untagged_vlan/qinq_svlan back into one field on read).
		vlanField := "untagged_vlan"
		if deviceIface.SwitchportMode == "dot1q-tunnel" {
			vlanField = "qinq_svlan"
		}

		changes := map[string]any{}
		untaggedChanged := false
		if nbIface.UntaggedVLAN != deviceIface.UntaggedVLAN {
			if deviceIface.UntaggedVLAN == 0 {
				changes[vlanField] = nil
				untaggedChanged = true
			} else if id, ok := ds.nb.VlanNetboxID(deviceIface.UntaggedVLAN); ok {
				changes[vlanField] = id
				untaggedChanged = true
			} else {
				ds.reporter.Emit(jobevent.Warning, "%s: interface %s: vlan %d not synced to netbox, skipping",
					pair.nbDevice.Name, nbIface.Name, deviceIface.UntaggedVLAN)
			}
		}
		// Only send tagged_vlans if every tagged VID resolved to a Netbox
		// ID - a partial list would otherwise silently drop the
		// unresolved VLANs from the interface in Netbox (and, once
		// recorded in-memory below, look "in sync" on every later run).
		taggedChanged := false
		if !vlanIntsEqual(nbIface.TaggedVLANs, deviceIface.TaggedVLANs) {
			ids := make([]uint, 0, len(deviceIface.TaggedVLANs))
			resolved := true
			for _, vid := range deviceIface.TaggedVLANs {
				if id, ok := ds.nb.VlanNetboxID(vid); ok {
					ids = append(ids, id)
				} else {
					resolved = false
					ds.reporter.Emit(jobevent.Warning, "%s: interface %s: tagged vlan %d not synced to netbox, skipping tagged_vlans update",
						pair.nbDevice.Name, nbIface.Name, vid)
				}
			}
			if resolved {
				changes["tagged_vlans"] = ids
				taggedChanged = true
			}
		}
		if !untaggedChanged && !taggedChanged {
			continue
		}
		// Netbox rejects untagged_vlan/tagged_vlans unless the interface's
		// own "mode" is set to a value that supports them ("Interface mode
		// does not support untagged vlan") - mode has no factum-side field
		// to diff against, so it's just resent alongside every vlan change,
		// mapped from the same SwitchportMode driven the vlan values
		// themselves. "" (not a switchport any more) clears it.
		changes["mode"] = models.SwitchportModeToNetboxMode(deviceIface.SwitchportMode)
		if err := ds.nb.UpdateInterface(pair.nbDevice, nbIface, changes); err == nil {
			if untaggedChanged {
				nbIface.UntaggedVLAN = deviceIface.UntaggedVLAN
			}
			if taggedChanged {
				nbIface.TaggedVLANs = deviceIface.TaggedVLANs
			}
		}
	}
}

// ----- Prefixes -----

// syncPrefixes ensures a Netbox prefix exists for every network containing
// an address just synced from this device, skipping host-only prefixes
// (/32, /128). A new IPv4 /29, /30, or /31 is described with the device
// names that hold an address in it.
func (ds *DeviceSync) syncPrefixes(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	seen := map[string]bool{}
	for _, iface := range pair.config.Interfaces {
		for _, addr := range iface.IPAddresses {
			network := addr.Address.Masked()
			bits := network.Bits()
			if (network.Addr().Is4() && bits == 32) || (network.Addr().Is6() && bits == 128) {
				continue
			}
			key := network.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			ds.nb.EnsurePrefix(key, ds.prefixDescription(network))
		}
	}
}

// prefixDescription is the NetBox description for a prefix created from
// network. IPv4 /29, /30, and /31 list the devices that have an address
// in the prefix (live config for this run, Factum for every other device).
// Every other length is left blank.
func (ds *DeviceSync) prefixDescription(network netip.Prefix) string {
	if !linkPrefix(network) {
		return ""
	}
	names := map[string]struct{}{}
	for i := range ds.pairs {
		pair := &ds.pairs[i]
		if pair.nbDevice == nil || pair.nbDevice.Name == "" || pair.config == nil {
			continue
		}
		if configHasPrefix(pair.config, network) {
			names[pair.nbDevice.Name] = struct{}{}
		}
	}
	for name := range ds.factumDevicesInPrefix(network) {
		names[name] = struct{}{}
	}
	if len(names) == 0 {
		return ""
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	return joinWithin(sorted, ", ", netboxPrefixDescriptionMax)
}

// linkPrefix reports an IPv4 prefix whose description should name the
// devices that use it. /31 and /30 are point-to-point; /29 is a small
// shared subnet.
func linkPrefix(network netip.Prefix) bool {
	if !network.Addr().Is4() {
		return false
	}
	switch network.Bits() {
	case 29, 30, 31:
		return true
	default:
		return false
	}
}

func configHasPrefix(cfg *drivers.DeviceConfig, network netip.Prefix) bool {
	if cfg == nil {
		return false
	}
	for _, iface := range cfg.Interfaces {
		for _, addr := range iface.IPAddresses {
			if addr.Address.Masked() == network {
				return true
			}
		}
	}
	return false
}

// factumDevicesInPrefix returns Factum device names, other than devices
// connected in this run, that have an address in network. A connected
// device's live config wins over the Factum snapshot, which does not yet
// include addresses this run just wrote.
func (ds *DeviceSync) factumDevicesInPrefix(network netip.Prefix) map[string]struct{} {
	ds.factumPrefixNamesOnce.Do(func() {
		ds.factumPrefixNames = map[string]map[string]struct{}{}
		if ds.factum == nil {
			return
		}
		devices, err := ds.factum.GetDevicesWithInterfaces()
		if err != nil {
			ds.reporter.Emit(jobevent.Warning, "prefix device names: %v", err)
			return
		}
		live := map[string]struct{}{}
		for i := range ds.pairs {
			if ds.pairs[i].nbDevice != nil && ds.pairs[i].nbDevice.Name != "" {
				live[ds.pairs[i].nbDevice.Name] = struct{}{}
			}
		}
		for _, dev := range devices {
			if dev == nil || dev.Name == "" {
				continue
			}
			if _, ok := live[dev.Name]; ok {
				continue
			}
			for _, iface := range dev.Interfaces {
				for _, addr := range iface.Addresses {
					p, err := netip.ParsePrefix(strings.TrimSpace(addr.Address))
					if err != nil || !linkPrefix(p.Masked()) {
						continue
					}
					key := p.Masked().String()
					if ds.factumPrefixNames[key] == nil {
						ds.factumPrefixNames[key] = map[string]struct{}{}
					}
					ds.factumPrefixNames[key][dev.Name] = struct{}{}
				}
			}
		}
	})
	return ds.factumPrefixNames[network.String()]
}

// netboxPrefixDescriptionMax is NetBox ipam.Prefix.description.
const netboxPrefixDescriptionMax = 200

// joinWithin joins parts with sep and stops before the result would pass
// max. A single part longer than max is cut to max.
func joinWithin(parts []string, sep string, max int) string {
	var b strings.Builder
	for _, part := range parts {
		next := part
		if b.Len() > 0 {
			next = sep + part
		}
		if b.Len()+len(next) > max {
			if b.Len() == 0 && max > 0 {
				b.WriteString(part[:max])
			}
			break
		}
		b.WriteString(next)
	}
	return b.String()
}

// ----- Inventory services (cfgmgmt SyncSource → NetBox) -----

func (ds *DeviceSync) loadInventoryMaps() {
	ds.inventoryMaps = map[string]string{
		models.SyncSourceELINE: models.NetboxTypeEVPL,
	}
	if ds.cfg != nil && len(ds.cfg.InventoryMaps) > 0 {
		ds.inventoryMaps = ds.cfg.InventoryMaps
	}
}

// sourceEnabled reports whether this run may write source. A nil
// ServiceSources allow-list means every implemented source. An empty
// slice means none, which also suppresses the ELINE→evpl fallback.
func (ds *DeviceSync) sourceEnabled(source string) bool {
	if ds.cfg == nil || ds.cfg.ServiceSources == nil {
		return true
	}
	for _, s := range *ds.cfg.ServiceSources {
		if s == source {
			return true
		}
	}
	return false
}

func (ds *DeviceSync) netboxType(source string) string {
	if !ds.sourceEnabled(source) {
		return ""
	}
	if ds.inventoryMaps != nil {
		if t, ok := ds.inventoryMaps[source]; ok {
			return t
		}
	}
	if source == models.SyncSourceELINE {
		return models.NetboxTypeEVPL
	}
	return ""
}

// l2Attachment is one on-device L2 service's contribution to a NetBox L2VPN:
// local AC interface names plus an optional identifier (pseudowire ID).
type l2Attachment struct {
	name       string
	kind       string // "eline" or "elan", for log lines
	ifaceNames []string
	pwid       int
}

func elineAttachments(dc *drivers.DeviceConfig) []l2Attachment {
	if dc == nil || len(dc.ELINEs) == 0 {
		return nil
	}
	names := make([]string, 0, len(dc.ELINEs))
	for name := range dc.ELINEs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]l2Attachment, 0, len(names))
	for _, name := range names {
		eline := dc.ELINEs[name]
		if eline == nil || eline.Name == "" {
			continue
		}
		side := elineLocalSideOf(eline)
		out = append(out, l2Attachment{
			name: eline.Name, kind: "eline",
			ifaceNames: side.ifaceNames, pwid: side.pwid,
		})
	}
	return out
}

func elanAttachments(dc *drivers.DeviceConfig) []l2Attachment {
	if dc == nil || len(dc.ELANs) == 0 {
		return nil
	}
	names := make([]string, 0, len(dc.ELANs))
	for name := range dc.ELANs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]l2Attachment, 0, len(names))
	for _, name := range names {
		elan := dc.ELANs[name]
		if elan == nil || elan.Name == "" {
			continue
		}
		out = append(out, l2Attachment{
			name: elan.Name, kind: "elan", ifaceNames: elan.Interfaces,
		})
	}
	return out
}

// elineLocalSide is what one device's parsed ELINE contributes to Netbox:
// zero or more attachment-circuit interface names (EOS/XR *Interface, SR OS
// SAP id string) plus an optional pseudowire identifier. A cross-device
// ELINE has one interface + one PWID; a same-device patch has two
// interfaces and no PWID.
type elineLocalSide struct {
	ifaceNames []string
	pwid       int
}

// elineLocalSideOf extracts the local AC interface name(s) and optional
// pseudowire ID from a parsed drivers.ELINE. Conn1/Conn2 are typed as any
// (*Interface, string SAP id, or *Pseudowire) - see drivers.ELINE.
func elineLocalSideOf(eline *drivers.ELINE) elineLocalSide {
	var side elineLocalSide
	for _, conn := range []any{eline.Conn1, eline.Conn2} {
		if name, ok := elineInterfaceName(conn); ok {
			side.ifaceNames = append(side.ifaceNames, name)
			continue
		}
		if pw := elinePseudowire(conn); pw != nil && pw.PWID > 0 {
			side.pwid = pw.PWID
		}
	}
	return side
}

// elineInterfaceName returns the interface/SAP name for an ELINE connection
// leg, if conn is an attachment circuit rather than a pseudowire.
func elineInterfaceName(conn any) (string, bool) {
	switch c := conn.(type) {
	case *drivers.Interface:
		if c != nil && c.Name != "" {
			return c.Name, true
		}
	case string:
		if c != "" {
			return c, true
		}
	}
	return "", false
}

// elinePseudowire returns conn if it is a *Pseudowire, else nil.
func elinePseudowire(conn any) *drivers.Pseudowire {
	pw, _ := conn.(*drivers.Pseudowire)
	return pw
}

func (ds *DeviceSync) syncVRFs(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	if ds.netboxType(models.SyncSourceL3VPN) != models.NetboxTypeVRF {
		return
	}
	if pair.config == nil || len(pair.config.L3VPNs) == 0 {
		return
	}
	names := make([]string, 0, len(pair.config.L3VPNs))
	for name := range pair.config.L3VPNs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		l3 := pair.config.L3VPNs[name]
		if l3 == nil {
			continue
		}
		vrfName, rd, desc := name, "", l3.Description
		if l3.VRF != nil {
			if l3.VRF.Name != "" {
				vrfName = l3.VRF.Name
			}
			rd = l3.VRF.RD
			if l3.VRF.Description != "" {
				desc = l3.VRF.Description
			}
		}
		if vrfName == "" {
			continue
		}
		_, _ = ds.nb.EnsureVRF(pair.nbDevice.Name, vrfName, rd, desc)
	}
}

func (ds *DeviceSync) syncInventoryL2(pair *devicePair) {
	if externalInventory(pair.driver) {
		return
	}
	if t := ds.netboxType(models.SyncSourceELINE); t != "" {
		ds.syncL2Attachments(pair, t, elineAttachments(pair.config))
	}
	if t := ds.netboxType(models.SyncSourceELAN); t != "" {
		ds.syncL2Attachments(pair, t, elanAttachments(pair.config))
	}
}

// syncELINEs is the ELINE-only path kept so existing tests can call it
// without loading service types. Production runs go through syncInventoryL2.
func (ds *DeviceSync) syncELINEs(pair *devicePair) {
	t := ds.netboxType(models.SyncSourceELINE)
	if t == "" && ds.sourceEnabled(models.SyncSourceELINE) {
		t = models.NetboxTypeEVPL
	}
	if t == "" {
		return
	}
	ds.syncL2Attachments(pair, t, elineAttachments(pair.config))
}

// syncL2Attachments ensures each attachment exists in Netbox as an L2VPN of
// l2vpnType, with an L2VPNTermination on every local AC interface that is
// already present in Netbox (created by the earlier interfacesCreate phase).
// Cross-device services only contribute this device's end; the peer's
// termination is added when that peer is synced. Does not delete L2VPNs or
// terminations that no longer appear on the device.
func (ds *DeviceSync) syncL2Attachments(pair *devicePair, l2vpnType string, attachments []l2Attachment) {
	if l2vpnType == "" || len(attachments) == 0 {
		return
	}
	for _, att := range attachments {
		if att.name == "" {
			continue
		}
		if len(att.ifaceNames) == 0 {
			ds.reporter.Emit(jobevent.Warning, "%s: %s %q has no local interface attachment, skipping", pair.nbDevice.Name, att.kind, att.name)
			continue
		}

		l2vpn, err := ds.nb.EnsureL2VPN(pair.nbDevice.Name, att.name, l2vpnType, att.pwid)
		if err != nil {
			continue
		}

		terms, err := ds.nb.GetL2VPNTerminations(l2vpn.NetboxID)
		if err != nil {
			ds.reporter.Emit(jobevent.Error, "%s: l2vpn %q: list terminations: %v", pair.nbDevice.Name, l2vpn.Name, err)
			continue
		}

		for _, ifaceName := range att.ifaceNames {
			nbIface := findInterfaceByName(pair.nbDevice.Platform, pair.nbDevice.Interfaces, ifaceName)
			if nbIface == nil {
				ds.reporter.Emit(jobevent.Warning, "%s: %s %q: interface %s not in netbox yet, skipping termination", pair.nbDevice.Name, att.kind, att.name, ifaceName)
				continue
			}
			if nbIface.NetboxID == 0 {
				ds.reporter.Emit(jobevent.Warning, "%s: %s %q: interface %s has no netbox id, skipping termination", pair.nbDevice.Name, att.kind, att.name, ifaceName)
				continue
			}
			_ = ds.nb.EnsureL2VPNTermination(pair.nbDevice.Name, l2vpn.Name, l2vpn.NetboxID, nbIface.NetboxID, ifaceName, &terms)
		}
	}
}

// ----- Shared helpers -----

// interfaceMatchKey is the identity of an interface name on platform.
// Short tokens are expanded first (gi5 -> GigabitEthernet5, vl777 ->
// vlan777). The expanded name is then lowercased, so GigabitEthernet5
// and gigabitethernet5 are the same interface. The result is never written
// to NetBox; the device's own spelling is.
func interfaceMatchKey(platform, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return strings.ToLower(drivers.ExpandInterfaceName(platform, name))
}

// deviceInterfacesByKey indexes the device's interfaces by interfaceMatchKey.
// Two parsed names that collapse to one key keep the long form.
func deviceInterfacesByKey(platform string, dc *drivers.DeviceConfig) map[string]*drivers.Interface {
	out := map[string]*drivers.Interface{}
	if dc == nil {
		return out
	}
	for _, iface := range dc.Interfaces {
		if iface == nil {
			continue
		}
		key := interfaceMatchKey(platform, iface.Name)
		if key == "" {
			continue
		}
		if prev := out[key]; prev != nil {
			out[key] = preferDeviceInterface(platform, prev, iface)
			continue
		}
		out[key] = iface
	}
	return out
}

// preferDeviceInterface chooses which parsed spelling represents the port.
// A name that is already in long form wins over a short token (gi5 vs
// GigabitEthernet5). Otherwise the longer spelling wins.
func preferDeviceInterface(platform string, a, b *drivers.Interface) *drivers.Interface {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	aLong := drivers.ExpandInterfaceName(platform, a.Name) == a.Name
	bLong := drivers.ExpandInterfaceName(platform, b.Name) == b.Name
	switch {
	case aLong && !bLong:
		return a
	case bLong && !aLong:
		return b
	case len(a.Name) != len(b.Name):
		if len(a.Name) > len(b.Name) {
			return a
		}
		return b
	case a.Name <= b.Name:
		return a
	default:
		return b
	}
}

// deviceInterface returns the parsed interface name refers to. Exact
// spelling wins. Otherwise the name is expanded and compared lowercase.
func (pair *devicePair) deviceInterface(name string) *drivers.Interface {
	if pair == nil || pair.config == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	if iface := pair.config.InterfacesByName[name]; iface != nil {
		return iface
	}
	platform := ""
	if pair.nbDevice != nil {
		platform = pair.nbDevice.Platform
	}
	return deviceInterfacesByKey(platform, pair.config)[interfaceMatchKey(platform, name)]
}

// findInterfaceByName returns the NetBox interface name refers to on
// platform. An exact spelling wins. Otherwise short names are expanded
// and the result is compared lowercase.
func findInterfaceByName(platform string, interfaces []models.Interface, name string) *models.Interface {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	want := interfaceMatchKey(platform, name)
	fold := -1
	for i := range interfaces {
		if interfaces[i].Name == name {
			return &interfaces[i]
		}
		if interfaceMatchKey(platform, interfaces[i].Name) != want {
			continue
		}
		if fold < 0 || strings.EqualFold(interfaces[i].Name, name) {
			fold = i
		}
	}
	if fold < 0 {
		return nil
	}
	return &interfaces[fold]
}

func templateSLAsOf(cfg *util.ConfigDeviceSync) []util.TemplateSLA {
	if cfg == nil {
		return nil
	}
	return cfg.TemplateSLAs
}

// indexTemplateSLAs groups template defaults by Factum device type id.
// An empty period is dropped. The inner map is the template's own name.
func indexTemplateSLAs(rows []util.TemplateSLA) map[uint]map[string]string {
	out := map[uint]map[string]string{}
	for _, row := range rows {
		period := strings.TrimSpace(row.AlarmTimeperiod)
		name := strings.TrimSpace(row.Name)
		if row.DeviceTypeID == 0 || name == "" || period == "" {
			continue
		}
		byName := out[row.DeviceTypeID]
		if byName == nil {
			byName = map[string]string{}
			out[row.DeviceTypeID] = byName
		}
		byName[name] = period
	}
	return out
}

// templateAlarmTimeperiod is the Factum interface template's SLA for name
// on this device type. A short token matches the template's long name.
func (ds *DeviceSync) templateAlarmTimeperiod(pair *devicePair, name string) string {
	if ds == nil || pair == nil || pair.nbDevice == nil {
		return ""
	}
	indexed := ds.slaByType
	if indexed == nil {
		indexed = indexTemplateSLAs(templateSLAsOf(ds.cfg))
	}
	byName := indexed[pair.nbDevice.DeviceTypeID]
	if len(byName) == 0 {
		return ""
	}
	if period := strings.TrimSpace(byName[name]); period != "" {
		return period
	}
	platform := pair.nbDevice.Platform
	want := interfaceMatchKey(platform, name)
	if want == "" {
		return ""
	}
	for n, period := range byName {
		if interfaceMatchKey(platform, n) == want {
			return period
		}
	}
	return ""
}

// templateDefines reports whether name is one of the device type's template
// interfaces, using the same expand-then-lowercase match as device interfaces.
func templateDefines(platform string, types map[string]string, name string) bool {
	if _, ok := types[name]; ok {
		return true
	}
	want := interfaceMatchKey(platform, name)
	if want == "" {
		return false
	}
	for n := range types {
		if interfaceMatchKey(platform, n) == want {
			return true
		}
	}
	return false
}

// templateTypeFor returns the device type template's interface type for name.
func templateTypeFor(platform string, types map[string]string, name string) (string, bool) {
	if t, ok := types[name]; ok && t != "" {
		return t, true
	}
	want := interfaceMatchKey(platform, name)
	if want == "" {
		return "", false
	}
	for n, t := range types {
		if t != "" && interfaceMatchKey(platform, n) == want {
			return t, true
		}
	}
	return "", false
}

// applyMembership writes a bridge or lag membership when the driver has
// an opinion. An empty name clears the NetBox field. A name that is not
// in NetBox yet is skipped, the same way an unresolved parent is.
func (ds *DeviceSync) applyMembership(pair *devicePair, nbIface *models.Interface, changes map[string]any, field string, known bool, name string, current uint) {
	if !known {
		return
	}
	if name == "" {
		if current != 0 {
			changes[field] = nil
		}
		return
	}
	id, ok := resolveParentID(pair.nbDevice.Platform, pair.nbDevice.Interfaces, name)
	if !ok {
		ds.reporter.Emit(jobevent.Warning, "%s: interface %s: %s %s not found in netbox, skipping %s sync", pair.nbDevice.Name, nbIface.Name, field, name, field)
		return
	}
	if current != id {
		changes[field] = id
	}
}

// resolveParentID looks up parentName (a drivers.Interface.Parent value,
// e.g. an SR OS SAP's physical port - see srosAddSapInterface) against
// interfaces by name and returns its Netbox ID - used both when creating an
// interface (NetboxMgr.CreateInterface) and when correcting one that
// already exists (syncInterfaceValues). false if parentName isn't present
// yet (e.g. the port itself hasn't been synced to Netbox).
func resolveParentID(platform string, interfaces []models.Interface, parentName string) (uint, bool) {
	parent := findInterfaceByName(platform, interfaces, parentName)
	if parent == nil {
		return 0, false
	}
	return parent.NetboxID, true
}

func contains(list []string, val string) bool {
	for _, v := range list {
		if v == val {
			return true
		}
	}
	return false
}

func containsFold(list []string, val string) bool {
	for _, v := range list {
		if strings.EqualFold(v, val) {
			return true
		}
	}
	return false
}

// confirmDelete asks for interactive y/n confirmation before a destructive
// change - skipped (treated as confirmed) when Unattended is set or stdin
// isn't an interactive
// terminal, since there's nowhere to put a prompt in either case (a --job
// run's stdout is JSON lines, and a non-interactive stdin has no user to
// answer). detail, if non-empty, is appended in parentheses - addressesDelete
// uses it to name the interface an address lives on, since an address alone
// doesn't say which interface it'd be removed from.
func (ds *DeviceSync) confirmDelete(kind, deviceName, name, detail string) bool {
	if ds.opts.Unattended {
		return true
	}
	stat, err := os.Stdin.Stat()
	if err != nil || (stat.Mode()&os.ModeCharDevice) == 0 {
		return true
	}
	return ds.askDelete(os.Stdout, kind, deviceName, name, detail)
}

// askDelete prints one question and reads one answer. Callers may run it
// from several goroutines; the prompt lock makes the questions appear one
// at a time, each on its own line.
func (ds *DeviceSync) askDelete(w io.Writer, kind, deviceName, name, detail string) bool {
	ds.promptMu.Lock()
	defer ds.promptMu.Unlock()
	if ds.promptIn == nil {
		ds.promptIn = bufio.NewReader(os.Stdin)
	}
	prompt := fmt.Sprintf("Delete %s %q on device %s", kind, name, deviceName)
	if detail != "" {
		prompt += " (" + detail + ")"
	}
	fmt.Fprintf(w, "\n%s? [y/N] ", prompt)
	line, _ := ds.promptIn.ReadString('\n')
	line = strings.TrimSpace(strings.ToLower(line))
	return line == "y" || line == "yes"
}
