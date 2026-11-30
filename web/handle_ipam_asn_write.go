package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

type asnWriteBody struct {
	ASN         int64  `json:"asn"`
	RIR         string `json:"rir"`
	Role        string `json:"role"`
	Description string `json:"description"`
	Netbox      bool   `json:"netbox"`
}

type routeTargetWriteBody struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Netbox      bool   `json:"netbox"`
}

func (ctrl *Controller) ApiIpamASNCreate(c *echo.Context) error {
	var body asnWriteBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if body.ASN <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "asn is required"})
	}
	row := models.IpamASN{
		ASN:         body.ASN,
		RIR:         strings.TrimSpace(body.RIR),
		Role:        strings.TrimSpace(body.Role),
		Description: strings.TrimSpace(body.Description),
		Source:      models.VRFSourceFactum,
	}
	if body.Netbox {
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		rirID, err := nb.RIRIDByName(row.RIR)
		if err != nil {
			return ipamWriteError(c, netboxUpstreamErr(err))
		}
		id, err := nb.CreateASN(row.ASN, rirID, row.Description)
		if err != nil {
			return ipamWriteError(c, netboxUpstreamErr(err))
		}
		row.Source = models.VRFSourceNetbox
		row.NetboxID = id
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		if row.NetboxID != 0 {
			nb, _ := ctrl.netboxClientIfConfigured()
			if nb != nil {
				_ = nb.DeleteASN(row.NetboxID)
			}
		}
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamASNUpdate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var row models.IpamASN
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "ASN not found"})
		}
		return ipamWriteError(c, err)
	}
	var body asnWriteBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if body.ASN <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "asn is required"})
	}
	row.ASN = body.ASN
	row.RIR = strings.TrimSpace(body.RIR)
	row.Role = strings.TrimSpace(body.Role)
	row.Description = strings.TrimSpace(body.Description)
	if row.NetboxID != 0 || row.Source == models.VRFSourceNetbox || body.Netbox {
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		rirID, err := nb.RIRIDByName(row.RIR)
		if err != nil {
			return ipamWriteError(c, netboxUpstreamErr(err))
		}
		changes := map[string]any{"asn": row.ASN, "rir": rirID, "description": row.Description}
		if row.NetboxID == 0 {
			nid, err := nb.CreateASN(row.ASN, rirID, row.Description)
			if err != nil {
				return ipamWriteError(c, netboxUpstreamErr(err))
			}
			row.NetboxID = nid
		} else if err := nb.UpdateASN(row.NetboxID, changes); err != nil {
			return ipamWriteError(c, netboxUpstreamErr(err))
		}
		row.Source = models.VRFSourceNetbox
	}
	if err := ctrl.DB.Save(&row).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiIpamASNDelete(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var row models.IpamASN
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "ASN not found"})
		}
		return ipamWriteError(c, err)
	}
	if row.NetboxID != 0 || row.Source == models.VRFSourceNetbox {
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeleteASN(row.NetboxID); err != nil {
				return ipamWriteError(c, netboxUpstreamErr(err))
			}
		}
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiIpamRouteTargetCreate(c *echo.Context) error {
	var body routeTargetWriteBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	row := models.IpamRouteTarget{
		Name:        name,
		Description: strings.TrimSpace(body.Description),
		Source:      models.VRFSourceFactum,
	}
	if body.Netbox {
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		id, err := nb.CreateRouteTarget(row.Name, row.Description)
		if err != nil {
			return ipamWriteError(c, netboxUpstreamErr(err))
		}
		row.Source = models.VRFSourceNetbox
		row.NetboxID = id
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		if row.NetboxID != 0 {
			nb, _ := ctrl.netboxClientIfConfigured()
			if nb != nil {
				_ = nb.DeleteRouteTarget(row.NetboxID)
			}
		}
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamRouteTargetUpdate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var row models.IpamRouteTarget
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "route target not found"})
		}
		return ipamWriteError(c, err)
	}
	var body routeTargetWriteBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "name is required"})
	}
	row.Name = name
	row.Description = strings.TrimSpace(body.Description)
	if row.NetboxID != 0 || row.Source == models.VRFSourceNetbox || body.Netbox {
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		if row.NetboxID == 0 {
			nid, err := nb.CreateRouteTarget(row.Name, row.Description)
			if err != nil {
				return ipamWriteError(c, netboxUpstreamErr(err))
			}
			row.NetboxID = nid
		} else if err := nb.UpdateRouteTarget(row.NetboxID, map[string]any{"name": row.Name, "description": row.Description}); err != nil {
			return ipamWriteError(c, netboxUpstreamErr(err))
		}
		row.Source = models.VRFSourceNetbox
	}
	if err := ctrl.DB.Save(&row).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiIpamRouteTargetDelete(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var row models.IpamRouteTarget
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "route target not found"})
		}
		return ipamWriteError(c, err)
	}
	if row.NetboxID != 0 || row.Source == models.VRFSourceNetbox {
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeleteRouteTarget(row.NetboxID); err != nil {
				return ipamWriteError(c, netboxUpstreamErr(err))
			}
		}
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
