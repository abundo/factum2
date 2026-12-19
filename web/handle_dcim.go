package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/optical"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

// --------------------------------------------------------------------------
//
//	API
//
// --------------------------------------------------------------------------

// fetchDeviceList loads devices without their interfaces/addresses, for the
// device list view which doesn't render them.
func fetchDeviceList(ctx context.Context, DB *gorm.DB) ([]models.Device, error) {
	items, err := gorm.G[models.Device](DB).Order("Name").Find(ctx)
	if err != nil {
		return nil, err
	}
	if err := attachVirtualChassis(ctx, DB, items); err != nil {
		return nil, err
	}
	return items, nil
}

// fetchDevices loads devices (optionally filtered to ids), with their
// interfaces and addresses assembled via separate flat queries rather than
// a preload join, which produced huge row-multiplying joins for devices
// with many interfaces/addresses.
func fetchDevices(ctx context.Context, DB *gorm.DB, ids []uint) ([]models.Device, error) {
	q := gorm.G[models.Device](DB).Order("Name")
	if len(ids) > 0 {
		q = q.Where("id IN ?", ids)
	}
	items, err := q.Find(ctx)
	if err != nil {
		return nil, err
	}

	deviceIDs := make([]uint, len(items))
	for i, tmp := range items {
		deviceIDs[i] = tmp.ID
	}

	interfaces, err := gorm.G[models.Interface](DB).Where("device_id IN ?", deviceIDs).Find(ctx)
	if err != nil {
		return nil, err
	}

	interfaceIDs := make([]uint, len(interfaces))
	for i, tmp := range interfaces {
		interfaceIDs[i] = tmp.ID
	}

	addresses, err := gorm.G[models.Address](DB).Where("interface_id IN ?", interfaceIDs).Find(ctx)
	if err != nil {
		return nil, err
	}

	var opticalPorts []models.OpticalPort
	if len(interfaceIDs) > 0 {
		opticalPorts, err = gorm.G[models.OpticalPort](DB).Where("interface_id IN ?", interfaceIDs).Find(ctx)
		if err != nil {
			return nil, err
		}
	}
	portByIface := make(map[uint]models.OpticalPort, len(opticalPorts))
	for _, p := range opticalPorts {
		portByIface[p.InterfaceID] = p
	}

	addressesByInterfaceID := make(map[uint][]models.Address, len(interfaces))
	for _, addr := range addresses {
		addressesByInterfaceID[addr.InterfaceID] = append(addressesByInterfaceID[addr.InterfaceID], addr)
	}

	var epRows []models.ServiceEndpoint
	if len(interfaceIDs) > 0 {
		epRows, err = gorm.G[models.ServiceEndpoint](DB).
			Where("interface_id IN ?", interfaceIDs).
			Find(ctx)
		if err != nil {
			return nil, err
		}
	}
	svcIDs := make([]uint, 0, len(epRows))
	seenSvc := map[uint]bool{}
	for _, ep := range epRows {
		if seenSvc[ep.ServiceID] {
			continue
		}
		seenSvc[ep.ServiceID] = true
		svcIDs = append(svcIDs, ep.ServiceID)
	}
	var services []models.Service
	if len(svcIDs) > 0 {
		services, err = gorm.G[models.Service](DB).Where("id IN ?", svcIDs).Find(ctx)
		if err != nil {
			return nil, err
		}
	}

	// ServiceEndpoint.InterfaceID is the physical port. Once provisioned,
	// the real termination is the per-VLAN subinterface ("<parent>.<vlan>")
	// recorded in Fields.subinterface_netbox_id - hang the Services button
	// on that subinterface when it exists, not on the parent physical port.
	ifaceByID := make(map[uint]models.Interface, len(interfaces))
	ifaceIDByNetboxID := make(map[uint]uint, len(interfaces))
	ifaceIDByDeviceAndName := make(map[string]uint, len(interfaces))
	for _, iface := range interfaces {
		ifaceByID[iface.ID] = iface
		if iface.NetboxID != 0 {
			ifaceIDByNetboxID[iface.NetboxID] = iface.ID
		}
		ifaceIDByDeviceAndName[fmt.Sprintf("%d\x00%s", iface.DeviceID, iface.Name)] = iface.ID
	}

	resolveServiceInterfaceID := func(physicalID, subNetboxID uint, vlan int) uint {
		if physicalID == 0 {
			return 0
		}
		if subNetboxID != 0 {
			if id, ok := ifaceIDByNetboxID[subNetboxID]; ok {
				return id
			}
		}
		if vlan > 0 {
			if phys, ok := ifaceByID[physicalID]; ok {
				key := fmt.Sprintf("%d\x00%s.%d", phys.DeviceID, phys.Name, vlan)
				if id, ok := ifaceIDByDeviceAndName[key]; ok {
					return id
				}
			}
		}
		return physicalID
	}

	var hopRows []models.ServiceHop
	if len(interfaceIDs) > 0 {
		hopRows, _ = gorm.G[models.ServiceHop](DB).
			Where("kind = ? AND interface_id IN ?", models.HopInterface, interfaceIDs).
			Find(ctx)
	}
	hopServiceIDs := make([]uint, 0, len(hopRows))
	for _, h := range hopRows {
		hopServiceIDs = append(hopServiceIDs, h.ServiceID)
	}
	if len(hopServiceIDs) > 0 {
		hopSvcs, err := gorm.G[models.Service](DB).Where("id IN ?", hopServiceIDs).Find(ctx)
		if err == nil {
			services = append(services, hopSvcs...)
		}
	}

	svcByID := make(map[uint]models.Service, len(services))
	for _, svc := range services {
		svcByID[svc.ID] = svc
	}
	servicesByInterfaceID := make(map[uint][]models.InterfaceServiceRef, len(epRows))
	for _, ep := range epRows {
		svc, ok := svcByID[ep.ServiceID]
		if !ok {
			continue
		}
		sub, _ := cfgmgmt.NetboxIDsFromFields(ep.Fields)
		id := resolveServiceInterfaceID(ep.InterfaceID, sub, cfgmgmt.VLANFromFields(ep.Fields))
		if id == 0 {
			continue
		}
		ref := models.InterfaceServiceRef{ID: svc.ID, ServiceID: svc.ServiceID}
		servicesByInterfaceID[id] = append(servicesByInterfaceID[id], ref)
	}
	for _, h := range hopRows {
		if h.InterfaceID == nil {
			continue
		}
		svc, ok := svcByID[h.ServiceID]
		if !ok {
			continue
		}
		ref := models.InterfaceServiceRef{ID: svc.ID, ServiceID: svc.ServiceID}
		servicesByInterfaceID[*h.InterfaceID] = append(servicesByInterfaceID[*h.InterfaceID], ref)
	}

	interfacesByDeviceID := make(map[uint][]models.Interface, len(items))
	for _, iface := range interfaces {
		iface.Addresses = addressesByInterfaceID[iface.ID]
		iface.Services = servicesByInterfaceID[iface.ID]
		if p, ok := portByIface[iface.ID]; ok {
			cp := p
			iface.Optical = &cp
		}
		interfacesByDeviceID[iface.DeviceID] = append(interfacesByDeviceID[iface.DeviceID], iface)
	}

	for i := range items {
		items[i].Interfaces = interfacesByDeviceID[items[i].ID]
	}
	if err := attachVirtualChassis(ctx, DB, items); err != nil {
		return nil, err
	}
	return items, nil
}

// attachVirtualChassis fills Device.VirtualChassis from the chassis rows.
// The NetBox master is the shelf controller. Every other member is a degree.
func attachVirtualChassis(ctx context.Context, DB *gorm.DB, devices []models.Device) error {
	ids := make([]uint, 0)
	seen := map[uint]struct{}{}
	for _, device := range devices {
		if device.VirtualChassisID == 0 {
			continue
		}
		if _, ok := seen[device.VirtualChassisID]; ok {
			continue
		}
		seen[device.VirtualChassisID] = struct{}{}
		ids = append(ids, device.VirtualChassisID)
	}
	if len(ids) == 0 {
		return nil
	}
	chassis, err := gorm.G[models.VirtualChassis](DB).Where("id IN ?", ids).Find(ctx)
	if err != nil {
		return err
	}
	byID := make(map[uint]models.VirtualChassis, len(chassis))
	for _, row := range chassis {
		byID[row.ID] = row
	}
	var memberRows []models.Device
	if err := DB.WithContext(ctx).
		Select("id", "name", "virtual_chassis_id", "vc_position").
		Where("virtual_chassis_id IN ?", ids).
		Find(&memberRows).Error; err != nil {
		return err
	}
	grouped := make(map[uint][]models.VirtualChassisMember, len(ids))
	for _, member := range memberRows {
		row, ok := byID[member.VirtualChassisID]
		if !ok {
			continue
		}
		master := row.MasterDeviceID != 0 && row.MasterDeviceID == member.ID
		kind := models.VCMemberDegree
		if master {
			kind = models.VCMemberController
		}
		grouped[member.VirtualChassisID] = append(grouped[member.VirtualChassisID], models.VirtualChassisMember{
			DeviceID: member.ID,
			Name:     member.Name,
			Position: member.VCPosition,
			Master:   master,
			Member:   kind,
		})
	}
	for id, members := range grouped {
		sort.Slice(members, func(i, j int) bool {
			if members[i].Master != members[j].Master {
				return members[i].Master
			}
			if members[i].Position != members[j].Position {
				return members[i].Position < members[j].Position
			}
			return members[i].Name < members[j].Name
		})
		grouped[id] = members
	}
	for i := range devices {
		row, ok := byID[devices[i].VirtualChassisID]
		if !ok {
			continue
		}
		master := row.MasterDeviceID != 0 && row.MasterDeviceID == devices[i].ID
		kind := models.VCMemberDegree
		if master {
			kind = models.VCMemberController
		}
		devices[i].VirtualChassis = &models.VirtualChassisRef{
			ID:       row.ID,
			NetboxID: row.NetboxID,
			Name:     row.Name,
			Domain:   row.Domain,
			Master:   master,
			Member:   kind,
			Members:  grouped[row.ID],
		}
	}
	return nil
}

// Fetch all devices. Default is the shallow list (no nested
// interfaces/addresses) used by the device-list UI. ?include=interfaces
// loads the full snapshot instead - DNS sync (internal/factum.GetDevicesWithInterfaces)
// needs per-interface addresses and cannot use the shallow list.
func (ctrl *Controller) ApiGetDevices(c *echo.Context) error {
	ctx := c.Request().Context()
	var (
		items []models.Device
		err   error
	)
	if c.QueryParam("include") == "interfaces" {
		items, err = fetchDevices(ctx, ctrl.DB, nil)
	} else {
		items, err = fetchDeviceList(ctx, ctrl.DB)
	}
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"message": err.Error()})
	}
	return c.JSON(http.StatusOK, items)
}

// ConnectionListDTO is a cable for typeahead pickers (maintenance fibers).
type ConnectionListDTO struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

func connectionDisplayName(deviceA, ifaceA, deviceB, ifaceB, label string) string {
	left := strings.TrimSpace(deviceA + " " + ifaceA)
	right := strings.TrimSpace(deviceB + " " + ifaceB)
	name := left + " ↔ " + right
	if label != "" {
		name += " (" + label + ")"
	}
	return name
}

func (ctrl *Controller) ApiGetConnections(c *echo.Context) error {
	ctx := c.Request().Context()
	conns, err := gorm.G[models.Connection](ctrl.DB).Find(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if len(conns) == 0 {
		return c.JSON(http.StatusOK, []ConnectionListDTO{})
	}
	deviceIDs := make([]uint, 0, len(conns)*2)
	ifaceIDs := make([]uint, 0, len(conns)*2)
	for _, conn := range conns {
		deviceIDs = append(deviceIDs, conn.DeviceAID, conn.DeviceBID)
		ifaceIDs = append(ifaceIDs, conn.InterfaceAID, conn.InterfaceBID)
	}
	devices, err := gorm.G[models.Device](ctrl.DB).Where("id IN ?", deviceIDs).Find(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	ifaces, err := gorm.G[models.Interface](ctrl.DB).Where("id IN ?", ifaceIDs).Find(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	deviceName := make(map[uint]string, len(devices))
	for _, d := range devices {
		deviceName[d.ID] = d.Name
	}
	ifaceName := make(map[uint]string, len(ifaces))
	for _, i := range ifaces {
		ifaceName[i.ID] = i.Name
	}
	out := make([]ConnectionListDTO, 0, len(conns))
	for _, conn := range conns {
		out = append(out, ConnectionListDTO{
			ID: conn.ID,
			Name: connectionDisplayName(
				deviceName[conn.DeviceAID], ifaceName[conn.InterfaceAID],
				deviceName[conn.DeviceBID], ifaceName[conn.InterfaceBID],
				conn.Label,
			),
		})
	}
	return c.JSON(http.StatusOK, out)
}

// ApiGetDeviceByName returns the device with a given name as a one-element
// array (empty if there's no such device), not as a bare object - the same
// shape as /api/device, so internal/factum.FactumClient parses both with the
// same []*models.Device. Used by tools that only know a device by name and
// have no access to the primary's Postgres (currently factum2-driver-cli, via
// internal/drivers.NewDriverName).
func (ctrl *Controller) ApiGetDeviceByName(c *echo.Context) error {
	ctx := c.Request().Context()
	name := c.Param("name")

	matches, err := gorm.G[models.Device](ctrl.DB).Where("name = ?", name).Find(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if len(matches) == 0 {
		return c.JSON(http.StatusOK, []models.Device{})
	}

	ids := make([]uint, len(matches))
	for i, device := range matches {
		ids[i] = device.ID
	}
	items, err := fetchDevices(ctx, ctrl.DB, ids)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, items)
}

func (ctrl *Controller) ApiGetDeviceByID(c *echo.Context) error {
	// data := ctrl.GetUser(c)
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}

	items, err := fetchDevices(c.Request().Context(), ctrl.DB, []uint{id})
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}
	if len(items) == 0 {
		return c.JSON(http.StatusNotFound, map[string]any{"message": "item not found"})
	}
	return c.JSON(http.StatusOK, items[0])
}

func (ctrl *Controller) ApiDeviceImpact(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}
	return ctrl.writeDeviceImpact(c, id)
}

// ApiDeviceImpactByName is GET /api/device/name/:name/impact. The Icinga
// notifier knows the host by name, not by factum id, and the hub allowlist
// permits this path (not /device/:id/impact).
func (ctrl *Controller) ApiDeviceImpactByName(c *echo.Context) error {
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "device not found"})
	}
	matches, err := gorm.G[models.Device](ctrl.DB).Where("name = ?", name).Order("id").Limit(1).Find(c.Request().Context())
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if len(matches) == 0 {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "device not found"})
	}
	return ctrl.writeDeviceImpact(c, matches[0].ID)
}

func (ctrl *Controller) writeDeviceImpact(c *echo.Context, id uint) error {
	out, err := optical.DeviceDownImpact(ctrl.DB, id)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, out)
}

func isLocalDevice(d models.Device) bool {
	return d.NetboxID == 0 && d.CfSource != "netbox"
}

func catalogSourceNetbox(source string) bool {
	return source == "netbox"
}

func applyOptionalBool(dst *bool, src *bool) {
	if src != nil {
		*dst = *src
	}
}

func applyDeviceWrite(db *gorm.DB, device *models.Device, dto models.DeviceCreateDTO) error {
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "name is required")
	}
	status := strings.TrimSpace(dto.Status)
	if status == "" {
		status = "active"
	}
	kind := strings.ToLower(strings.TrimSpace(dto.OpticalKind))
	if kind != "" {
		if alias, ok := models.OpticalKindAliases[kind]; ok {
			kind = alias
		}
		if !models.IsOpticalKind(kind) {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid optical_kind")
		}
	}
	device.Name = name
	device.Comments = strings.TrimSpace(dto.Comments)
	device.Description = strings.TrimSpace(dto.Description)
	device.Tenant = strings.TrimSpace(dto.Tenant)
	device.Serial = strings.TrimSpace(dto.Serial)
	if device.VM {
		device.AssetTag = ""
		device.Airflow = ""
		device.ClusterName = strings.TrimSpace(dto.ClusterName)
		device.ClusterType = strings.TrimSpace(dto.ClusterType)
		device.ClusterGroup = strings.TrimSpace(dto.ClusterGroup)
		device.HostDeviceID = dto.HostDeviceID
		device.HostName = ""
		if dto.HostDeviceID != 0 {
			var host models.Device
			if err := db.Select("id", "name", "vm").First(&host, dto.HostDeviceID).Error; err != nil {
				return echo.NewHTTPError(http.StatusBadRequest, "host device not found")
			}
			if host.VM {
				return echo.NewHTTPError(http.StatusBadRequest, "a virtual machine cannot host another virtual machine")
			}
			device.HostName = host.Name
		}
	} else {
		device.AssetTag = strings.TrimSpace(dto.AssetTag)
		device.Airflow = strings.TrimSpace(dto.Airflow)
		device.ClusterName = ""
		device.ClusterType = ""
		device.ClusterGroup = ""
		device.ClusterNetboxID = 0
		device.HostDeviceID = 0
		device.HostNetboxID = 0
		device.HostName = ""
	}
	if dto.Enabled != nil {
		device.Enabled = *dto.Enabled
	} else if device.ID == 0 {
		device.Enabled = true
	}
	if device.ID != 0 {
		if dto.VM != nil && *dto.VM != device.VM {
			return echo.NewHTTPError(http.StatusBadRequest, "a device cannot change between a virtual machine and a physical device")
		}
	} else if dto.VM != nil {
		device.VM = *dto.VM
	}
	var typePlatform uint
	if device.VM {
		if dto.DeviceTypeID != 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "a virtual machine has no device type")
		}
		device.Manufacturer = ""
		device.ManufacturerID = 0
		device.ModelName = ""
		device.ModelID = 0
		device.DeviceTypeID = 0
	} else {
		if dto.DeviceTypeID == 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "device_type_id is required")
		}
		var dt models.DeviceType
		if err := db.First(&dt, dto.DeviceTypeID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "device type not found")
		}
		var mfr models.Manufacturer
		if err := db.First(&mfr, dt.ManufacturerID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "manufacturer not found")
		}
		device.Manufacturer = mfr.Name
		device.ModelName = dt.Model
		device.DeviceTypeID = dt.ID
		typePlatform = dt.PlatformID
	}
	if err := applyVMResources(device, dto); err != nil {
		return err
	}
	if err := applyDeviceSite(db, device, dto); err != nil {
		return err
	}
	device.Role = strings.TrimSpace(dto.Role)
	device.Status = status
	device.CfLocation = strings.TrimSpace(dto.CfLocation)
	applyOptionalBool(&device.CfMonitorIcinga, dto.CfMonitorIcinga)
	applyOptionalBool(&device.CfMonitorLibrenms, dto.CfMonitorLibrenms)
	applyOptionalBool(&device.CfMonitorGrafana, dto.CfMonitorGrafana)
	applyOptionalBool(&device.CfBackupOxidized, dto.CfBackupOxidized)
	applyOptionalBool(&device.CfAlarmInterfaces, dto.CfAlarmInterfaces)
	device.CfAlarmTimeperiod = strings.TrimSpace(dto.CfAlarmTimeperiod)
	device.CfAlarmDestination = strings.TrimSpace(dto.CfAlarmDestination)
	device.SNMPCommunity = strings.TrimSpace(dto.SNMPCommunity)
	if dto.NetconfPort < 0 || dto.NetconfPort > 65535 {
		return echo.NewHTTPError(http.StatusBadRequest, "netconf_port must be 0 through 65535")
	}
	device.NetconfPort = dto.NetconfPort
	device.ConfigContext = models.NormalizeConfigContext(dto.ConfigContext)
	device.OpticalKind = kind
	platformID := dto.PlatformID
	if platformID == 0 {
		platformID = typePlatform
	}
	device.PlatformID = 0
	device.Platform = ""
	if platformID != 0 {
		var plat models.Platform
		if err := db.First(&plat, platformID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "platform not found")
		}
		device.PlatformID = plat.ID
		device.Platform = plat.Slug
	}
	return nil
}

func applyVMResources(device *models.Device, dto models.DeviceCreateDTO) error {
	if !device.VM {
		device.StartOnBoot = ""
		device.VCPUs = 0
		device.Memory = 0
		device.Disk = 0
		return nil
	}
	boot := device.StartOnBoot
	if boot == "" {
		boot = "off"
	}
	if dto.StartOnBoot != nil {
		boot = strings.ToLower(strings.TrimSpace(*dto.StartOnBoot))
		if boot == "" {
			boot = "off"
		}
	}
	switch boot {
	case "on", "off", "laststate":
	default:
		return echo.NewHTTPError(http.StatusBadRequest, "start_on_boot must be on, off, or laststate")
	}
	device.StartOnBoot = boot
	if dto.VCPUs != nil {
		if *dto.VCPUs < 0 || *dto.VCPUs >= 10000 {
			return echo.NewHTTPError(http.StatusBadRequest, "vcpus must be greater than 0 and less than 10000")
		}
		device.VCPUs = math.Round(*dto.VCPUs*100) / 100
	}
	if dto.Memory != nil {
		if *dto.Memory < 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "memory must be zero or a number of megabytes")
		}
		device.Memory = *dto.Memory
	}
	if dto.Disk != nil {
		if *dto.Disk < 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "disk must be zero or a number of megabytes")
		}
		device.Disk = *dto.Disk
	}
	return nil
}

func applyDeviceSite(db *gorm.DB, device *models.Device, dto models.DeviceCreateDTO) error {
	if dto.SiteID != 0 {
		var site models.Site
		if err := db.First(&site, dto.SiteID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "site not found")
		}
		device.SiteID = site.ID
		device.Site = site.Name
		return nil
	}
	name := strings.TrimSpace(dto.Site)
	if name == "" {
		device.SiteID = 0
		device.Site = ""
		return nil
	}
	var site models.Site
	if err := db.Where("LOWER(name) = LOWER(?)", name).First(&site).Error; err == nil {
		device.SiteID = site.ID
		device.Site = site.Name
		return nil
	}
	device.SiteID = 0
	device.Site = name
	return nil
}

func httpErrorJSON(c *echo.Context, err error) error {
	var he *echo.HTTPError
	if errors.As(err, &he) {
		msg := he.Message
		if msg == "" {
			msg = he.Error()
		}
		return c.JSON(he.Code, map[string]any{"error": msg})
	}
	return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
}

// ApiDeviceCreate inserts a device and copies its device-type interface
// templates. Addresses in dto.Interfaces are assigned onto those ports.
// CreateInNetbox also creates the device in NetBox and stamps the NetBox
// ids; a NetBox failure rolls the Factum row back.
func (ctrl *Controller) ApiDeviceCreate(c *echo.Context) error {
	var dto models.DeviceCreateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	device := models.Device{CfSource: "factum"}
	if err := applyDeviceWrite(ctrl.DB, &device, dto); err != nil {
		return httpErrorJSON(c, err)
	}
	var nb *netboxtool.NetboxClient
	if dto.CreateInNetbox {
		// Open the client before the transaction. The test database allows
		// one connection, and reading settings inside the transaction deadlocks.
		var err error
		nb, err = ctrl.netboxClientIfConfigured()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		if nb == nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "NetBox is not configured"})
		}
	}
	err := ctrl.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&device).Error; err != nil {
			return err
		}
		if err := instantiateDeviceTypeInterfaces(tx, device.ID, device.DeviceTypeID); err != nil {
			return err
		}
		if err := applyCreatedInterfaceAddresses(tx, device.ID, dto.Interfaces); err != nil {
			return err
		}
		if err := tx.First(&device, device.ID).Error; err != nil {
			return err
		}
		if nb != nil {
			if err := pushCreatedDeviceToNetbox(tx, nb, &device); err != nil {
				return err
			}
			if err := tx.First(&device, device.ID).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return httpErrorJSON(c, err)
	}
	return c.JSON(http.StatusCreated, device)
}

// ApiDeviceUpdate edits a device. A NetBox device is patched there before
// the Factum row changes. CreateInNetbox on a still-local device publishes
// it after the Factum save.
func (ctrl *Controller) ApiDeviceUpdate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var existing models.Device
	if err := ctrl.DB.First(&existing, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.DeviceCreateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	publish := dto.CreateInNetbox && isLocalDevice(existing)
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	var nb *netboxtool.NetboxClient
	if netboxConfigured(settings) && (!isLocalDevice(existing) || publish) {
		nb, err = ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox devices cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
	}
	if err := applyDeviceWrite(ctrl.DB, &existing, dto); err != nil {
		return httpErrorJSON(c, err)
	}
	if nb != nil && !isLocalDevice(existing) {
		if err := pushDeviceUpdate(ctrl.DB, nb, &existing); err != nil {
			return httpErrorJSON(c, err)
		}
	}
	if err := ctrl.DB.Save(&existing).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if publish {
		if err := pushCreatedDeviceToNetbox(ctrl.DB, nb, &existing); err != nil {
			return httpErrorJSON(c, err)
		}
	}
	if err := instantiateDeviceTypeInterfaces(ctrl.DB, existing.ID, existing.DeviceTypeID); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	items, err := fetchDevices(c.Request().Context(), ctrl.DB, []uint{existing.ID})
	if err != nil || len(items) == 0 {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": "device not found"})
	}
	return c.JSON(http.StatusOK, items[0])
}

// ApiDeviceDelete removes a Factum-local device. NetBox-synced rows are
// rejected — they would come back on the next sync.
func (ctrl *Controller) ApiDeviceDelete(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var existing models.Device
	if err := ctrl.DB.First(&existing, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if !isLocalDevice(existing) {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox devices cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if existing.NetboxID != 0 {
			var delErr error
			if existing.VM {
				delErr = nb.DeleteVM(int(existing.NetboxID))
			} else {
				delErr = nb.DeleteDevice(int(existing.NetboxID))
			}
			if delErr != nil {
				return netboxUpstream(c, delErr)
			}
		}
	}
	var ifaces []models.Interface
	if err := ctrl.DB.Where("device_id = ?", existing.ID).Find(&ifaces).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if len(ifaces) > 0 {
		ifaceIDs := make([]uint, len(ifaces))
		for i, iface := range ifaces {
			ifaceIDs[i] = iface.ID
		}
		if err := ctrl.DB.Where("interface_id IN ?", ifaceIDs).Delete(&models.Address{}).Error; err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		if err := ctrl.DB.Where("interface_a_id IN ? OR interface_b_id IN ?", ifaceIDs, ifaceIDs).Delete(&models.Connection{}).Error; err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
	}
	if err := ctrl.DB.Where("device_id = ?", existing.ID).Delete(&models.Interface{}).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if err := ctrl.DB.Delete(&existing).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) guardFactumCatalog(kind string, next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		id, err := echo.PathParam[uint](c, "id")
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
		}
		var source string
		var loadErr error
		switch kind {
		case "manufacturer":
			var row models.Manufacturer
			loadErr = ctrl.DB.Select("source").First(&row, id).Error
			source = row.Source
		case "device type":
			var row models.DeviceType
			loadErr = ctrl.DB.Select("source").First(&row, id).Error
			source = row.Source
		case "platform":
			var row models.Platform
			loadErr = ctrl.DB.Select("source").First(&row, id).Error
			source = row.Source
		case "interface type":
			var row models.InterfaceType
			loadErr = ctrl.DB.Select("source").First(&row, id).Error
			source = row.Source
		case "alarm timeperiod":
			var row models.AlarmTimeperiodChoice
			loadErr = ctrl.DB.Select("source").First(&row, id).Error
			source = row.Source
		default:
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": "unknown catalog kind"})
		}
		if loadErr != nil {
			if errors.Is(loadErr, gorm.ErrRecordNotFound) {
				return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
			}
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": loadErr.Error()})
		}
		if catalogSourceNetbox(source) {
			return c.JSON(http.StatusForbidden, map[string]any{
				"error": kind + "s synced from NetBox cannot be edited here",
			})
		}
		return next(c)
	}
}

func instantiateDeviceTypeInterfaces(db *gorm.DB, deviceID, deviceTypeID uint) error {
	if deviceID == 0 || deviceTypeID == 0 {
		return nil
	}
	var tmpls []models.InterfaceTemplate
	if err := db.Where("device_type_id = ?", deviceTypeID).Find(&tmpls).Error; err != nil {
		return err
	}
	for _, tmpl := range tmpls {
		if err := ensureDeviceInterfaceFromTemplate(db, deviceID, tmpl); err != nil {
			return err
		}
	}
	return nil
}

func ensureDeviceInterfaceFromTemplate(db *gorm.DB, deviceID uint, tmpl models.InterfaceTemplate) error {
	var n int64
	if err := db.Model(&models.Interface{}).Where("device_id = ? AND name = ?", deviceID, tmpl.Name).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	typ := strings.TrimSpace(tmpl.Type)
	if typ == "" {
		typ = "other"
	}
	iface := models.Interface{
		DeviceID:          deviceID,
		Name:              tmpl.Name,
		Type:              typ,
		Label:             tmpl.Label,
		Description:       tmpl.Description,
		CfAlarmTimeperiod: strings.TrimSpace(tmpl.AlarmTimeperiod),
		Enabled:           true,
	}
	return db.Create(&iface).Error
}

func applyInterfaceTemplateToLocalDevices(db *gorm.DB, tmpl models.InterfaceTemplate) error {
	var devices []models.Device
	if err := db.Where("device_type_id = ?", tmpl.DeviceTypeID).Find(&devices).Error; err != nil {
		return err
	}
	for _, d := range devices {
		if !isLocalDevice(d) {
			continue
		}
		if err := ensureDeviceInterfaceFromTemplate(db, d.ID, tmpl); err != nil {
			return err
		}
	}
	return nil
}

type DCIMInterfaceDTO struct {
	ID          uint   `json:"id"`
	DeviceID    uint   `json:"device_id"`
	DeviceName  string `json:"device_name"`
	Site        string `json:"site"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	VRF         string `json:"vrf"`
	NetboxID    uint   `json:"netbox_id"`
	Source      string `json:"source"`
}

func interfaceSource(netboxID uint) string {
	if netboxID != 0 {
		return "netbox"
	}
	return "factum"
}

type DCIMInterfaceListDTO struct {
	Items  []DCIMInterfaceDTO `json:"items"`
	Total  int64              `json:"total"`
	Limit  int                `json:"limit"`
	Offset int                `json:"offset"`
}

func parseListLimitOffset(c *echo.Context, defaultLimit, maxLimit int) (limit, offset int) {
	limit = defaultLimit
	if v := strings.TrimSpace(c.QueryParam("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	if v := strings.TrimSpace(c.QueryParam("offset")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			offset = n
		}
	}
	return limit, offset
}

func likeContains(q string) string {
	q = strings.ReplaceAll(q, `\`, `\\`)
	q = strings.ReplaceAll(q, `%`, `\%`)
	q = strings.ReplaceAll(q, `_`, `\_`)
	return "%" + q + "%"
}

func (ctrl *Controller) ApiGetDCIMInterfaces(c *echo.Context) error {
	limit, offset := parseListLimitOffset(c, 100, 500)
	q := strings.TrimSpace(c.QueryParam("q"))
	sort := strings.TrimSpace(c.QueryParam("sort"))
	desc := c.QueryParam("desc") == "true" || c.QueryParam("desc") == "1"

	dbq := ctrl.DB.Model(&models.Interface{}).
		Joins("JOIN devices ON devices.id = interfaces.device_id")
	if q != "" {
		pat := likeContains(q)
		dbq = dbq.Where(
			"LOWER(interfaces.name) LIKE LOWER(?) ESCAPE '\\' OR LOWER(interfaces.description) LIKE LOWER(?) ESCAPE '\\' OR LOWER(interfaces.type) LIKE LOWER(?) ESCAPE '\\' OR LOWER(devices.name) LIKE LOWER(?) ESCAPE '\\'",
			pat, pat, pat, pat,
		)
	}

	var total int64
	if err := dbq.Count(&total).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	orderCol := "devices.name, interfaces.name"
	switch sort {
	case "name":
		orderCol = "interfaces.name"
	case "type":
		orderCol = "interfaces.type"
	case "description":
		orderCol = "interfaces.description"
	case "enabled":
		orderCol = "interfaces.enabled"
	case "source":
		orderCol = "(interfaces.netbox_id <> 0)"
	case "device_name":
		orderCol = "devices.name, interfaces.name"
	}
	if desc {
		if sort == "device_name" || sort == "" {
			orderCol = "devices.name DESC, interfaces.name DESC"
		} else {
			orderCol += " DESC"
		}
	}

	var ifaces []models.Interface
	if err := dbq.Select("interfaces.*").Order(orderCol).Limit(limit).Offset(offset).Find(&ifaces).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	out := DCIMInterfaceListDTO{Items: []DCIMInterfaceDTO{}, Total: total, Limit: limit, Offset: offset}
	if len(ifaces) == 0 {
		return c.JSON(http.StatusOK, out)
	}
	deviceIDs := make([]uint, 0, len(ifaces))
	seen := map[uint]bool{}
	for _, iface := range ifaces {
		if seen[iface.DeviceID] {
			continue
		}
		seen[iface.DeviceID] = true
		deviceIDs = append(deviceIDs, iface.DeviceID)
	}
	var devices []models.Device
	if err := ctrl.DB.Where("id IN ?", deviceIDs).Find(&devices).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	devByID := make(map[uint]models.Device, len(devices))
	for _, d := range devices {
		devByID[d.ID] = d
	}
	out.Items = make([]DCIMInterfaceDTO, 0, len(ifaces))
	for _, iface := range ifaces {
		d := devByID[iface.DeviceID]
		out.Items = append(out.Items, DCIMInterfaceDTO{
			ID:          iface.ID,
			DeviceID:    iface.DeviceID,
			DeviceName:  d.Name,
			Site:        d.Site,
			Name:        iface.Name,
			Type:        iface.Type,
			Label:       iface.Label,
			Description: iface.Description,
			Enabled:     iface.Enabled,
			VRF:         iface.VRF,
			NetboxID:    iface.NetboxID,
			Source:      interfaceSource(iface.NetboxID),
		})
	}
	return c.JSON(http.StatusOK, out)
}

func applyLocalInterfaceWrite(db *gorm.DB, iface *models.Interface, dto models.InterfaceCreateDTO, creating bool) error {
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "name is required")
	}
	q := db.Model(&models.Interface{}).Where("device_id = ? AND name = ?", iface.DeviceID, name)
	if !creating {
		q = q.Where("id <> ?", iface.ID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "interface name already exists on this device")
	}
	typ := strings.TrimSpace(dto.Type)
	if typ == "" {
		typ = "other"
	}
	iface.Name = name
	iface.Type = typ
	iface.Label = strings.TrimSpace(dto.Label)
	iface.Description = strings.TrimSpace(dto.Description)
	iface.VRF = strings.TrimSpace(dto.VRF)
	iface.MACAddress = strings.TrimSpace(dto.MACAddress)
	iface.Duplex = strings.TrimSpace(dto.Duplex)
	iface.WWN = strings.TrimSpace(dto.WWN)
	if dto.MTU != nil {
		iface.MTU = *dto.MTU
	}
	if dto.Speed != nil {
		iface.Speed = *dto.Speed
	}
	if dto.MgmtOnly != nil {
		iface.MgmtOnly = *dto.MgmtOnly
	}
	if dto.Enabled != nil {
		iface.Enabled = *dto.Enabled
	} else if creating {
		iface.Enabled = true
	}
	return nil
}

func (ctrl *Controller) ApiCreateDCIMInterface(c *echo.Context) error {
	var dto models.InterfaceCreateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if dto.DeviceID == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "device_id is required"})
	}
	var device models.Device
	if err := ctrl.DB.First(&device, dto.DeviceID).Error; err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "device not found"})
	}
	var nb *netboxtool.NetboxClient
	if !isLocalDevice(device) {
		var err error
		nb, err = ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox interfaces cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if device.NetboxID == 0 {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "device is not in NetBox"})
		}
	}
	iface := models.Interface{DeviceID: device.ID}
	if err := applyLocalInterfaceWrite(ctrl.DB, &iface, dto, true); err != nil {
		return httpErrorJSON(c, err)
	}
	if nb != nil {
		if err := writeNetboxInterface(nb, device, &iface); err != nil {
			return netboxUpstream(c, err)
		}
	}
	if err := ctrl.DB.Create(&iface).Error; err != nil {
		if nb != nil && iface.NetboxID != 0 {
			_ = deleteNetboxInterface(nb, device, iface.NetboxID)
		}
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, iface)
}

func (ctrl *Controller) ApiUpdateDCIMInterface(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var iface models.Interface
	if err := ctrl.DB.First(&iface, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var device models.Device
	if err := ctrl.DB.First(&device, iface.DeviceID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "device not found"})
	}
	var nb *netboxtool.NetboxClient
	if iface.NetboxID != 0 || !isLocalDevice(device) {
		nb, err = ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox interfaces cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if device.NetboxID == 0 {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "device is not in NetBox"})
		}
	}
	var dto models.InterfaceCreateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := applyLocalInterfaceWrite(ctrl.DB, &iface, dto, false); err != nil {
		return httpErrorJSON(c, err)
	}
	if nb != nil {
		if err := writeNetboxInterface(nb, device, &iface); err != nil {
			return netboxUpstream(c, err)
		}
	}
	if err := ctrl.DB.Save(&iface).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, iface)
}

func (ctrl *Controller) ApiDeleteDCIMInterface(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var iface models.Interface
	if err := ctrl.DB.First(&iface, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var device models.Device
	if err := ctrl.DB.First(&device, iface.DeviceID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "device not found"})
	}
	if iface.NetboxID != 0 || !isLocalDevice(device) {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox interfaces cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if iface.NetboxID != 0 {
			if err := deleteNetboxInterface(nb, device, iface.NetboxID); err != nil {
				return netboxUpstream(c, err)
			}
		}
	}
	if err := ctrl.DB.Where("interface_id = ?", iface.ID).Delete(&models.Address{}).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if err := ctrl.DB.Where("interface_a_id = ? OR interface_b_id = ?", iface.ID, iface.ID).Delete(&models.Connection{}).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if err := ctrl.DB.Delete(&iface).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func writeNetboxInterface(nb *netboxtool.NetboxClient, device models.Device, iface *models.Interface) error {
	changes := map[string]any{
		"name":        iface.Name,
		"description": iface.Description,
		"enabled":     iface.Enabled,
		"mtu":         nil,
		"mac_address": iface.MACAddress,
	}
	if iface.MTU > 0 {
		changes["mtu"] = iface.MTU
	}
	if typ := strings.TrimSpace(iface.Type); typ != "" && typ != "other" {
		changes["type"] = typ
	}
	if !device.VM {
		changes["speed"] = nil
		if iface.Speed > 0 {
			changes["speed"] = iface.Speed
		}
		if iface.Duplex != "" {
			changes["duplex"] = iface.Duplex
		}
		changes["wwn"] = iface.WWN
		changes["mgmt_only"] = iface.MgmtOnly
	}
	if device.VM {
		if iface.NetboxID == 0 {
			id, err := nb.CreateVMInterface(device.NetboxID, iface.Name, changes)
			if err != nil {
				return err
			}
			iface.NetboxID = id
			return nil
		}
		return nb.UpdateVMInterface(int(iface.NetboxID), changes)
	}
	if iface.NetboxID == 0 {
		created, err := nb.CreateInterfaceWithOptions(device.NetboxID, iface.Name, changes)
		if err != nil {
			return err
		}
		iface.NetboxID = created.ID
		return nil
	}
	return nb.InterfaceUpdate(int(iface.NetboxID), changes)
}

func deleteNetboxInterface(nb *netboxtool.NetboxClient, device models.Device, id uint) error {
	if device.VM {
		return nb.DeleteVMInterface(int(id))
	}
	return nb.InterfaceDelete(int(id))
}

type DCIMAddressDTO struct {
	ID            uint   `json:"id"`
	Address       string `json:"address"`
	DNSName       string `json:"dns_name"`
	VRF           string `json:"vrf"`
	Role          string `json:"role"`
	PrefixID      *uint  `json:"prefix_id"`
	Prefix        string `json:"prefix"`
	InterfaceID   uint   `json:"interface_id"`
	InterfaceName string `json:"interface_name"`
	DeviceID      uint   `json:"device_id"`
	DeviceName    string `json:"device_name"`
	NetboxID      uint   `json:"netbox_id"`
	Source        string `json:"source"`
	Status        string `json:"status"`
	Description   string `json:"description"`
	Comments      string `json:"comments"`
}

type DCIMAddressListDTO struct {
	Items  []DCIMAddressDTO `json:"items"`
	Total  int64            `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
}

func (ctrl *Controller) ApiGetDCIMAddresses(c *echo.Context) error {
	limit, offset := parseListLimitOffset(c, 100, 500)
	q := strings.TrimSpace(c.QueryParam("q"))
	sort := strings.TrimSpace(c.QueryParam("sort"))
	desc := c.QueryParam("desc") == "true" || c.QueryParam("desc") == "1"

	dbq := ctrl.DB.Model(&models.Address{}).
		Joins("LEFT JOIN interfaces ON interfaces.id = addresses.interface_id").
		Joins("LEFT JOIN devices ON devices.id = interfaces.device_id").
		Joins("LEFT JOIN ipam_prefixes ON ipam_prefixes.id = addresses.prefix_id").
		Joins("LEFT JOIN ipam_vrfs ON ipam_vrfs.id = ipam_prefixes.vrf_id")
	if raw := strings.TrimSpace(c.QueryParam("prefix_id")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || n == 0 {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid prefix id"})
		}
		ids, err := prefixScopeIDs(ctrl.DB, uint(n))
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return c.JSON(http.StatusNotFound, map[string]any{"error": "prefix not found"})
			}
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		dbq = dbq.Where("addresses.prefix_id IN ?", ids)
	}
	if q != "" {
		pat := likeContains(q)
		dbq = dbq.Where(
			"LOWER(addresses.address) LIKE LOWER(?) ESCAPE '\\' OR LOWER(addresses.dns_name) LIKE LOWER(?) ESCAPE '\\' OR LOWER(COALESCE(ipam_vrfs.name, addresses.vrf)) LIKE LOWER(?) ESCAPE '\\' OR LOWER(ipam_prefixes.prefix) LIKE LOWER(?) ESCAPE '\\' OR LOWER(interfaces.name) LIKE LOWER(?) ESCAPE '\\' OR LOWER(devices.name) LIKE LOWER(?) ESCAPE '\\'",
			pat, pat, pat, pat, pat, pat,
		)
	}

	var total int64
	if err := dbq.Count(&total).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	orderCol := "devices.name, interfaces.name, addresses.address"
	switch sort {
	case "address":
		orderCol = "addresses.address"
	case "dns_name":
		orderCol = "addresses.dns_name"
	case "vrf":
		orderCol = "COALESCE(ipam_vrfs.name, addresses.vrf)"
	case "prefix":
		orderCol = "ipam_prefixes.prefix"
	case "role":
		orderCol = "addresses.role"
	case "interface_name":
		orderCol = "interfaces.name"
	case "source":
		orderCol = "(addresses.netbox_id <> 0)"
	case "device_name":
		orderCol = "devices.name, interfaces.name, addresses.address"
	}
	if desc {
		if sort == "device_name" || sort == "" {
			orderCol = "devices.name DESC, interfaces.name DESC, addresses.address DESC"
		} else {
			orderCol += " DESC"
		}
	}

	var addrs []models.Address
	if err := dbq.Select("addresses.*").Order(orderCol).Limit(limit).Offset(offset).Find(&addrs).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}

	out := DCIMAddressListDTO{Items: []DCIMAddressDTO{}, Total: total, Limit: limit, Offset: offset}
	if len(addrs) == 0 {
		return c.JSON(http.StatusOK, out)
	}
	ifaceIDs := make([]uint, 0, len(addrs))
	seenIface := map[uint]bool{}
	for _, a := range addrs {
		if seenIface[a.InterfaceID] {
			continue
		}
		seenIface[a.InterfaceID] = true
		ifaceIDs = append(ifaceIDs, a.InterfaceID)
	}
	var ifaces []models.Interface
	if err := ctrl.DB.Where("id IN ?", ifaceIDs).Find(&ifaces).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	ifaceByID := make(map[uint]models.Interface, len(ifaces))
	deviceIDs := make([]uint, 0, len(ifaces))
	seenDev := map[uint]bool{}
	for _, iface := range ifaces {
		ifaceByID[iface.ID] = iface
		if seenDev[iface.DeviceID] {
			continue
		}
		seenDev[iface.DeviceID] = true
		deviceIDs = append(deviceIDs, iface.DeviceID)
	}
	var devices []models.Device
	if err := ctrl.DB.Where("id IN ?", deviceIDs).Find(&devices).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	devByID := make(map[uint]models.Device, len(devices))
	for _, d := range devices {
		devByID[d.ID] = d
	}
	prefixIDs := make([]uint, 0)
	seenPfx := map[uint]bool{}
	for _, a := range addrs {
		if a.PrefixID == nil || *a.PrefixID == 0 || seenPfx[*a.PrefixID] {
			continue
		}
		seenPfx[*a.PrefixID] = true
		prefixIDs = append(prefixIDs, *a.PrefixID)
	}
	pfxByID := map[uint]models.IpamPrefix{}
	vrfByID := map[uint]models.IpamVRF{}
	if len(prefixIDs) > 0 {
		var pfxs []models.IpamPrefix
		if err := ctrl.DB.Where("id IN ?", prefixIDs).Find(&pfxs).Error; err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		vrfIDs := make([]uint, 0)
		seenV := map[uint]bool{}
		for _, p := range pfxs {
			pfxByID[p.ID] = p
			if seenV[p.VRFID] {
				continue
			}
			seenV[p.VRFID] = true
			vrfIDs = append(vrfIDs, p.VRFID)
		}
		if len(vrfIDs) > 0 {
			var vrfs []models.IpamVRF
			if err := ctrl.DB.Where("id IN ?", vrfIDs).Find(&vrfs).Error; err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
			}
			for _, v := range vrfs {
				vrfByID[v.ID] = v
			}
		}
	}
	out.Items = make([]DCIMAddressDTO, 0, len(addrs))
	for _, a := range addrs {
		iface := ifaceByID[a.InterfaceID]
		d := devByID[iface.DeviceID]
		dto := DCIMAddressDTO{
			ID:            a.ID,
			Address:       a.Address,
			DNSName:       a.DNSName,
			VRF:           a.VRF,
			Role:          a.Role,
			PrefixID:      a.PrefixID,
			InterfaceID:   a.InterfaceID,
			InterfaceName: iface.Name,
			DeviceID:      iface.DeviceID,
			DeviceName:    d.Name,
			NetboxID:      a.NetboxID,
			Source:        interfaceSource(a.NetboxID),
			Status:        a.Status,
			Description:   a.Description,
			Comments:      a.Comments,
		}
		if a.PrefixID != nil {
			if p, ok := pfxByID[*a.PrefixID]; ok {
				dto.Prefix = p.Prefix
				if v, ok := vrfByID[p.VRFID]; ok {
					dto.VRF = v.Name
				}
			}
		}
		out.Items = append(out.Items, dto)
	}
	return c.JSON(http.StatusOK, out)
}

// prefixScopeIDs is the prefix itself plus more-specific prefixes in the
// same VRF. Addresses are stored on the most specific prefix, so a parent
// list includes the addresses of the children inside it.
func prefixScopeIDs(db *gorm.DB, prefixID uint) ([]uint, error) {
	var row models.IpamPrefix
	if err := db.First(&row, prefixID).Error; err != nil {
		return nil, err
	}
	parent, err := ipam.ParsePrefix(row.Prefix)
	if err != nil {
		return []uint{row.ID}, nil
	}
	var rows []models.IpamPrefix
	if err := db.Where("vrf_id = ?", row.VRFID).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(rows))
	for _, child := range rows {
		if child.ID == row.ID {
			ids = append(ids, child.ID)
			continue
		}
		cp, err := ipam.ParsePrefix(child.Prefix)
		if err != nil {
			continue
		}
		if parent.Bits() < cp.Bits() && parent.Contains(cp.Addr()) && parent.Overlaps(cp) {
			ids = append(ids, child.ID)
		}
	}
	if len(ids) == 0 {
		ids = []uint{row.ID}
	}
	return ids, nil
}

func applyAddressWrite(db *gorm.DB, addr *models.Address, dto models.AddressCreateDTO, creating bool) error {
	if dto.InterfaceID != 0 {
		var iface models.Interface
		if err := db.First(&iface, dto.InterfaceID).Error; err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "interface not found")
		}
	}
	raw := strings.TrimSpace(dto.Address)
	if raw == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "address is required")
	}
	pfx, err := netip.ParsePrefix(raw)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "address must be a CIDR prefix (e.g. 10.0.0.1/24)")
	}
	canon := pfx.String()
	q := db.Model(&models.Address{}).Where("interface_id = ? AND address = ?", dto.InterfaceID, canon)
	if !creating {
		q = q.Where("id <> ?", addr.ID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "address already exists on this interface")
	}
	addr.InterfaceID = dto.InterfaceID
	addr.Address = canon
	addr.DNSName = strings.TrimSpace(dto.DNSName)
	addr.VRF = strings.TrimSpace(dto.VRF)
	addr.Role = strings.TrimSpace(dto.Role)
	addr.Status = strings.TrimSpace(dto.Status)
	addr.Description = strings.TrimSpace(dto.Description)
	addr.Comments = strings.TrimSpace(dto.Comments)
	if err := ipam.ResolveAddressPrefix(db, addr, pfx, addr.VRF, dto.PrefixID); err != nil {
		var se *ipam.StatusError
		if errors.As(err, &se) {
			return echo.NewHTTPError(se.Status, se.Message)
		}
		return err
	}
	return nil
}

func writeNetboxAddress(db *gorm.DB, nb *netboxtool.NetboxClient, addr *models.Address, creating bool) error {
	if addr.InterfaceID == 0 {
		extra := map[string]any{}
		if addr.DNSName != "" {
			extra["dns_name"] = addr.DNSName
		}
		if addr.Role != "" {
			extra["role"] = addr.Role
		}
		if addr.Status != "" {
			extra["status"] = addr.Status
		}
		if addr.Description != "" {
			extra["description"] = addr.Description
		}
		if vrfID, err := netboxVRFID(db, addr.VRF); err != nil {
			return err
		} else if vrfID != 0 {
			extra["vrf"] = vrfID
		}
		if addr.NetboxID == 0 {
			created, err := nb.AddressCreate(addr.Address)
			if err != nil {
				return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
			}
			addr.NetboxID = created.ID
			if len(extra) > 0 {
				if err := nb.AddressUpdate(int(addr.NetboxID), extra); err != nil {
					return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
				}
			}
			return nil
		}
		extra["address"] = addr.Address
		extra["assigned_object_type"] = nil
		extra["assigned_object_id"] = nil
		if err := nb.AddressUpdate(int(addr.NetboxID), extra); err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		return nil
	}
	var iface models.Interface
	if err := db.First(&iface, addr.InterfaceID).Error; err != nil || iface.NetboxID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "interface is not in NetBox")
	}
	var device models.Device
	objectType := "dcim.interface"
	if err := db.First(&device, iface.DeviceID).Error; err == nil && device.VM {
		objectType = "virtualization.vminterface"
	}
	extra := map[string]any{}
	if addr.DNSName != "" {
		extra["dns_name"] = addr.DNSName
	}
	if addr.Role != "" {
		extra["role"] = addr.Role
	}
	if addr.Status != "" {
		extra["status"] = addr.Status
	}
	if addr.Description != "" {
		extra["description"] = addr.Description
	}
	if vrfID, err := netboxVRFID(db, addr.VRF); err != nil {
		return err
	} else if vrfID != 0 {
		extra["vrf"] = vrfID
	}
	if addr.NetboxID == 0 {
		extra["assigned_object_type"] = objectType
		created, err := nb.CreateInterfaceAddress(iface.NetboxID, addr.Address, extra)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
		addr.NetboxID = created.NetboxID
		return nil
	}
	if !creating {
		extra["address"] = addr.Address
		if err := nb.AddressUpdate(int(addr.NetboxID), extra); err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox: "+err.Error())
		}
	}
	return nil
}

func (ctrl *Controller) ApiCreateDCIMAddress(c *echo.Context) error {
	var dto models.AddressCreateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	var nb *netboxtool.NetboxClient
	if dto.Netbox {
		var err error
		nb, err = ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox addresses cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
	}
	var addr models.Address
	if err := ctrl.DB.Transaction(func(tx *gorm.DB) error {
		if err := applyAddressWrite(tx, &addr, dto, true); err != nil {
			return err
		}
		if nb != nil {
			if err := writeNetboxAddress(tx, nb, &addr, true); err != nil {
				return err
			}
		}
		if err := tx.Create(&addr).Error; err != nil {
			return err
		}
		return syncDevicePrimaryFromAddress(tx, &addr, dto.Management)
	}); err != nil {
		if nb != nil && addr.NetboxID != 0 {
			_ = nb.AddressDelete(int(addr.NetboxID))
		}
		return httpErrorJSON(c, err)
	}
	return c.JSON(http.StatusCreated, addr)
}

func (ctrl *Controller) ApiUpdateDCIMAddress(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var addr models.Address
	if err := ctrl.DB.First(&addr, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.AddressCreateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	var nb *netboxtool.NetboxClient
	if addr.NetboxID != 0 || dto.Netbox {
		nb, err = ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox addresses cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
	}
	if err := ctrl.DB.Transaction(func(tx *gorm.DB) error {
		if err := applyAddressWrite(tx, &addr, dto, false); err != nil {
			return err
		}
		if nb != nil {
			if err := writeNetboxAddress(tx, nb, &addr, false); err != nil {
				return err
			}
		}
		if err := tx.Save(&addr).Error; err != nil {
			return err
		}
		return syncDevicePrimaryFromAddress(tx, &addr, dto.Management)
	}); err != nil {
		return httpErrorJSON(c, err)
	}
	return c.JSON(http.StatusOK, addr)
}

func (ctrl *Controller) ApiDeleteDCIMAddress(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var addr models.Address
	if err := ctrl.DB.First(&addr, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if addr.NetboxID != 0 {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox addresses cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if err := nb.AddressDelete(int(addr.NetboxID)); err != nil {
			return netboxUpstream(c, err)
		}
	}
	clear := false
	if err := ctrl.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&addr).Error; err != nil {
			return err
		}
		return syncDevicePrimaryFromAddress(tx, &addr, &clear)
	}); err != nil {
		return httpErrorJSON(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func addressFamilyIsIPv4(addr *models.Address) (bool, error) {
	pfx, err := netip.ParsePrefix(addr.Address)
	if err != nil {
		return false, echo.NewHTTPError(http.StatusBadRequest, "address must be a CIDR prefix (e.g. 10.0.0.1/24)")
	}
	return pfx.Addr().Is4(), nil
}

func devicePrimaryRefersTo(device *models.Device, addr *models.Address, v4 bool) bool {
	id := device.PrimaryIPv4ID
	text := device.PrimaryIPv4
	if !v4 {
		id = device.PrimaryIPv6ID
		text = device.PrimaryIPv6
	}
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

func setDevicePrimary(device *models.Device, addr *models.Address, v4 bool) {
	if v4 {
		device.PrimaryIPv4ID = addr.ID
		device.PrimaryIPv4 = addr.Address
		return
	}
	device.PrimaryIPv6ID = addr.ID
	device.PrimaryIPv6 = addr.Address
}

func clearDevicePrimary(device *models.Device, v4 bool) {
	if v4 {
		device.PrimaryIPv4ID = 0
		device.PrimaryIPv4 = ""
		return
	}
	device.PrimaryIPv6ID = 0
	device.PrimaryIPv6 = ""
}

func saveDevicePrimary(db *gorm.DB, device *models.Device) error {
	return db.Model(&models.Device{}).Where("id = ?", device.ID).Updates(map[string]any{
		"primary_ipv4":    device.PrimaryIPv4,
		"primary_ipv4_id": device.PrimaryIPv4ID,
		"primary_ipv6":    device.PrimaryIPv6,
		"primary_ipv6_id": device.PrimaryIPv6ID,
	}).Error
}

// syncDevicePrimaryFromAddress assigns or clears the device's primary IPv4
// or IPv6 from an interface address. management true sets this address as
// the primary for its family; false clears it if it currently is; nil
// leaves the assignment but keeps the denormalized address string in sync
// when this row is already the primary.
func syncDevicePrimaryFromAddress(db *gorm.DB, addr *models.Address, management *bool) error {
	if addr.InterfaceID == 0 {
		if management != nil && *management {
			return echo.NewHTTPError(http.StatusBadRequest, "an unassigned address cannot be a management address")
		}
		return nil
	}
	var iface models.Interface
	if err := db.First(&iface, addr.InterfaceID).Error; err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "interface not found")
	}
	var device models.Device
	if err := db.First(&device, iface.DeviceID).Error; err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "device not found")
	}
	v4, err := addressFamilyIsIPv4(addr)
	if err != nil {
		return err
	}
	wasV4 := devicePrimaryRefersTo(&device, addr, true)
	wasV6 := devicePrimaryRefersTo(&device, addr, false)
	want := management
	if want == nil {
		if !wasV4 && !wasV6 {
			return nil
		}
		t := true
		want = &t
	}
	if *want {
		setDevicePrimary(&device, addr, v4)
		if v4 && wasV6 {
			clearDevicePrimary(&device, false)
		}
		if !v4 && wasV4 {
			clearDevicePrimary(&device, true)
		}
	} else {
		if wasV4 {
			clearDevicePrimary(&device, true)
		}
		if wasV6 {
			clearDevicePrimary(&device, false)
		}
	}
	return saveDevicePrimary(db, &device)
}

func (ctrl *Controller) ApiGetInterfaceTemplates(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dt models.DeviceType
	if err := ctrl.DB.First(&dt, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var rows []models.InterfaceTemplate
	if err := ctrl.DB.Where("device_type_id = ?", id).Order("name").Find(&rows).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if rows == nil {
		rows = []models.InterfaceTemplate{}
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiCreateInterfaceTemplate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dt models.DeviceType
	if err := ctrl.DB.First(&dt, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.InterfaceTemplateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	typ := strings.TrimSpace(dto.Type)
	if typ == "" {
		typ = "other"
	}
	row := models.InterfaceTemplate{
		DeviceTypeID:    dt.ID,
		Name:            name,
		Type:            typ,
		Label:           strings.TrimSpace(dto.Label),
		Description:     strings.TrimSpace(dto.Description),
		AlarmTimeperiod: strings.TrimSpace(dto.AlarmTimeperiod),
		Source:          "factum",
	}
	if err := alarmTimeperiodAllowed(ctrl.DB, row.AlarmTimeperiod); err != nil {
		return rejectAlarmTimeperiod(c, err)
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if err := applyInterfaceTemplateToLocalDevices(ctrl.DB, row); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiUpdateInterfaceTemplate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.InterfaceTemplate
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.InterfaceTemplateDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	// NetBox owns the template's name and type. The SLA default has no
	// column there, so this is the one field a synced template can change.
	if catalogSourceNetbox(row.Source) {
		row.AlarmTimeperiod = strings.TrimSpace(dto.AlarmTimeperiod)
		if err := alarmTimeperiodAllowed(ctrl.DB, row.AlarmTimeperiod); err != nil {
			return rejectAlarmTimeperiod(c, err)
		}
		if err := ctrl.DB.Save(&row).Error; err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		return c.JSON(http.StatusOK, row)
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	typ := strings.TrimSpace(dto.Type)
	if typ == "" {
		typ = "other"
	}
	row.Name = name
	row.Type = typ
	row.Label = strings.TrimSpace(dto.Label)
	row.Description = strings.TrimSpace(dto.Description)
	row.AlarmTimeperiod = strings.TrimSpace(dto.AlarmTimeperiod)
	if err := alarmTimeperiodAllowed(ctrl.DB, row.AlarmTimeperiod); err != nil {
		return rejectAlarmTimeperiod(c, err)
	}
	if err := ctrl.DB.Save(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiDeleteInterfaceTemplate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.InterfaceTemplate
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if catalogSourceNetbox(row.Source) {
		return c.JSON(http.StatusForbidden, map[string]any{"error": "interface templates synced from NetBox cannot be deleted here"})
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}
