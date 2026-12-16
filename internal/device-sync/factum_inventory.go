package devicesync

import (
	"encoding/json"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/factum"
)

// factumInventory posts the device-sync inventory writes. It lives here so
// internal/factum does not import drivers (drivers already imports factum).
type factumInventory struct {
	client *factum.FactumClient
}

func NewFactumInventory(client *factum.FactumClient) InventoryAPI {
	return factumInventory{client: client}
}

type inventoryApplyBody struct {
	DeviceID  uint                `json:"device_id"`
	Namespace string              `json:"namespace"`
	Live      []drivers.Interface `json:"live"`
}

func (f factumInventory) ApplyDevice(deviceID uint, live []drivers.Interface, namespace string) error {
	body, err := json.Marshal(inventoryApplyBody{DeviceID: deviceID, Namespace: namespace, Live: live})
	if err != nil {
		return err
	}
	return f.client.PostJSON("/api/device-sync/inventory", body)
}

type cableBody struct {
	DeviceA uint   `json:"device_a"`
	NameA   string `json:"name_a"`
	DeviceB uint   `json:"device_b"`
	NameB   string `json:"name_b"`
}

func (f factumInventory) EnsureCableByName(deviceA uint, nameA string, deviceB uint, nameB string) error {
	body, err := json.Marshal(cableBody{DeviceA: deviceA, NameA: nameA, DeviceB: deviceB, NameB: nameB})
	if err != nil {
		return err
	}
	return f.client.PostJSON("/api/device-sync/cable", body)
}

type serviceAttachBody struct {
	DeviceID uint          `json:"device_id"`
	Links    []ServiceLink `json:"links"`
}

func (f factumInventory) AttachServices(deviceID uint, links []ServiceLink) error {
	body, err := json.Marshal(serviceAttachBody{DeviceID: deviceID, Links: links})
	if err != nil {
		return err
	}
	return f.client.PostJSON("/api/device-sync/services", body)
}
