package web

import (
	"net/http"

	"github.com/abundo/factum2/internal/peering"
	"github.com/labstack/echo/v5"
)

type fetchSourcesBody struct {
	Sources []peering.FetchSourceInput `json:"sources"`
}

func (ctrl *Controller) ApiPeeringFetchSourceList(c *echo.Context) error {
	rows, err := peering.ListFetchSources(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringFetchSourcePut(c *echo.Context) error {
	var body fetchSourcesBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.UpdateFetchSources(ctrl.DB, body.Sources); err != nil {
		return peeringWriteError(c, err)
	}
	rows, err := peering.ListFetchSources(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}
