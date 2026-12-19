package netbox

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/optical"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Fetch all devices (with their interfaces, addresses and tags) from
// Netbox and update the factum database.
//
// If name is specified, only that device is synced. Otherwise every
// device is synced and any device previously imported from Netbox
// (cf_source == "netbox") that no longer exists there is removed,
// together with its interfaces, addresses and tags.
//
// Interfaces, addresses and tags belonging to a synced device are always
// reconciled against Netbox: anything no longer present there is removed
// from factum, whether the sync is for a single device or all of them.
// Cable, site, device role, VRF, interface type, customer, contact, and
// L2VPN→service import only run on a full sync. A device sync still
// records the role attached to that device. Virtual chassis membership is stored
// with each device: the NetBox master is the shelf controller and every
// other member is one degree. Chassis with no remaining members are
// removed on every sync.
func Sync(c *util.ConfigRoot, name string, reporter jobevent.Reporter) error {
	db, err := util.ConnectDatabase(&c.DB)
	if err != nil {
		reporter.EmitErr(err)
		return err
	}
	return SyncDB(db, name, reporter)
}

// SyncDB is Sync against an already-connected database. Callers that
// already hold a shared *gorm.DB (the NetBox webhook handler, delta
// sync) use it so a burst does not open a new connection pool per
// event. Full and delta sync share one lock so they do not apply
// over each other.
func SyncDB(db *gorm.DB, name string, reporter jobevent.Reporter) error {
	return withNetboxSyncLock(db, func() error {
		return syncDB(db, name, reporter)
	})
}

func syncDB(db *gorm.DB, name string, reporter jobevent.Reporter) error {
	var err error
	reporter.Emit(jobevent.Info, "Netbox sync started")

	settings, err := util.GetOrCreateSettings(db)
	if err != nil {
		reporter.EmitErr(err)
		return err
	}
	nb, err := netboxtool.NewNetboxClient(
		netboxtool.ConfigNetbox{
			URL:   settings.NetboxApiURL,
			Token: settings.NetboxApiToken,
		})
	if err != nil {
		reporter.EmitErr(err)
		return err
	}

	fullSync := name == ""
	// Stamp the changelog cursor to the head from before the inventory
	// walk. Changes that land during the walk stay after the cursor, so
	// the next delta sync refetches them.
	var stamp *netboxtool.ChangelogMark
	if fullSync {
		mark, headErr := nb.ChangelogHead()
		if headErr != nil {
			reporter.Emit(jobevent.Warning, "Netbox changelog cursor not updated: %v", headErr)
		} else {
			stamp = &mark
		}
	}
	var nb_devices []*netboxtool.NBDevice
	if fullSync {
		slog.Debug("Fetch devices from netbox")
		nb_devices, err = nb.GetDevices()
		if err != nil {
			reporter.EmitErr(err)
			return err
		}
		slog.Debug("Fetch virtual machines from netbox")
		nb_vms, err := nb.GetVMs()
		if err != nil {
			reporter.EmitErr(err)
			return err
		}
		nb_devices = append(nb_devices, nb_vms...)
	} else {
		// Create/update (and interface/IP delete) path: re-fetch the named
		// object. Device-level deletes are handled by the webhook itself
		// via DeleteDeviceByNetboxID — GetDevice would return nil here
		// because Netbox has already removed the row.
		//
		// Device and VM names are globally unique in Netbox, so try a
		// physical device first and only fall back to a VM lookup if that
		// finds nothing - avoids a second API call for the common case.
		device, err := nb.GetDevice(name, 0)
		if err != nil {
			reporter.EmitErr(err)
			return err
		}
		if device == nil {
			device, err = nb.GetVM(name, 0)
			if err != nil {
				reporter.EmitErr(err)
				return err
			}
		}
		if device == nil {
			err := fmt.Errorf("netbox: no device or VM named %q", name)
			reporter.EmitErr(err)
			return err
		}
		nb_devices = append(nb_devices, device)
	}
	slog.Debug("Netbox devices", "loaded", len(nb_devices))

	dnsNames, err := fetchAddressDNSNames(nb, reporter)
	if err != nil {
		reporter.EmitErr(err)
		return err
	}

	var count_new int
	var count_updated int
	var count_deleted int

	// Netbox's dcim.Device and virtualization.VirtualMachine tables have
	// independent ID sequences, so a physical device and a VM can share the
	// same NetboxID - synced IDs are tracked separately per the VM flag so
	// deleteMissingDevices below can't confuse one for the other.
	syncedDeviceIDs := make([]uint, 0, len(nb_devices))
	syncedVMIDs := make([]uint, 0, len(nb_devices))
	for _, nb_device := range nb_devices {
		if nb_device.VM {
			syncedVMIDs = append(syncedVMIDs, nb_device.NetboxID)
		} else {
			syncedDeviceIDs = append(syncedDeviceIDs, nb_device.NetboxID)
		}

		isNew, err := syncDevice(db, nb_device, dnsNames)
		if err != nil {
			reporter.EmitErr(err)
			return err
		}
		if isNew {
			count_new++
		} else {
			count_updated++
		}
	}

	// Only a full sync has the complete Netbox inventory, so device-level
	// cleanup only runs then. GetDevices/GetVMs already return on API
	// errors; a successful empty fetch means the last device is gone.
	if fullSync {
		count_deleted, err = deleteMissingDevices(db, syncedDeviceIDs, syncedVMIDs)
		if err != nil {
			reporter.EmitErr(err)
			return err
		}
	}
	if err := finishVirtualChassis(db); err != nil {
		reporter.EmitErr(err)
		return err
	}
	if fullSync {
		var vcCount int64
		if err := db.Model(&models.VirtualChassis{}).Count(&vcCount).Error; err != nil {
			reporter.EmitErr(err)
			return err
		}
		reporter.Emit(jobevent.Info, "Netbox virtual chassis: %d", vcCount)
	}

	if err := syncDeviceTypeTemplates(db, nb, nb_devices); err != nil {
		reporter.EmitErr(err)
		return err
	}

	reporter.Emit(jobevent.Info, "Netbox sync: %d new, %d updated, %d deleted", count_new, count_updated, count_deleted)

	// Cable reconciliation needs Netbox's complete cable inventory to tell
	// "removed" apart from "just not in this device's slice", so - like
	// customer-to-tenant sync below - it only runs on a full sync.
	if fullSync {
		if err := syncDeviceRoles(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncInterfaceTypes(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncAlarmTimeperiods(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncCables(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncSites(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncRacksAndPlacements(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncVRFs(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncPrefixes(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncASNRanges(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncASNs(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
		if err := syncRouteTargets(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}

	if fullSync {
		if err := syncInventoryDetail(db, nb, reporter, 0, false); err != nil {
			reporter.EmitErr(err)
			return err
		}
	} else {
		for _, nbDevice := range nb_devices {
			if err := syncInventoryDetail(db, nb, reporter, nbDevice.NetboxID, nbDevice.VM); err != nil {
				reporter.EmitErr(err)
				return err
			}
		}
	}

	// Customer-to-tenant and contact-to-contact sync are one-directional
	// (factum -> netbox) and unrelated to the device name filter above,
	// so they only run on a full sync - a single-device sync (e.g. the
	// netbox webhook) has no reason to also push every customer/contact.
	// Contacts run after customers so a tenant created this pass can
	// receive CustomerContact assignments in the same job.
	if fullSync && settings.NetboxSyncCustomersEnabled != nil && *settings.NetboxSyncCustomersEnabled {
		if err := syncCustomersToNetbox(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}
	if fullSync && settings.NetboxSyncContactsEnabled != nil && *settings.NetboxSyncContactsEnabled {
		if err := syncContactsToNetbox(db, &contactClient{nb}, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}

	// Reverse-import Netbox L2VPNs onto matching factum Service rows so
	// the device interface table can show Service buttons. GetL2VPNs plus
	// a terminations fetch per VPN is a full-inventory walk, so this only
	// runs on a full sync — a single-device sync (webhook, VLAN refresh)
	// is device + interfaces + IP addresses only.
	if fullSync {
		if err := syncServiceEndpointsFromL2VPNs(db, nb, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}

	if stamp != nil {
		if err := saveNetboxChangelogCursor(db, settings.ID, *stamp); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}

	if !fullSync {
		ids := map[uint]struct{}{}
		for _, nbDevice := range nb_devices {
			var row models.Device
			err := db.Select("id").Where("netbox_id = ? AND vm = ?", nbDevice.NetboxID, nbDevice.VM).Take(&row).Error
			if err != nil {
				reporter.EmitErr(err)
				return err
			}
			ids[row.ID] = struct{}{}
		}
		if err := placeSyncedDevices(db, devicePlaceFilter{factumIDs: ids}, reporter); err != nil {
			reporter.EmitErr(err)
			return err
		}
	}

	return nil
}

// syncCables mirrors Netbox's full cable inventory into the local
// Connection table, keyed by Netbox cable id - not just the LLDP-derived
// cables internal/device-sync creates, so manually-created Netbox cables
// show up too (e.g. for a device connectivity map). Each cable's two
// Netbox interface ids are resolved to factum's own (device_id,
// interface_id) via the interfaces table, which by this point in Sync has
// already been fully reconciled for every synced device.
func syncCables(db *gorm.DB, nb *netboxtool.NetboxClient, reporter jobevent.Reporter) error {
	nb_cables, err := nb.GetCables()
	if err != nil {
		return err
	}

	var interfaces []models.Interface
	if err := db.Select("id", "device_id", "netbox_id").Find(&interfaces).Error; err != nil {
		return err
	}
	byNetboxID := make(map[uint]models.Interface, len(interfaces))
	for _, intf := range interfaces {
		byNetboxID[intf.NetboxID] = intf
	}

	var existing []models.Connection
	if err := db.Select("id", "netbox_id").Find(&existing).Error; err != nil {
		return err
	}
	existingIDs := make(map[uint]bool, len(existing))
	for _, c := range existing {
		if c.NetboxID == 0 {
			continue
		}
		existingIDs[c.NetboxID] = true
	}

	syncedIDs := make([]uint, 0, len(nb_cables))
	var count_new, count_updated, count_skipped int
	for _, nb_cable := range nb_cables {
		aIntf, aok := byNetboxID[nb_cable.AInterface]
		bIntf, bok := byNetboxID[nb_cable.BInterface]
		if !aok || !bok {
			// One (or both) endpoints belong to a device/interface factum
			// doesn't have synced (filtered out, disabled sync, ...) -
			// skip rather than persist a connection with a dangling side.
			count_skipped++
			continue
		}
		syncedIDs = append(syncedIDs, nb_cable.NetboxID)

		conn := connectionFromCable(nb_cable, aIntf, bIntf)
		if err := deleteLocalCablesOnInterfaces(db, aIntf.ID, bIntf.ID); err != nil {
			return err
		}
		if existingIDs[nb_cable.NetboxID] {
			if err := db.Model(&models.Connection{}).Where("netbox_id = ?", nb_cable.NetboxID).Updates(connectionUpdates(conn)).Error; err != nil {
				return err
			}
			count_updated++
		} else if err := db.Create(&conn).Error; err != nil {
			if !isUniqueViolation(err) {
				return err
			}
			if err := db.Model(&models.Connection{}).Where("netbox_id = ?", conn.NetboxID).Updates(connectionUpdates(conn)).Error; err != nil {
				return err
			}
			count_updated++
		} else {
			count_new++
		}
	}

	// Skip connection cleanup on an empty resolved list so a fetch that
	// returned no usable interface-to-interface cables cannot wipe every
	// row. Factum-local cables (netbox_id=0) are never deleted here.
	var count_deleted int
	if len(syncedIDs) > 0 {
		result := db.Where("netbox_id <> 0 AND netbox_id NOT IN ?", syncedIDs).Delete(&models.Connection{})
		if result.Error != nil {
			return result.Error
		}
		count_deleted = int(result.RowsAffected)
	}

	reporter.Emit(jobevent.Info, "Netbox cable sync: %d new, %d updated, %d deleted, %d skipped (unresolved endpoint)",
		count_new, count_updated, count_deleted, count_skipped)

	if err := db.Exec(`
		UPDATE service_paths SET status = ?
		WHERE service_id IN (
			SELECT DISTINCT service_id FROM service_hops h
			LEFT JOIN connections c ON c.id = h.connection_id
			WHERE h.connection_id IS NOT NULL AND c.id IS NULL
		)`, models.PathStale).Error; err != nil {
		return err
	}
	if err := optical.RebuildStale(db); err != nil {
		reporter.Emit(jobevent.Warning, "optical retrace after cable sync: %v", err)
	}
	return nil
}

// slugInvalidChars matches runs of characters not valid in a Netbox slug.
var slugInvalidChars = regexp.MustCompile(`[^a-z0-9]+`)

// slugify turns a customer name into a Netbox-safe tenant slug.
func slugify(s string) string {
	s = slugInvalidChars.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-")
	if len(s) > 100 {
		s = strings.Trim(s[:100], "-")
	}
	if s == "" {
		s = "tenant"
	}
	return s
}

// uniqueTenantSlug returns base if it is free, otherwise base-<disambiguator>
// (and -2, -3, ... if that is taken too). Netbox slugs are unique and cap
// at 100 characters; two customers whose names slugify the same way (e.g.
// "Acme AB" and "Acme-AB") would otherwise collide on create.
func uniqueTenantSlug(base, disambiguator string, taken map[string]*netboxtool.NBTenant) string {
	if _, ok := taken[base]; !ok {
		return base
	}
	for i := 0; ; i++ {
		var suffix string
		if i == 0 {
			suffix = "-" + disambiguator
		} else {
			suffix = fmt.Sprintf("-%s-%d", disambiguator, i+1)
		}
		stem := base
		if len(stem)+len(suffix) > 100 {
			keep := 100 - len(suffix)
			if keep < 1 {
				keep = 1
			}
			stem = strings.Trim(stem[:keep], "-")
		}
		candidate := stem + suffix
		if len(candidate) > 100 {
			candidate = strings.Trim(candidate[:100], "-")
		}
		if _, ok := taken[candidate]; !ok {
			return candidate
		}
	}
}

// tenantAPI is the Netbox surface customer→tenant sync needs, narrowed so
// tests can substitute a fake without a live Netbox. *netboxtool.NetboxClient
// implements it.
type tenantAPI interface {
	GetTenants() ([]*netboxtool.NBTenant, error)
	GetTenant(source, sourceID string) (*netboxtool.NBTenant, error)
	CreateTenant(name, slug string, changes map[string]any) (*netboxtool.NetboxTenantREST, error)
	UpdateTenant(tenantID uint, changes map[string]any) error
}

// tenantNameTakenError is a same-name Netbox tenant that already belongs to
// a different live factum customer - creating another with that name would
// violate tenancy_tenant_unique_name, and adopting it would steal the
// tenant out from under the owner. Tenant is the existing row so a caller
// that only needs to *use* the tenant (ELINE L2VPN assignment) can reuse
// it without claiming it.
type tenantNameTakenError struct {
	Name    string
	OwnerID string
	Tenant  *netboxtool.NBTenant
}

func (e *tenantNameTakenError) Error() string {
	return fmt.Sprintf("netbox tenant %q already claimed by factum customer id %s", e.Name, e.OwnerID)
}

func isTenantConflict(err error) bool {
	if err == nil {
		return false
	}
	var taken *tenantNameTakenError
	if errors.As(err, &taken) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "tenancy_tenant_unique_name") ||
		strings.Contains(s, "tenancy_tenant_unique_slug") ||
		strings.Contains(s, "already exists")
}

type tenantSyncAction int

const (
	tenantUnchanged tenantSyncAction = iota
	tenantCreated
	tenantUpdated
)

// tenantIndex is the in-memory view of Netbox tenants for one sync run,
// keyed so a customer can be matched by the id in the "source" custom
// field ("factum:<id>") first and fall back to name (Netbox's unique
// constraint) without a second API round-trip. liveIDs is the set of
// factum customer IDs in this run; a tenant tagged for an id that is not
// in it is treated as orphaned and can be adopted by name. nil liveIDs
// (FindOrCreateTenant) never treats another factum id as orphaned.
type tenantIndex struct {
	bySourceID map[string]*netboxtool.NBTenant
	byName     map[string]*netboxtool.NBTenant
	bySlug     map[string]*netboxtool.NBTenant
	liveIDs    map[string]struct{}
}

func newTenantIndex(tenants []*netboxtool.NBTenant, liveIDs map[string]struct{}) *tenantIndex {
	idx := &tenantIndex{
		bySourceID: make(map[string]*netboxtool.NBTenant, len(tenants)),
		byName:     make(map[string]*netboxtool.NBTenant, len(tenants)),
		bySlug:     make(map[string]*netboxtool.NBTenant, len(tenants)),
		liveIDs:    liveIDs,
	}
	for _, t := range tenants {
		idx.add(t)
	}
	return idx
}

func (idx *tenantIndex) add(t *netboxtool.NBTenant) {
	if t.CfSource == "factum" && t.CfSourceID != "" {
		idx.bySourceID[t.CfSourceID] = t
	}
	idx.byName[strings.ToLower(t.Name)] = t
	if t.Slug != "" {
		idx.bySlug[t.Slug] = t
	}
}

func (idx *tenantIndex) claim(t *netboxtool.NBTenant, sourceID string) {
	if t.CfSourceID != "" && t.CfSourceID != sourceID {
		delete(idx.bySourceID, t.CfSourceID)
	}
	t.CfSource = "factum"
	t.CfSourceID = sourceID
	idx.bySourceID[sourceID] = t
}

func (idx *tenantIndex) rename(t *netboxtool.NBTenant, name string) {
	oldKey := strings.ToLower(t.Name)
	newKey := strings.ToLower(name)
	if oldKey != newKey {
		delete(idx.byName, oldKey)
		idx.byName[newKey] = t
	}
	t.Name = name
}

// tenantClaimable reports whether an existing Netbox tenant can be tagged
// as this factum customer. Unclaimed tenants (no factum id in "source")
// and tenants already tagged for this customer are claimable. A tenant
// tagged for another live factum customer is not. When liveIDs is set, a
// tenant tagged for an id that is no longer a factum customer is treated
// as orphaned and claimable (customers re-imported with new IDs).
func tenantClaimable(t *netboxtool.NBTenant, sourceID string, liveIDs map[string]struct{}) bool {
	if t.CfSource != "factum" || t.CfSourceID == "" || t.CfSourceID == sourceID {
		return true
	}
	if liveIDs == nil {
		return false
	}
	_, live := liveIDs[t.CfSourceID]
	return !live
}

func tenantCustomFields(sourceID string) map[string]any {
	return map[string]any{
		"source": netboxtool.FormatSourceRef("factum", sourceID),
	}
}

// ensureTenant creates or updates the Netbox tenant for customer against
// idx, which is mutated so later customers in the same run see the claim.
// Matching order: id from the "source" custom field, then case-insensitive
// name (adopt if claimable), then create with a unique slug.
func ensureTenant(nb tenantAPI, customer models.Customer, idx *tenantIndex) (*netboxtool.NBTenant, tenantSyncAction, error) {
	sourceID := strconv.FormatUint(uint64(customer.ID), 10)
	customFields := tenantCustomFields(sourceID)

	if tenant, ok := idx.bySourceID[sourceID]; ok {
		if tenant.Name == customer.Name {
			return tenant, tenantUnchanged, nil
		}
		if err := nb.UpdateTenant(tenant.NetboxID, map[string]any{
			"name":          customer.Name,
			"custom_fields": customFields,
		}); err != nil {
			return nil, tenantUnchanged, err
		}
		idx.rename(tenant, customer.Name)
		return tenant, tenantUpdated, nil
	}

	if tenant, ok := idx.byName[strings.ToLower(customer.Name)]; ok {
		if !tenantClaimable(tenant, sourceID, idx.liveIDs) {
			return nil, tenantUnchanged, &tenantNameTakenError{Name: customer.Name, OwnerID: tenant.CfSourceID, Tenant: tenant}
		}
		if err := nb.UpdateTenant(tenant.NetboxID, map[string]any{
			"name":          customer.Name,
			"custom_fields": customFields,
		}); err != nil {
			return nil, tenantUnchanged, err
		}
		idx.claim(tenant, sourceID)
		return tenant, tenantUpdated, nil
	}

	slug := uniqueTenantSlug(slugify(customer.Name), sourceID, idx.bySlug)
	created, err := nb.CreateTenant(customer.Name, slug, map[string]any{
		"custom_fields": customFields,
	})
	if err != nil {
		return nil, tenantUnchanged, err
	}
	t := &netboxtool.NBTenant{
		NetboxID:   created.ID,
		Name:       created.Name,
		Slug:       created.Slug,
		CfSource:   "factum",
		CfSourceID: sourceID,
	}
	idx.add(t)
	return t, tenantCreated, nil
}

// syncCustomersToNetbox creates/updates a Netbox tenant for every factum
// customer, matched to its tenant via the custom field
// "source"="factum:<customer.ID>" (customer.ID is factum's own
// autogenerated primary key - a Lime-sourced customer's Lime company ID
// lives in customer.SourceID instead, see internal/lime.SyncCustomers).
// Keying on the factum ID rather than a source-specific one means every
// customer - regardless of which upstream source it came from, or whether
// it only exists in factum - syncs to Netbox the same way. The system
// name in front of the colon is what distinguishes factum from becs (or
// any later origin) without a new custom field per system.
//
// Tenants that already exist in Netbox under the same name but without
// those custom fields (created by hand, or before this sync was enabled)
// are adopted rather than POSTed - Netbox unique-constraints name and
// slug, so creating a second tenant with the same name 400s and used to
// abort the rest of the job. A name already claimed by a different live
// factum customer is skipped with a warning so one collision cannot
// block L2VPN import / the rest of the tenant list. Tenants are never
// deleted here: a customer removed from factum leaves its tenant untouched
// in Netbox.
func syncCustomersToNetbox(db *gorm.DB, nb tenantAPI, reporter jobevent.Reporter) error {
	var customers []models.Customer
	if err := db.Find(&customers).Error; err != nil {
		return err
	}

	nb_tenants, err := nb.GetTenants()
	if err != nil {
		return err
	}
	liveIDs := make(map[string]struct{}, len(customers))
	for _, c := range customers {
		if !c.Netbox {
			continue
		}
		liveIDs[strconv.FormatUint(uint64(c.ID), 10)] = struct{}{}
	}
	idx := newTenantIndex(nb_tenants, liveIDs)

	var count_new, count_updated, count_skipped int
	for _, customer := range customers {
		if !customer.Netbox {
			continue
		}
		_, action, err := ensureTenant(nb, customer, idx)
		if err != nil {
			if isTenantConflict(err) {
				reporter.Emit(jobevent.Warning, "Netbox tenant sync: skipping customer %q (id=%d): %v", customer.Name, customer.ID, err)
				count_skipped++
				continue
			}
			return err
		}
		switch action {
		case tenantCreated:
			count_new++
		case tenantUpdated:
			count_updated++
		}
	}

	reporter.Emit(jobevent.Info, "Netbox tenant sync: %d new, %d updated, %d skipped", count_new, count_updated, count_skipped)
	return nil
}

// FindOrCreateTenant returns the Netbox tenant for customer, matched via the
// same "source"="factum:<customer.ID>" custom field syncCustomersToNetbox
// uses. Provisioning paths (currently
// generic service NetBox reconcile, when it assigns a service's L2VPN to its
// customer's tenant) call this directly instead of waiting for the next
// scheduled Netbox sync, so a customer's first service still gets a tenant
// even if Netbox sync hasn't run since the customer was created.
//
// This runs synchronously in a user-facing request, so it looks the tenant
// up via nb.GetTenant's filtered REST call rather than nb.GetTenants' full
// tenant-table fetch - the latter used to mean every service update paid
// for pulling every Netbox tenant just to find one. GetTenants is only
// consulted on a miss, to adopt an existing same-name tenant (or pick a
// unique slug) instead of POSTing a name that already exists.
//
// If a same-name tenant is already claimed by a different factum customer
// (duplicate customer rows sharing a Netbox-unique name), the existing
// tenant is returned as-is rather than erroring: the caller only needs a
// tenant id to hang an L2VPN on, and stealing the claim would take the
// tenant away from its owner. Bulk customer sync still skips that case.
func FindOrCreateTenant(nb *netboxtool.NetboxClient, customer models.Customer) (*netboxtool.NBTenant, error) {
	return findOrCreateTenant(nb, customer)
}

func findOrCreateTenant(nb tenantAPI, customer models.Customer) (*netboxtool.NBTenant, error) {
	sourceID := strconv.FormatUint(uint64(customer.ID), 10)

	if tenant, err := nb.GetTenant("factum", sourceID); err != nil {
		return nil, err
	} else if tenant != nil {
		return tenant, nil
	}

	tenants, err := nb.GetTenants()
	if err != nil {
		return nil, err
	}
	tenant, _, err := ensureTenant(nb, customer, newTenantIndex(tenants, nil))
	if err != nil {
		var taken *tenantNameTakenError
		if errors.As(err, &taken) && taken.Tenant != nil {
			slog.Warn("netbox: reusing tenant already claimed by another factum customer",
				"tenant", taken.Name, "customer_id", customer.ID, "owner_id", taken.OwnerID)
			return taken.Tenant, nil
		}
		return nil, err
	}
	return tenant, nil
}

// syncDevice creates or updates a single device and reconciles its
// interfaces, addresses and tags against Netbox. Returns true if the
// device was newly created.
func syncDevice(db *gorm.DB, nb_device *netboxtool.NBDevice, dnsNames map[uint]string) (bool, error) {
	// wrap attaches the device a database or catalog error belongs to.
	// Callers that already name the device (syncInterfaces, syncTags)
	// return their error as-is.
	wrap := func(err error) (bool, error) {
		if err == nil {
			return false, nil
		}
		name := nb_device.Name
		if name == "" {
			name = fmt.Sprintf("netbox id %d", nb_device.NetboxID)
		}
		return false, fmt.Errorf("device %s: %w", name, err)
	}

	// Scoped by vm as well as netbox_id: Netbox's dcim.Device and
	// virtualization.VirtualMachine tables have independent ID sequences, so
	// a physical device and a VM can share the same NetboxID.
	//
	// device.ID is deliberately left unset (rather than looked up first and
	// assigned here) so the upsert below is a genuine INSERT ... ON CONFLICT
	// keyed on the idx_devices_netbox_id_vm unique index instead of a
	// check-then-act find-then-save - two overlapping syncs of the same
	// device (e.g. a webhook firing while a full sync is in progress) used
	// to be able to both see "no existing row" and both insert, producing
	// duplicate devices for the same Netbox object.
	//
	// isNew is only used for the new/updated counts in the sync summary
	// log, so this pre-check being racy against a concurrent syncDevice
	// call (unlike the upsert itself, which is atomic) only risks a
	// slightly wrong count, never a duplicate row.
	var existing models.Device
	lookupErr := db.Select("id", "optical_kind").Where("netbox_id = ? AND vm = ?", nb_device.NetboxID, nb_device.VM).Take(&existing).Error
	if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return wrap(lookupErr)
	}
	isNew := errors.Is(lookupErr, gorm.ErrRecordNotFound)

	var device models.Device
	device.VM = nb_device.VM
	device.NetboxID = nb_device.NetboxID
	device.Name = nb_device.Name
	device.Comments = nb_device.Comments
	device.Enabled = nb_device.Enabled
	device.Manufacturer = nb_device.Manufacturer
	device.ManufacturerID = nb_device.ManufacturerID
	device.ModelName = nb_device.ModelName
	device.ModelID = nb_device.ModelID
	device.Platform = nb_device.Platform
	device.PlatformID = nb_device.PlatformID
	if mfr, err := upsertManufacturer(db, nb_device.Manufacturer, nb_device.ManufacturerID); err != nil {
		return wrap(err)
	} else if mfr.ID != 0 {
		dt, err := upsertDeviceType(db, mfr.ID, nb_device.ModelName, nb_device.ModelID, nb_device.VM)
		if err != nil {
			return wrap(err)
		}
		device.DeviceTypeID = dt.ID
	}
	if _, err := upsertPlatform(db, nb_device.Platform, nb_device.PlatformID); err != nil {
		return wrap(err)
	}
	if err := upsertDeviceRoleRef(db, nb_device.Role, nb_device.RoleID); err != nil {
		return wrap(err)
	}
	device.PrimaryIPv4 = nb_device.PrimaryIPv4
	device.PrimaryIPv4ID = nb_device.PrimaryIPv4ID
	device.PrimaryIPv6 = nb_device.PrimaryIPv6
	device.PrimaryIPv6ID = nb_device.PrimaryIPv6ID
	device.Role = nb_device.Role
	device.RoleID = nb_device.RoleID
	device.Site = nb_device.Site
	device.SiteID = nb_device.SiteID
	device.Status = nb_device.Status
	device.StartOnBoot = nb_device.StartOnBoot
	device.VCPUs = nb_device.VCPUs
	device.Memory = nb_device.Memory
	device.Disk = nb_device.Disk
	device.Latitude = nb_device.Latitude
	device.Longitude = nb_device.Longitude
	device.CfAlarmTimeperiod = nb_device.CfAlarmTimeperiod
	device.CfAlarmDestination = nb_device.CfAlarmDestination
	device.CfAlarmInterfaces = nb_device.CfAlarmInterfaces
	device.CfBackupOxidized = nb_device.CfBackupOxidized
	device.CfConnectionMethod = nb_device.CfConnectionMethod
	device.CfLocation = nb_device.CfLocation
	device.CfMonitorGrafana = nb_device.CfMonitorGrafana
	device.CfMonitorIcinga = nb_device.CfMonitorIcinga
	device.CfMonitorLibrenms = nb_device.CfMonitorLibrenms
	device.CfSource = nb_device.CfSource
	device.CfSourceID = nb_device.CfSourceID
	device.LibrenmsID = nb_device.LibrenmsID
	device.SNMPCommunity = nb_device.SNMPCommunity
	device.NetconfPort = nb_device.NetconfPort
	device.ConfigContext = models.NormalizeConfigContext(nb_device.ConfigContext)
	if err := assignVirtualChassis(db, &device, nb_device); err != nil {
		return wrap(err)
	}

	kindMaps, mapErr := optical.LoadKindMaps(db)
	if mapErr != nil {
		return wrap(mapErr)
	}
	device.OpticalKindCF = optical.NormalizeOpticalKindCF(optical.CustomFieldValue(nb_device.CustomFields, "optical_role", "optical_kind"))
	kind := optical.ResolveOpticalKind(device.OpticalKindCF, device.Role, kindMaps)
	if kind == "" {
		// Driver inventory (Open ROADM) may have set OpticalKind with no
		// NetBox CF / role map. UpdateAll would otherwise blank it.
		kind = existing.OpticalKind
	}
	device.OpticalKind = kind

	// Interfaces and tags are reconciled explicitly below; clear them
	// here so the upsert does not try to auto-persist the netbox-shaped
	// copies (which carry no factum IDs) as associations.
	device.Interfaces = nil
	device.Tags = nil

	// UpdateAll rewrites every column except the primary key and
	// CreatedAt on a conflicting row (see gorm's onConflict handling in
	// callbacks/create.go), and still bumps UpdatedAt - equivalent to the
	// old find-then-Save's "update every field" behaviour, but as a single
	// atomic statement keyed on idx_devices_netbox_id_vm rather than a
	// separate check.
	err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "netbox_id"}, {Name: "vm"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "netbox_id != 0"},
		}},
		UpdateAll: true,
	}).Create(&device).Error
	if err != nil {
		return wrap(err)
	}
	// ON CONFLICT DO UPDATE does not always fill the primary key. Interfaces
	// and tags must hang off the row that already exists.
	if device.ID == 0 {
		device.ID = existing.ID
	}
	if device.ID == 0 {
		var row models.Device
		if err := db.Select("id").Where("netbox_id = ? AND vm = ?", nb_device.NetboxID, nb_device.VM).Take(&row).Error; err != nil {
			return wrap(err)
		}
		device.ID = row.ID
	}

	if err := syncTags(db, device.ID, 0, nb_device.Tags, "device "+nb_device.Name); err != nil {
		return false, err
	}
	if err := syncInterfaces(db, device.ID, nb_device.Interfaces, dnsNames); err != nil {
		return false, err
	}

	return isNew, nil
}

// syncInterfaces creates/updates the interfaces of a device and removes any
// factum interface no longer present in nb_interfaces (along with its
// addresses and tags).
//
// Rows are matched by netbox_id first. A same-name row whose netbox id is
// not in this payload (the interface was recreated in Netbox, or Factum
// only had a local netbox_id=0 copy) is reused, because
// idx_interfaces_device_id_name forbids a second row with that name.
// Inserting on (device_id, netbox_id) alone used to fail that constraint
// with no device or interface in the error.
func syncInterfaces(db *gorm.DB, deviceID uint, nb_interfaces []netboxtool.NBInterface, dnsNames map[uint]string) error {
	deviceName := interfaceDeviceName(db, deviceID)
	return db.Transaction(func(tx *gorm.DB) error {
		return reconcileInterfaces(tx, deviceID, deviceName, nb_interfaces, dnsNames)
	})
}

func interfaceDeviceName(db *gorm.DB, deviceID uint) string {
	var name string
	if err := db.Model(&models.Device{}).Where("id = ?", deviceID).Limit(1).Pluck("name", &name).Error; err != nil || strings.TrimSpace(name) == "" {
		return fmt.Sprintf("id %d", deviceID)
	}
	return name
}

// ifaceAssign is one Netbox interface and the factum row it will update.
// existing is nil when the interface is new.
type ifaceAssign struct {
	nb       netboxtool.NBInterface
	existing *models.Interface
}

func (a ifaceAssign) identity() string {
	if a.existing == nil {
		return fmt.Sprintf("%q (netbox id %d, not in factum yet)", a.nb.Name, a.nb.NetboxID)
	}
	return fmt.Sprintf("%q (factum id %d, netbox id %d, current name %q)", a.nb.Name, a.existing.ID, a.existing.NetboxID, a.existing.Name)
}

func reconcileInterfaces(db *gorm.DB, deviceID uint, deviceName string, nb_interfaces []netboxtool.NBInterface, dnsNames map[uint]string) error {
	var existing []models.Interface
	if err := db.Where("device_id = ?", deviceID).Find(&existing).Error; err != nil {
		return fmt.Errorf("device %s: list interfaces: %w", deviceName, err)
	}
	byNetbox := make(map[uint]*models.Interface, len(existing))
	byName := make(map[string]*models.Interface, len(existing))
	for i := range existing {
		row := &existing[i]
		if row.NetboxID != 0 {
			byNetbox[row.NetboxID] = row
		}
		byName[row.Name] = row
	}

	inPayload := make(map[uint]string, len(nb_interfaces))
	for _, nb := range nb_interfaces {
		if nb.NetboxID == 0 {
			continue
		}
		if prev, ok := inPayload[nb.NetboxID]; ok {
			return fmt.Errorf("device %s: netbox id %d is used by both interface %q and %q", deviceName, nb.NetboxID, prev, nb.Name)
		}
		inPayload[nb.NetboxID] = nb.Name
	}

	assigned := make([]ifaceAssign, len(nb_interfaces))
	claimed := make(map[uint]bool, len(nb_interfaces))
	for i, nb := range nb_interfaces {
		assigned[i].nb = nb
		if nb.NetboxID == 0 {
			continue
		}
		row := byNetbox[nb.NetboxID]
		if row == nil || claimed[row.ID] {
			continue
		}
		assigned[i].existing = row
		claimed[row.ID] = true
	}
	for i, nb := range nb_interfaces {
		if assigned[i].existing != nil {
			continue
		}
		row := byName[nb.Name]
		if row == nil || claimed[row.ID] {
			continue
		}
		if row.NetboxID != 0 {
			if otherName, ok := inPayload[row.NetboxID]; ok && row.NetboxID != nb.NetboxID {
				return fmt.Errorf("device %s: interface %q (netbox id %d) collides with interface %q (factum id %d, netbox id %d, name %q), which is also in this sync",
					deviceName, nb.Name, nb.NetboxID, otherName, row.ID, row.NetboxID, row.Name)
			}
		}
		assigned[i].existing = row
		claimed[row.ID] = true
	}

	byFinalName := make(map[string]int, len(assigned))
	for i, a := range assigned {
		if prev, ok := byFinalName[a.nb.Name]; ok {
			return fmt.Errorf("device %s: interface name %q is claimed by %s and by %s",
				deviceName, a.nb.Name, assigned[prev].identity(), a.identity())
		}
		byFinalName[a.nb.Name] = i
	}

	// Drop rows this payload does not keep before renaming, so a stale
	// name is free for the interface that now owns it.
	for _, intf := range existing {
		if claimed[intf.ID] {
			continue
		}
		if err := deleteInterface(db, intf.ID); err != nil {
			return fmt.Errorf("device %s: delete interface %q (factum id %d, netbox id %d): %w", deviceName, intf.Name, intf.ID, intf.NetboxID, err)
		}
	}
	// Move renamed rows off their old names first so two interfaces can
	// swap names without tripping idx_interfaces_device_id_name.
	for _, a := range assigned {
		if a.existing == nil || a.existing.Name == a.nb.Name {
			continue
		}
		tmp := interfaceSyncTempName(a.existing.ID)
		if err := db.Model(&models.Interface{}).Where("id = ?", a.existing.ID).Update("name", tmp).Error; err != nil {
			return fmt.Errorf("device %s: rename interface %q (factum id %d, netbox id %d) out of the way of %q: %w",
				deviceName, a.existing.Name, a.existing.ID, a.existing.NetboxID, a.nb.Name, err)
		}
	}

	for _, a := range assigned {
		iface := interfaceFromNetbox(deviceID, a.nb, a.existing)
		var err error
		if iface.ID == 0 {
			err = db.Create(&iface).Error
		} else {
			err = db.Save(&iface).Error
		}
		if err != nil {
			return fmt.Errorf("device %s: save interface %q (factum id %d, netbox id %d): %w", deviceName, a.nb.Name, iface.ID, a.nb.NetboxID, err)
		}
		where := fmt.Sprintf("device %s: interface %q", deviceName, iface.Name)
		if err := syncAddresses(db, where, iface.ID, a.nb.Addresses, dnsNames); err != nil {
			return err
		}
		if err := syncTags(db, 0, iface.ID, a.nb.Tags, where); err != nil {
			return err
		}
		if role := optical.NormalizeOpticalPortRole(optical.CustomFieldValue(a.nb.CustomFields, "optical_role")); role != "" {
			if err := upsertOpticalPortRole(db, iface.ID, role); err != nil {
				return fmt.Errorf("%s: optical role %s: %w", where, role, err)
			}
		}
	}
	return nil
}

// interfaceSyncTempName is a name no operator or NetBox interface can have.
// The leading SOH (U+0001) keeps it off idx_interfaces_device_id_name while
// two rows swap names. A NUL (U+0000) would do the same in SQLite, but
// PostgreSQL rejects it in a UTF-8 column (SQLSTATE 22021).
func interfaceSyncTempName(id uint) string {
	return "\x01factum-sync-" + strconv.FormatUint(uint64(id), 10)
}

func interfaceFromNetbox(deviceID uint, nb netboxtool.NBInterface, existing *models.Interface) models.Interface {
	var iface models.Interface
	if existing != nil {
		iface = *existing
	}
	iface.DeviceID = deviceID
	iface.NetboxID = nb.NetboxID
	iface.Name = nb.Name
	iface.Description = nb.Description
	iface.Enabled = nb.Enabled
	iface.CfRole = nb.CfRole
	iface.CfAlarmTimeperiod = customFieldString(nb.CustomFields, "alarm_timeperiod")
	iface.VRF = nb.VRF
	iface.Type = nb.Type
	iface.UntaggedVLAN = nb.UntaggedVLAN
	iface.TaggedVLANs = nb.TaggedVLANs
	iface.VLANNames = nb.VLANNames
	iface.SwitchportMode = models.NetboxModeToSwitchportMode(nb.Mode)
	iface.CableID = nb.CableID
	iface.Label = nb.Label
	iface.ParentID = nb.ParentID
	iface.BridgeID = nb.BridgeID
	iface.LagID = nb.LagID
	return iface
}

// syncAddresses creates/updates the addresses of an interface, matched
// by netbox_id, and removes NetBox-synced rows no longer present in
// nb_addresses. Factum-created addresses (NetboxID=0) are left alone.
func syncAddresses(db *gorm.DB, where string, interfaceID uint, nb_addresses []netboxtool.NBAddress, dnsNames map[uint]string) error {
	var existing []models.Address
	if err := db.Where("interface_id = ?", interfaceID).Find(&existing).Error; err != nil {
		return fmt.Errorf("%s: list addresses: %w", where, err)
	}
	byNetboxID := make(map[uint]models.Address, len(existing))
	for _, addr := range existing {
		if addr.NetboxID == 0 {
			continue
		}
		byNetboxID[addr.NetboxID] = addr
	}

	seen := make(map[uint]bool, len(nb_addresses))
	for _, nb_addr := range nb_addresses {
		seen[nb_addr.NetboxID] = true

		addr := byNetboxID[nb_addr.NetboxID]
		addr.InterfaceID = interfaceID
		addr.NetboxID = nb_addr.NetboxID
		addr.Address = nb_addr.Address
		addr.VRF = nb_addr.VRF
		addr.Role = nb_addr.Role
		addr.DNSName = dnsNames[nb_addr.NetboxID]
		if p, err := netip.ParsePrefix(strings.TrimSpace(nb_addr.Address)); err == nil {
			_ = ipam.ResolveAddressPrefix(db, &addr, p, addr.VRF, nil)
		}
		if err := db.Save(&addr).Error; err != nil {
			return fmt.Errorf("%s: save address %s (vrf %s, netbox id %d): %w", where, addr.Address, vrfLabel(addr.VRF), addr.NetboxID, err)
		}
	}

	for _, addr := range existing {
		if addr.NetboxID == 0 {
			continue
		}
		if !seen[addr.NetboxID] {
			if err := db.Delete(&models.Address{}, addr.ID).Error; err != nil {
				return fmt.Errorf("%s: delete address %s (vrf %s, factum id %d, netbox id %d): %w", where, addr.Address, vrfLabel(addr.VRF), addr.ID, addr.NetboxID, err)
			}
		}
	}
	return nil
}

func vrfLabel(vrf string) string {
	if vrf == "" {
		return "global"
	}
	return vrf
}

// syncTags creates/updates tags for a device (interfaceID == 0) or an
// interface (deviceID == 0), matched by netbox_id, and removes any
// factum tag no longer present in nb_tags. Exactly one of
// deviceID/interfaceID is non-zero; the unused side is stored as SQL
// NULL (see models.Tag), so it must be queried/set as NULL, not 0.
func syncTags(db *gorm.DB, deviceID, interfaceID uint, nb_tags []netboxtool.NBTag, where string) error {
	var existing []models.Tag
	q := db
	if deviceID != 0 {
		q = q.Where("device_id = ? AND interface_id IS NULL", deviceID)
	} else {
		q = q.Where("interface_id = ? AND device_id IS NULL", interfaceID)
	}
	if err := q.Find(&existing).Error; err != nil {
		return fmt.Errorf("%s: list tags: %w", where, err)
	}
	byNetboxID := make(map[uint]models.Tag, len(existing))
	for _, tag := range existing {
		byNetboxID[tag.NetboxID] = tag
	}

	seen := make(map[uint]bool, len(nb_tags))
	for _, nb_tag := range nb_tags {
		seen[nb_tag.NetboxID] = true

		tag := byNetboxID[nb_tag.NetboxID]
		if deviceID != 0 {
			tag.DeviceID = &deviceID
			tag.InterfaceID = nil
		} else {
			tag.InterfaceID = &interfaceID
			tag.DeviceID = nil
		}
		tag.NetboxID = nb_tag.NetboxID
		tag.Name = nb_tag.Name
		if err := db.Save(&tag).Error; err != nil {
			return fmt.Errorf("%s: save tag %q (netbox id %d): %w", where, tag.Name, tag.NetboxID, err)
		}
	}

	for _, tag := range existing {
		if !seen[tag.NetboxID] {
			if err := db.Delete(&models.Tag{}, tag.ID).Error; err != nil {
				return fmt.Errorf("%s: delete tag %q (factum id %d, netbox id %d): %w", where, tag.Name, tag.ID, tag.NetboxID, err)
			}
		}
	}
	return nil
}

// upsertOpticalPortRole writes OpticalPort.Role from the NetBox
// optical_role custom field without touching freq_hz / notes the GUI set.
func upsertOpticalPortRole(db *gorm.DB, interfaceID uint, role string) error {
	var port models.OpticalPort
	err := db.Where("interface_id = ?", interfaceID).First(&port).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return db.Create(&models.OpticalPort{InterfaceID: interfaceID, Role: role}).Error
	}
	if err != nil {
		return err
	}
	if port.Role == role {
		return nil
	}
	return db.Model(&port).Update("role", role).Error
}

// DeleteFactumInterface removes a factum interfaces row together with its
// addresses, tags, cables, and optical rows. GUI interface refresh calls
// this after deleting the matching Netbox object (or when the factum row
// had no Netbox ID).
func DeleteFactumInterface(db *gorm.DB, interfaceID uint) error {
	return deleteInterface(db, interfaceID)
}

// deleteInterface removes an interface together with its addresses, tags
// and any Connection referencing it as either end - a single-device sync
// (e.g. the Netbox webhook) never runs syncCables (that's fullSync-gated),
// so a stale Connection row pointing at this interface would otherwise
// outlive it until the next full sync.
func deleteInterface(db *gorm.DB, interfaceID uint) error {
	if err := db.Where("interface_id = ?", interfaceID).Delete(&models.Address{}).Error; err != nil {
		return err
	}
	if err := db.Where("interface_id = ?", interfaceID).Delete(&models.Tag{}).Error; err != nil {
		return err
	}
	if err := db.Where("interface_a_id = ? OR interface_b_id = ?", interfaceID, interfaceID).Delete(&models.Connection{}).Error; err != nil {
		return err
	}
	if err := db.Where("interface_id = ?", interfaceID).Delete(&models.OpticalPort{}).Error; err != nil {
		return err
	}
	if err := db.Where("interface_a_id = ? OR interface_b_id = ?", interfaceID, interfaceID).Delete(&models.OpticalXConnect{}).Error; err != nil {
		return err
	}
	_ = optical.MarkStaleByInterface(db, interfaceID)
	return db.Delete(&models.Interface{}, interfaceID).Error
}

// deleteDevice removes a device together with its interfaces (and their
// addresses, tags and connections — see deleteInterface) and device-level
// tags. Shared by full-sync cleanup and the webhook's single-object delete.
func deleteDevice(db *gorm.DB, device models.Device) error {
	if err := detachConfigDevice(db, device.ID); err != nil {
		return err
	}
	var interfaces []models.Interface
	if err := db.Where("device_id = ?", device.ID).Find(&interfaces).Error; err != nil {
		return err
	}
	for _, intf := range interfaces {
		if err := deleteInterface(db, intf.ID); err != nil {
			return err
		}
	}
	if err := db.Where("device_id = ?", device.ID).Delete(&models.Tag{}).Error; err != nil {
		return err
	}
	if err := db.Where("device_id = ?", device.ID).Delete(&models.JournalEntry{}).Error; err != nil {
		return err
	}
	if err := db.Where("object_kind = ? AND object_id = ?", models.AttachmentDevice, device.ID).Delete(&models.ImageAttachment{}).Error; err != nil {
		return err
	}
	return db.Delete(&models.Device{}, device.ID).Error
}

// DeleteDeviceByNetboxID removes one netbox-sourced device (or VM) by its
// Netbox primary key. Used by the webhook delete path: Netbox has already
// removed the object, so it cannot be re-fetched and upserted. Returns 1 if
// a row was deleted, 0 if none matched (already gone, or cf_source !=
// "netbox" — matching deleteMissingDevices' guard). vm must match the
// object's table: Netbox's dcim.Device and virtualization.VirtualMachine
// IDs are independent sequences, so a device and a VM can share a NetboxID.
func DeleteDeviceByNetboxID(db *gorm.DB, netboxID uint, vm bool) (int, error) {
	var device models.Device
	err := db.Where("cf_source = ? AND vm = ? AND netbox_id = ?", "netbox", vm, netboxID).
		First(&device).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := deleteDevice(db, device); err != nil {
		return 0, err
	}
	return 1, nil
}

// deleteMissingDevices removes netbox-sourced devices/VMs no longer present
// in Netbox. Physical devices and VMs are checked against their own synced-ID
// list (rather than one combined list) since Netbox's dcim.Device and
// virtualization.VirtualMachine tables have independent ID sequences, and a
// device and a VM can share the same NetboxID.
//
// An empty synced-ID list means Netbox returned none of that type, so
// every local netbox-sourced row of that type is stale. GORM's NOT IN
// with an empty slice never matches, so that case has no netbox_id
// predicate.
func deleteMissingDevices(db *gorm.DB, syncedDeviceIDs, syncedVMIDs []uint) (int, error) {
	stale, err := staleNetboxDevices(db, false, syncedDeviceIDs)
	if err != nil {
		return 0, err
	}
	vms, err := staleNetboxDevices(db, true, syncedVMIDs)
	if err != nil {
		return 0, err
	}
	stale = append(stale, vms...)

	for _, device := range stale {
		if err := deleteDevice(db, device); err != nil {
			return 0, err
		}
	}

	return len(stale), nil
}

func staleNetboxDevices(db *gorm.DB, vm bool, syncedIDs []uint) ([]models.Device, error) {
	var stale []models.Device
	q := db.Where("cf_source = ? AND vm = ?", "netbox", vm)
	if len(syncedIDs) > 0 {
		q = q.Where("netbox_id NOT IN ?", syncedIDs)
	}
	err := q.Find(&stale).Error
	return stale, err
}
