package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

func catalogSlug(name, slug string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		slug = models.Slugify(name)
	}
	return slug
}

func (ctrl *Controller) ApiCreateManufacturer(c *echo.Context) error {
	var dto models.ManufacturerDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	row := models.Manufacturer{Name: name, Slug: catalogSlug(name, dto.Slug), Source: "factum"}
	if dto.Netbox {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox manufacturers cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		id, err := nb.CreateManufacturer(row.Name, row.Slug)
		if err != nil {
			return netboxUpstream(c, err)
		}
		row.Source = "netbox"
		row.NetboxID = id
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		if row.NetboxID != 0 {
			nb, _ := ctrl.netboxClientIfConfigured()
			if nb != nil {
				_ = nb.DeleteManufacturer(row.NetboxID)
			}
		}
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiUpdateManufacturer(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.Manufacturer
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.ManufacturerDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	row.Name = name
	row.Slug = catalogSlug(name, dto.Slug)
	if row.Source == "netbox" || row.NetboxID != 0 || dto.Netbox {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox manufacturers cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if row.NetboxID == 0 {
			nid, err := nb.CreateManufacturer(row.Name, row.Slug)
			if err != nil {
				return netboxUpstream(c, err)
			}
			row.NetboxID = nid
		} else if err := nb.UpdateManufacturer(row.NetboxID, map[string]any{"name": row.Name, "slug": row.Slug}); err != nil {
			return netboxUpstream(c, err)
		}
		row.Source = "netbox"
	}
	if err := ctrl.DB.Save(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiDeleteManufacturer(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.Manufacturer
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if row.NetboxID != 0 || row.Source == "netbox" {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox manufacturers cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeleteManufacturer(row.NetboxID); err != nil {
				return netboxUpstream(c, err)
			}
		}
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiCreatePlatform(c *echo.Context) error {
	var dto models.PlatformDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	row := models.Platform{Name: name, Slug: catalogSlug(name, dto.Slug), ManufacturerID: dto.ManufacturerID, Source: "factum"}
	if dto.Netbox {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox platforms cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		mfrID, err := ctrl.manufacturerNetboxID(dto.ManufacturerID, false)
		if err != nil {
			return httpErrorJSON(c, err)
		}
		id, err := nb.CreatePlatform(row.Name, row.Slug, mfrID)
		if err != nil {
			return netboxUpstream(c, err)
		}
		row.Source = "netbox"
		row.NetboxID = id
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		if row.NetboxID != 0 {
			nb, _ := ctrl.netboxClientIfConfigured()
			if nb != nil {
				_ = nb.DeletePlatform(row.NetboxID)
			}
		}
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiUpdatePlatform(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.Platform
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.PlatformDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	row.Name = name
	row.Slug = catalogSlug(name, dto.Slug)
	row.ManufacturerID = dto.ManufacturerID
	if row.Source == "netbox" || row.NetboxID != 0 || dto.Netbox {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox platforms cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		mfrID, err := ctrl.manufacturerNetboxID(row.ManufacturerID, false)
		if err != nil {
			return httpErrorJSON(c, err)
		}
		changes := map[string]any{"name": row.Name, "slug": row.Slug}
		if mfrID != 0 {
			changes["manufacturer"] = mfrID
		}
		if row.NetboxID == 0 {
			nid, err := nb.CreatePlatform(row.Name, row.Slug, mfrID)
			if err != nil {
				return netboxUpstream(c, err)
			}
			row.NetboxID = nid
		} else if err := nb.UpdatePlatform(row.NetboxID, changes); err != nil {
			return netboxUpstream(c, err)
		}
		row.Source = "netbox"
	}
	if err := ctrl.DB.Save(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiDeletePlatform(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.Platform
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if row.NetboxID != 0 || row.Source == "netbox" {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox platforms cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeletePlatform(row.NetboxID); err != nil {
				return netboxUpstream(c, err)
			}
		}
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiCreateDeviceType(c *echo.Context) error {
	var dto models.DeviceTypeDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	model := strings.TrimSpace(dto.Model)
	if model == "" || dto.ManufacturerID == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "model and manufacturer_id are required"})
	}
	row := models.DeviceType{
		ManufacturerID: dto.ManufacturerID,
		Model:          model,
		Slug:           catalogSlug(model, dto.Slug),
		PlatformID:     dto.PlatformID,
		VM:             dto.VM,
		HeightTicks:    dto.HeightTicks,
		FullDepth:      dto.FullDepth,
		FrontImage:     dto.FrontImage,
		RearImage:      dto.RearImage,
		Source:         "factum",
	}
	publish := dto.Netbox && !dto.VM
	if publish {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox device types cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		mfrID, err := ctrl.manufacturerNetboxID(row.ManufacturerID, true)
		if err != nil {
			return httpErrorJSON(c, err)
		}
		platID, err := ctrl.deviceTypeNetboxPlatform(row.PlatformID)
		if err != nil {
			return httpErrorJSON(c, err)
		}
		id, err := nb.CreateDeviceType(mfrID, row.Model, row.Slug, deviceTypeUHeight(row.HeightTicks), deviceTypeFullDepth(row.FullDepth), platID)
		if err != nil {
			return netboxUpstream(c, err)
		}
		row.Source = "netbox"
		row.NetboxID = id
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		if row.NetboxID != 0 {
			nb, _ := ctrl.netboxClientIfConfigured()
			if nb != nil {
				_ = nb.DeleteDeviceType(row.NetboxID)
			}
		}
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, row)
}

// deviceTypeNetboxPlatform is the NetBox platform id for default_platform.
// A Factum platform id of 0 clears it. A platform that is not in NetBox is an error.
func (ctrl *Controller) deviceTypeNetboxPlatform(id uint) (uint, error) {
	if id == 0 {
		return 0, nil
	}
	var plat models.Platform
	if err := ctrl.DB.First(&plat, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, echo.NewHTTPError(http.StatusBadRequest, "platform not found")
		}
		return 0, err
	}
	if plat.NetboxID == 0 {
		return 0, echo.NewHTTPError(http.StatusBadRequest, "platform is not in NetBox")
	}
	return plat.NetboxID, nil
}

func (ctrl *Controller) manufacturerNetboxID(id uint, required bool) (uint, error) {
	if id == 0 {
		if required {
			return 0, echo.NewHTTPError(http.StatusBadRequest, "manufacturer is not in NetBox")
		}
		return 0, nil
	}
	var mfr models.Manufacturer
	if err := ctrl.DB.First(&mfr, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, echo.NewHTTPError(http.StatusBadRequest, "manufacturer not found")
		}
		return 0, err
	}
	if mfr.NetboxID == 0 && required {
		return 0, echo.NewHTTPError(http.StatusBadRequest, "manufacturer is not in NetBox")
	}
	return mfr.NetboxID, nil
}

func deviceTypeUHeight(ticks *int) float64 {
	if ticks == nil {
		return 0
	}
	return float64(*ticks) / 2
}

func (ctrl *Controller) ApiDeleteDeviceType(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.DeviceType
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if row.NetboxID != 0 || row.Source == "netbox" {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox device types cannot be changed here")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeleteDeviceType(row.NetboxID); err != nil {
				return netboxUpstream(c, err)
			}
		}
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func deviceTypeFullDepth(full *bool) bool {
	return full != nil && *full
}
