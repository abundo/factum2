package netboxtool

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func (nb *NetboxClient) deleteID(path string, id uint) error {
	if id == 0 {
		return fmt.Errorf("netbox: delete %s: id is 0", path)
	}
	return nb.restDelete(path + strconv.FormatUint(uint64(id), 10) + "/")
}

func (nb *NetboxClient) createNamed(path, name, slug string, extra map[string]any) (uint, error) {
	payload := map[string]any{"name": name, "slug": slug}
	for k, v := range extra {
		payload[k] = v
	}
	var created struct {
		ID uint `json:"id"`
	}
	if err := nb.restPost(path, payload, &created); err != nil {
		return 0, err
	}
	if created.ID == 0 {
		return 0, fmt.Errorf("netbox: created %s %q without an id", path, name)
	}
	return created.ID, nil
}

func (nb *NetboxClient) patchID(path string, id uint, changes map[string]any) error {
	if id == 0 {
		return fmt.Errorf("netbox: update %s: id is 0", path)
	}
	return nb.restPatch(path+strconv.FormatUint(uint64(id), 10)+"/", changes)
}

// DeleteTenant deletes a tenancy.Tenant.
func (nb *NetboxClient) DeleteTenant(id uint) error {
	return nb.deleteID("/api/tenancy/tenants/", id)
}

// DeleteContact deletes a tenancy.Contact.
func (nb *NetboxClient) DeleteContact(id uint) error {
	return nb.deleteID("/api/tenancy/contacts/", id)
}

// DeleteContactAssignment deletes a tenancy.ContactAssignment.
func (nb *NetboxClient) DeleteContactAssignment(id uint) error {
	return nb.deleteID("/api/tenancy/contact-assignments/", id)
}

// CreateManufacturer creates a dcim.Manufacturer and returns its id.
func (nb *NetboxClient) CreateManufacturer(name, slug string) (uint, error) {
	return nb.createNamed("/api/dcim/manufacturers/", name, slug, nil)
}

// UpdateManufacturer patches a dcim.Manufacturer.
func (nb *NetboxClient) UpdateManufacturer(id uint, changes map[string]any) error {
	return nb.patchID("/api/dcim/manufacturers/", id, changes)
}

// DeleteManufacturer deletes a dcim.Manufacturer.
func (nb *NetboxClient) DeleteManufacturer(id uint) error {
	return nb.deleteID("/api/dcim/manufacturers/", id)
}

// CreatePlatform creates a dcim.Platform. manufacturerID 0 omits the manufacturer.
func (nb *NetboxClient) CreatePlatform(name, slug string, manufacturerID uint) (uint, error) {
	extra := map[string]any{}
	if manufacturerID != 0 {
		extra["manufacturer"] = manufacturerID
	}
	return nb.createNamed("/api/dcim/platforms/", name, slug, extra)
}

// UpdatePlatform patches a dcim.Platform.
func (nb *NetboxClient) UpdatePlatform(id uint, changes map[string]any) error {
	return nb.patchID("/api/dcim/platforms/", id, changes)
}

// DeletePlatform deletes a dcim.Platform.
func (nb *NetboxClient) DeletePlatform(id uint) error {
	return nb.deleteID("/api/dcim/platforms/", id)
}

// CreateDeviceType creates a dcim.DeviceType. uHeight is NetBox's U height.
// defaultPlatformID 0 omits default_platform.
func (nb *NetboxClient) CreateDeviceType(manufacturerID uint, model, slug string, uHeight float64, fullDepth bool, defaultPlatformID uint) (uint, error) {
	payload := map[string]any{
		"manufacturer":  manufacturerID,
		"model":         model,
		"slug":          slug,
		"u_height":      uHeight,
		"is_full_depth": fullDepth,
	}
	if defaultPlatformID != 0 {
		payload["default_platform"] = defaultPlatformID
	}
	var created struct {
		ID uint `json:"id"`
	}
	if err := nb.restPost("/api/dcim/device-types/", payload, &created); err != nil {
		return 0, err
	}
	if created.ID == 0 {
		return 0, fmt.Errorf("netbox: created device type %q without an id", model)
	}
	return created.ID, nil
}

// UpdateDeviceType patches a dcim.DeviceType.
func (nb *NetboxClient) UpdateDeviceType(id uint, changes map[string]any) error {
	return nb.patchID("/api/dcim/device-types/", id, changes)
}

// DeleteDeviceType deletes a dcim.DeviceType.
func (nb *NetboxClient) DeleteDeviceType(id uint) error {
	return nb.deleteID("/api/dcim/device-types/", id)
}

// CreateRegion creates a dcim.Region. parentID 0 omits the parent.
func (nb *NetboxClient) CreateRegion(name, slug string, parentID uint) (uint, error) {
	extra := map[string]any{}
	if parentID != 0 {
		extra["parent"] = parentID
	}
	return nb.createNamed("/api/dcim/regions/", name, slug, extra)
}

// UpdateRegion patches a dcim.Region.
func (nb *NetboxClient) UpdateRegion(id uint, changes map[string]any) error {
	return nb.patchID("/api/dcim/regions/", id, changes)
}

// DeleteRegion deletes a dcim.Region.
func (nb *NetboxClient) DeleteRegion(id uint) error {
	return nb.deleteID("/api/dcim/regions/", id)
}

// DeleteSite deletes a dcim.Site.
func (nb *NetboxClient) DeleteSite(id uint) error {
	return nb.deleteID("/api/dcim/sites/", id)
}

// CreateLocation creates a dcim.Location under siteID. parentID 0 omits the parent.
func (nb *NetboxClient) CreateLocation(name, slug string, siteID, parentID uint) (uint, error) {
	extra := map[string]any{"site": siteID, "status": "active"}
	if parentID != 0 {
		extra["parent"] = parentID
	}
	return nb.createNamed("/api/dcim/locations/", name, slug, extra)
}

// UpdateLocation patches a dcim.Location.
func (nb *NetboxClient) UpdateLocation(id uint, changes map[string]any) error {
	return nb.patchID("/api/dcim/locations/", id, changes)
}

// DeleteLocation deletes a dcim.Location.
func (nb *NetboxClient) DeleteLocation(id uint) error {
	return nb.deleteID("/api/dcim/locations/", id)
}

// RIRIDByName returns the ipam.RIR id for an exact name.
func (nb *NetboxClient) RIRIDByName(name string) (uint, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("RIR is required")
	}
	row, err := nb.restGetNamed("/api/ipam/rirs/?name=" + url.QueryEscape(name))
	if err != nil {
		return 0, err
	}
	if row == nil {
		return 0, fmt.Errorf("RIR %q was not found in NetBox", name)
	}
	return row.ID, nil
}

// CreateASN creates an ipam.ASN and returns its id.
func (nb *NetboxClient) CreateASN(asn int64, rirID uint, description string) (uint, error) {
	payload := map[string]any{
		"asn":         asn,
		"rir":         rirID,
		"description": description,
	}
	var created struct {
		ID uint `json:"id"`
	}
	if err := nb.restPost("/api/ipam/asns/", payload, &created); err != nil {
		return 0, err
	}
	if created.ID == 0 {
		return 0, fmt.Errorf("netbox: created ASN %d without an id", asn)
	}
	return created.ID, nil
}

// UpdateASN patches an ipam.ASN.
func (nb *NetboxClient) UpdateASN(id uint, changes map[string]any) error {
	return nb.patchID("/api/ipam/asns/", id, changes)
}

// DeleteASN deletes an ipam.ASN.
func (nb *NetboxClient) DeleteASN(id uint) error {
	return nb.deleteID("/api/ipam/asns/", id)
}

// CreateRouteTarget creates an ipam.RouteTarget and returns its id.
func (nb *NetboxClient) CreateRouteTarget(name, description string) (uint, error) {
	payload := map[string]any{"name": name, "description": description}
	var created struct {
		ID uint `json:"id"`
	}
	if err := nb.restPost("/api/ipam/route-targets/", payload, &created); err != nil {
		return 0, err
	}
	if created.ID == 0 {
		return 0, fmt.Errorf("netbox: created route target %q without an id", name)
	}
	return created.ID, nil
}

// UpdateRouteTarget patches an ipam.RouteTarget.
func (nb *NetboxClient) UpdateRouteTarget(id uint, changes map[string]any) error {
	return nb.patchID("/api/ipam/route-targets/", id, changes)
}

// DeleteRouteTarget deletes an ipam.RouteTarget.
func (nb *NetboxClient) DeleteRouteTarget(id uint) error {
	return nb.deleteID("/api/ipam/route-targets/", id)
}

// DeleteVM deletes a virtualization.VirtualMachine.
func (nb *NetboxClient) DeleteVM(id int) error {
	return nb.restDelete("/api/virtualization/virtual-machines/" + strconv.Itoa(id) + "/")
}

// CreateVMInterface creates a virtualization.VMInterface and returns its id.
func (nb *NetboxClient) CreateVMInterface(vmID uint, name string, extra map[string]any) (uint, error) {
	payload := map[string]any{"virtual_machine": vmID, "name": name}
	for k, v := range extra {
		payload[k] = v
	}
	var created struct {
		ID uint `json:"id"`
	}
	if err := nb.restPost("/api/virtualization/interfaces/", payload, &created); err != nil {
		return 0, err
	}
	if created.ID == 0 {
		return 0, fmt.Errorf("netbox: created VM interface %q without an id", name)
	}
	return created.ID, nil
}

// UpdateVMInterface patches a virtualization.VMInterface.
func (nb *NetboxClient) UpdateVMInterface(id int, changes map[string]any) error {
	return nb.restPatch("/api/virtualization/interfaces/"+strconv.Itoa(id)+"/", changes)
}

// DeleteVMInterface deletes a virtualization.VMInterface.
func (nb *NetboxClient) DeleteVMInterface(id int) error {
	return nb.restDelete("/api/virtualization/interfaces/" + strconv.Itoa(id) + "/")
}
