package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/abundo/factum2/internal/netbox"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"

	"github.com/labstack/echo/v5"
)

// --------------------------------------------------------------------------
//
//	API
//
// --------------------------------------------------------------------------

// customerListItem is GET /customer's row shape: the customer plus how many
// services point at it. The list UI uses this to hide the Services button
// for customers that have none.
type customerListItem struct {
	models.Customer
	ServiceCount int64 `json:"service_count"`
}

// Fetch all companies, with a per-customer service count attached for the
// list view.
func (ctrl *Controller) ApiCustomer(c *echo.Context) error {
	items, err := gorm.G[models.Customer](ctrl.DB).Order("name").Find(c.Request().Context())
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"message": err.Error()})
	}
	counts, err := ctrl.customerServiceCounts()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	out := make([]customerListItem, len(items))
	for i, item := range items {
		out[i] = customerListItem{Customer: item, ServiceCount: counts[item.ID]}
	}
	return c.JSON(http.StatusOK, out)
}

// customerServiceCounts maps customer ID -> number of services that
// reference it. Customers with no services are omitted (callers treat a
// missing key as 0).
func (ctrl *Controller) customerServiceCounts() (map[uint]int64, error) {
	var rows []struct {
		CustomerID uint  `gorm:"column:customer_id"`
		Count      int64 `gorm:"column:count"`
	}
	if err := ctrl.DB.Model(&models.Service{}).
		Select("customer_id, count(*) as count").
		Group("customer_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]int64, len(rows))
	for _, row := range rows {
		out[row.CustomerID] = row.Count
	}
	return out, nil
}

func (ctrl *Controller) ApiCustomerByID(c *echo.Context) error {
	// data := ctrl.GetUser(c)
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}

	item, err := gorm.G[models.Customer](ctrl.DB).Where("id = ?", id).First(c.Request().Context())
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"message": "item not found"})
		}
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, item)
}

// ApiCustomerCreate inserts a Factum customer. When Netbox is set it also
// creates the NetBox tenant; a NetBox failure removes the Factum row.
func (ctrl *Controller) ApiCustomerCreate(c *echo.Context) error {
	var dto models.CustomerDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row := customerFromDTO(dto)
	if strings.TrimSpace(row.Name) == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if row.Netbox {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox customers cannot be changed here")
		if err != nil {
			_ = ctrl.DB.Delete(&row)
			return httpErrorJSON(c, err)
		}
		if err := netbox.PublishCustomer(nb, row); err != nil {
			_ = ctrl.DB.Delete(&row)
			return netboxUpstream(c, err)
		}
	}
	return c.JSON(http.StatusCreated, row)
}

func customerFromDTO(dto models.CustomerDTO) models.Customer {
	return models.Customer{
		Name:               dto.Name,
		Postaladdress1:     dto.Postaladdress1,
		Postaladdress2:     dto.Postaladdress2,
		Postalcity:         dto.Postalcity,
		Postalzipcode:      dto.Postalzipcode,
		Country:            dto.Country,
		OrganizationNumber: dto.OrganizationNumber,
		Netbox:             dto.Netbox,
	}
}

func applyCustomerDTO(row *models.Customer, dto models.CustomerDTO) {
	row.Name = dto.Name
	row.Postaladdress1 = dto.Postaladdress1
	row.Postaladdress2 = dto.Postaladdress2
	row.Postalcity = dto.Postalcity
	row.Postalzipcode = dto.Postalzipcode
	row.Country = dto.Country
	row.OrganizationNumber = dto.OrganizationNumber
	if row.Netbox || dto.Netbox {
		row.Netbox = true
	}
}

// ApiCustomerUpdate rejects edits to customers synced from Lime (the existing
// row's Source == "lime") before delegating to the generic CRUD handler for
// everything else. Lime-sourced fields get overwritten wholesale on the
// next sync run (SaveCustomer in internal/lime/lime.go), so letting an edit
// through the API would just have it silently discarded on the next sync -
// better to reject it upfront than have an edit mysteriously disappear.
// A customer marked Netbox is patched in NetBox before the Factum row changes.
func (ctrl *Controller) ApiCustomerUpdate(customers *SecureCRUDHandler[models.Customer, models.CustomerDTO]) echo.HandlerFunc {
	return func(c *echo.Context) error {
		id, err := echo.PathParam[uint](c, "id")
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
		}
		var existing models.Customer
		if err := ctrl.DB.First(&existing, id).Error; err != nil {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
		}
		if existing.Source == "lime" {
			return c.JSON(http.StatusForbidden, map[string]any{"error": "customers synced from Lime cannot be edited"})
		}
		raw, err := readAndRestoreBody(c)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
		}
		var dto models.CustomerDTO
		if err := json.Unmarshal(raw, &dto); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
		}
		if existing.Netbox || dto.Netbox {
			next := existing
			applyCustomerDTO(&next, dto)
			nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox customers cannot be changed here")
			if err != nil {
				return httpErrorJSON(c, err)
			}
			if err := netbox.PublishCustomer(nb, next); err != nil {
				return netboxUpstream(c, err)
			}
			if err := ctrl.DB.Save(&next).Error; err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
			}
			return c.JSON(http.StatusOK, next)
		}
		return customers.Update(c)
	}
}

// ApiCustomerDelete removes a locally-created customer. Lime-synced rows are
// rejected the same way as updates (they'd just reappear on the next Lime
// sync). A customer that still has services is also rejected: those rows
// would be left pointing at a missing company. CustomerContact join rows
// are not independent records, so they're removed in the same transaction
// rather than treated as a blocker.
func (ctrl *Controller) ApiCustomerDelete(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": err.Error()})
	}
	var existing models.Customer
	if err := ctrl.DB.First(&existing, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if existing.Source == "lime" {
		return c.JSON(http.StatusForbidden, map[string]any{"error": "customers synced from Lime cannot be deleted"})
	}

	var serviceCount int64
	if err := ctrl.DB.Model(&models.Service{}).Where("customer_id = ?", existing.ID).Count(&serviceCount).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if serviceCount > 0 {
		return c.JSON(http.StatusConflict, map[string]any{
			"error": fmt.Sprintf("customer has %d service(s) and cannot be deleted", serviceCount),
		})
	}
	if existing.Netbox {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox customers cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if err := netbox.DeleteFactumTenant(nb, existing.ID); err != nil {
			return netboxUpstream(c, err)
		}
	}

	if err := ctrl.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("customer_id = ?", existing.ID).Delete(&models.CustomerContact{}).Error; err != nil {
			return err
		}
		return tx.Delete(&existing).Error
	}); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func readAndRestoreBody(c *echo.Context) ([]byte, error) {
	raw, err := io.ReadAll(c.Request().Body)
	if err != nil {
		return nil, err
	}
	c.Request().Body = io.NopCloser(bytes.NewReader(raw))
	return raw, nil
}
