package inventory

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ServiceLink is one discovered circuit to attach to an existing service.
// A service that is not already in Factum is skipped. This does not create
// service rows and does not remove endpoints.
type ServiceLink struct {
	ServiceID  string   `json:"service_id"`
	Interfaces []string `json:"interfaces"`
}

// AttachServices adds this device's ends to services that already exist,
// matched on ServiceID. An unknown service or interface is ignored.
func AttachServices(db *gorm.DB, deviceID uint, links []ServiceLink) error {
	if deviceID == 0 || len(links) == 0 {
		return nil
	}
	var ifaces []models.Interface
	if err := db.Where("device_id = ?", deviceID).Find(&ifaces).Error; err != nil {
		return err
	}
	byName := map[string]models.Interface{}
	byID := map[uint]models.Interface{}
	for _, iface := range ifaces {
		byName[iface.Name] = iface
		byID[iface.ID] = iface
	}
	for _, link := range links {
		id := strings.TrimSpace(link.ServiceID)
		if id == "" {
			continue
		}
		var svc models.Service
		err := db.Where("service_id = ?", id).First(&svc).Error
		if err == gorm.ErrRecordNotFound {
			continue
		}
		if err != nil {
			return err
		}
		var existing []models.ServiceEndpoint
		if err := db.Where("service_id = ?", svc.ID).Find(&existing).Error; err != nil {
			return err
		}
		have := map[uint]struct{}{}
		for _, ep := range existing {
			if ep.DeviceID == deviceID {
				have[ep.InterfaceID] = struct{}{}
			}
		}
		var add []models.ServiceEndpoint
		for _, name := range link.Interfaces {
			iface, ok := ifaceByName(byName, name)
			if !ok {
				continue
			}
			endpointIface := iface
			vlan := vlanFromName(name)
			if iface.ParentInterfaceID != 0 {
				if parent, ok := byID[iface.ParentInterfaceID]; ok {
					endpointIface = parent
				}
			}
			if _, ok := have[endpointIface.ID]; ok {
				continue
			}
			fields := json.RawMessage(`{}`)
			if vlan > 0 {
				fields = cfgmgmt.EncodeEndpointFields(vlan, 0, 0)
			}
			add = append(add, models.ServiceEndpoint{
				Role:        models.EndpointRoleInterface,
				DeviceID:    deviceID,
				InterfaceID: endpointIface.ID,
				Fields:      fields,
			})
			have[endpointIface.ID] = struct{}{}
		}
		if len(add) == 0 {
			continue
		}
		if err := cfgmgmt.ReplaceEndpoints(db, svc.ID, append(existing, add...)); err != nil {
			return err
		}
	}
	return nil
}

func ifaceByName(byName map[string]models.Interface, name string) (models.Interface, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return models.Interface{}, false
	}
	if iface, ok := byName[name]; ok {
		return iface, true
	}
	for got, iface := range byName {
		if strings.EqualFold(got, name) {
			return iface, true
		}
	}
	return models.Interface{}, false
}

func vlanFromName(name string) int {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(name[i+1:])
	if err != nil || n <= 0 || n > 4094 {
		return 0
	}
	return n
}
