package web

import (
	"net/http"

	"github.com/abundo/factum2/internal/peering"
	"github.com/labstack/echo/v5"
)

// ApiPeeringPrefixListDrift compares stored prefixes with RIPEstat.
// It does not dial a router and does not write entries. A service token may call it.
func (ctrl *Controller) ApiPeeringPrefixListDrift(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var asn *uint64
	if c.Request().ContentLength != 0 {
		var body struct {
			ASN *uint64 `json:"asn"`
		}
		if err := bindPeering(c, &body); err != nil {
			return peeringWriteError(c, err)
		}
		asn = body.ASN
	}
	report, err := peering.DriftPrefixList(c.Request().Context(), ctrl.DB, id, asn)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, report)
}
