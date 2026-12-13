package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/monitor"
	"github.com/labstack/echo/v5"
)

// ApiMonitoringChecks is GET /api/monitoring/checks.
func (ctrl *Controller) ApiMonitoringChecks(c *echo.Context) error {
	f := monitor.ListChecksFilter{
		CheckType:    strings.TrimSpace(c.QueryParam("check_type")),
		ResourceKind: strings.TrimSpace(c.QueryParam("resource_kind")),
		ActiveOnly:   c.QueryParam("active") == "1" || strings.EqualFold(c.QueryParam("active"), "true"),
	}
	if s := c.QueryParam("resource_id"); s != "" {
		id, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid resource_id")
		}
		f.ResourceID = uint(id)
	}
	rows, err := monitor.ListChecks(c.Request().Context(), ctrl.DB, f)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"checks": rows})
}

// ApiMonitoringResourceStatus is GET /api/monitoring/resources/:kind/:id/status.
func (ctrl *Controller) ApiMonitoringResourceStatus(c *echo.Context) error {
	kind := strings.TrimSpace(c.Param("kind"))
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	st, err := monitor.ResourceCheckStatus(c.Request().Context(), ctrl.DB, kind, uint(id))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, st)
}

// ApiMonitoringCollectors is GET /api/monitoring/collectors (admin).
func (ctrl *Controller) ApiMonitoringCollectors(c *echo.Context) error {
	type row struct {
		CollectorID       string `json:"collector_id"`
		Site              string `json:"site"`
		Capabilities      string `json:"capabilities"`
		LastSeen          any    `json:"last_seen"`
		Version           string `json:"version"`
		DesiredGeneration uint64 `json:"desired_generation"`
	}
	var cols []row
	if err := ctrl.DB.WithContext(c.Request().Context()).
		Table("monitor_collectors").
		Select("collector_id, site, capabilities, last_seen, version, desired_generation").
		Order("collector_id").
		Find(&cols).Error; err != nil {
		return err
	}
	if cols == nil {
		cols = []row{}
	}
	return c.JSON(http.StatusOK, map[string]any{"collectors": cols})
}
