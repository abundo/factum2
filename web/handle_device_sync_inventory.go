package web

import (
	"net/http"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/inventory"
	"github.com/labstack/echo/v5"
)

type deviceSyncInventoryBody struct {
	DeviceID  uint                `json:"device_id"`
	Namespace string              `json:"namespace"`
	Live      []drivers.Interface `json:"live"`
}

type deviceSyncCableBody struct {
	DeviceA uint   `json:"device_a"`
	NameA   string `json:"name_a"`
	DeviceB uint   `json:"device_b"`
	NameB   string `json:"name_b"`
}

// ApiDeviceSyncInventory writes the live interface and address read onto
// Factum. Service-token callers (factum2-device-sync) use it. It does not
// change the device row.
func (ctrl *Controller) ApiDeviceSyncInventory(c *echo.Context) error {
	var body deviceSyncInventoryBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if body.DeviceID == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "device_id is required"})
	}
	if err := inventory.ApplyDevice(ctrl.DB, body.DeviceID, body.Live, body.Namespace); err != nil {
		return c.JSON(http.StatusBadGateway, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

type deviceSyncServicesBody struct {
	DeviceID uint                    `json:"device_id"`
	Links    []inventory.ServiceLink `json:"links"`
}

// ApiDeviceSyncServices attaches discovered circuits to services that
// already exist. It does not create a service.
func (ctrl *Controller) ApiDeviceSyncServices(c *echo.Context) error {
	var body deviceSyncServicesBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if body.DeviceID == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "device_id is required"})
	}
	if err := inventory.AttachServices(ctrl.DB, body.DeviceID, body.Links); err != nil {
		return c.JSON(http.StatusBadGateway, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

// ApiDeviceSyncCable ensures one Factum cable between two named ports.
func (ctrl *Controller) ApiDeviceSyncCable(c *echo.Context) error {
	var body deviceSyncCableBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := inventory.EnsureCableByName(ctrl.DB, body.DeviceA, body.NameA, body.DeviceB, body.NameB); err != nil {
		return c.JSON(http.StatusBadGateway, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

// ApiDeviceDetach drops NetBox ids on one device so it can be edited here.
// It does not run because NetBox was disabled.
func (ctrl *Controller) ApiDeviceDetach(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if err := inventory.DetachDevice(ctrl.DB, id); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	items, err := fetchDevices(c.Request().Context(), ctrl.DB, []uint{id})
	if err != nil || len(items) == 0 {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": "device not found"})
	}
	return c.JSON(http.StatusOK, items[0])
}
