package netbox

import (
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// PublishCustomer creates or updates the NetBox tenant for customer and
// refreshes its name and organization number. FindOrCreateTenant leaves an
// existing tenant's name alone, so this always patches afterwards.
func PublishCustomer(nb *netboxtool.NetboxClient, customer models.Customer) error {
	tenant, err := FindOrCreateTenant(nb, customer)
	if err != nil {
		return err
	}
	sourceID := strconv.FormatUint(uint64(customer.ID), 10)
	fields := tenantCustomFields(sourceID)
	fields["orgno"] = strings.TrimSpace(customer.OrganizationNumber)
	return nb.UpdateTenant(tenant.NetboxID, map[string]any{
		"name":          customer.Name,
		"custom_fields": fields,
	})
}

// DeleteFactumTenant deletes the tenant tagged source=factum:<id>. A missing
// tenant is not an error.
func DeleteFactumTenant(nb *netboxtool.NetboxClient, customerID uint) error {
	sourceID := strconv.FormatUint(uint64(customerID), 10)
	tenant, err := nb.GetTenant("factum", sourceID)
	if err != nil || tenant == nil || tenant.NetboxID == 0 {
		return err
	}
	return nb.DeleteTenant(tenant.NetboxID)
}

// PublishContact creates or updates the NetBox contact for contact.
func PublishContact(nb *netboxtool.NetboxClient, contact models.Contact) error {
	api := &contactClient{NetboxClient: nb}
	rows, err := api.GetContacts()
	if err != nil {
		return err
	}
	_, _, err = ensureContact(api, contact, newContactIndex(rows, nil))
	return err
}

// DeleteFactumContact deletes the contact tagged source=factum:<id>. A
// missing contact is not an error.
func DeleteFactumContact(nb *netboxtool.NetboxClient, contactID uint) error {
	api := &contactClient{NetboxClient: nb}
	rows, err := api.GetContacts()
	if err != nil {
		return err
	}
	sourceID := strconv.FormatUint(uint64(contactID), 10)
	for _, row := range rows {
		if row.CfSource == "factum" && row.CfSourceID == sourceID && row.NetboxID != 0 {
			return nb.DeleteContact(row.NetboxID)
		}
	}
	return nil
}

// LinkContactCustomers makes the NetBox contact assignments for a mirrored
// contact match customerIDs. Each linked customer is published as a tenant
// and marked Netbox so later sync keeps the tenant. Assignments that use
// another role are left alone. A contact that is not mirrored is a no-op.
func LinkContactCustomers(db *gorm.DB, nb *netboxtool.NetboxClient, contact models.Contact, customerIDs []uint) error {
	if !contact.Netbox {
		return nil
	}
	if err := PublishContact(nb, contact); err != nil {
		return err
	}
	api := &contactClient{NetboxClient: nb}
	rows, err := api.GetContacts()
	if err != nil {
		return err
	}
	sourceID := strconv.FormatUint(uint64(contact.ID), 10)
	var nbContactID uint
	for _, row := range rows {
		if row.CfSource == "factum" && row.CfSourceID == sourceID {
			nbContactID = row.NetboxID
			break
		}
	}
	if nbContactID == 0 {
		return nil
	}
	role, err := api.EnsureContactRole(factumContactRoleName, factumContactRoleSlug)
	if err != nil {
		return err
	}
	want := map[uint]struct{}{}
	for _, id := range customerIDs {
		if id == 0 {
			continue
		}
		want[id] = struct{}{}
	}
	tenantByCustomer := map[uint]uint{}
	if len(want) > 0 {
		var customers []models.Customer
		if err := db.Where("id IN ?", keysOf(want)).Find(&customers).Error; err != nil {
			return err
		}
		for _, customer := range customers {
			tenant, err := FindOrCreateTenant(nb, customer)
			if err != nil {
				return err
			}
			if tenant == nil || tenant.NetboxID == 0 {
				continue
			}
			tenantByCustomer[customer.ID] = tenant.NetboxID
			if !customer.Netbox {
				if err := db.Model(&models.Customer{}).Where("id = ?", customer.ID).Update("netbox", true).Error; err != nil {
					return err
				}
			}
		}
	}
	existing, err := api.GetContactAssignments(role.NetboxID)
	if err != nil {
		return err
	}
	have := map[uint]uint{}
	for _, a := range existing {
		if a.ObjectType != tenantObjectType || a.ContactID != nbContactID || a.RoleID != role.NetboxID {
			continue
		}
		have[a.ObjectID] = a.NetboxID
	}
	wantedTenants := map[uint]struct{}{}
	for customerID, tenantID := range tenantByCustomer {
		if _, ok := want[customerID]; !ok {
			continue
		}
		wantedTenants[tenantID] = struct{}{}
		if _, ok := have[tenantID]; ok {
			continue
		}
		if err := api.CreateContactAssignment(tenantObjectType, tenantID, nbContactID, role.NetboxID); err != nil {
			return err
		}
	}
	for tenantID, assignmentID := range have {
		if _, ok := wantedTenants[tenantID]; ok {
			continue
		}
		if err := nb.DeleteContactAssignment(assignmentID); err != nil {
			return err
		}
	}
	return nil
}

func keysOf(m map[uint]struct{}) []uint {
	out := make([]uint, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	return out
}
