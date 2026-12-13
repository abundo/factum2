package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/monitor/alert"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

// ApiMonitoringIncidents is GET /api/monitoring/incidents.
func (ctrl *Controller) ApiMonitoringIncidents(c *echo.Context) error {
	f := alert.ListIncidentsFilter{
		Status:       strings.TrimSpace(c.QueryParam("status")),
		ResourceKind: strings.TrimSpace(c.QueryParam("resource_kind")),
		Fingerprint:  strings.TrimSpace(c.QueryParam("fingerprint")),
	}
	if s := c.QueryParam("resource_id"); s != "" {
		id, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid resource_id")
		}
		f.ResourceID = uint(id)
	}
	rows, err := alert.ListIncidents(c.Request().Context(), ctrl.DB, f)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"incidents": rows})
}

// ApiMonitoringIncidentGet is GET /api/monitoring/incidents/:id.
func (ctrl *Controller) ApiMonitoringIncidentGet(c *echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	var inc models.MonitorIncident
	if err := ctrl.DB.WithContext(c.Request().Context()).First(&inc, id).Error; err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "incident not found")
	}
	events, err := alert.ListIncidentEvents(c.Request().Context(), ctrl.DB, inc.ID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"incident": inc, "events": events})
}

type ackBody struct {
	Reason string `json:"reason"`
}

// ApiMonitoringIncidentAck is POST /api/monitoring/incidents/:id/ack.
func (ctrl *Controller) ApiMonitoringIncidentAck(c *echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	var body ackBody
	_ = c.Bind(&body)
	actor := sessionUserLabel(c)
	if actor == "" {
		actor = ctrl.currentUsername(c)
	}
	if actor == "" {
		actor = "operator"
	}
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return err
	}
	inc, err := alert.AckIncident(c.Request().Context(), ctrl.DB, uint(id), actor, strings.TrimSpace(body.Reason), time.Now().UTC(), alert.PolicyFromSettings(settings))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"incident": inc})
}

// ApiMonitoringSilencesList is GET /api/monitoring/silences.
func (ctrl *Controller) ApiMonitoringSilencesList(c *echo.Context) error {
	rows, err := alert.ListSilences(c.Request().Context(), ctrl.DB, 200)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"silences": rows})
}

type silenceBody struct {
	ScopeKind           string `json:"scope_kind"`
	ResourceKind        string `json:"resource_kind"`
	ResourceID          uint   `json:"resource_id"`
	CheckID             uint   `json:"check_id"`
	Fingerprint         string `json:"fingerprint"`
	StartsAt            string `json:"starts_at"`
	EndsAt              string `json:"ends_at"`
	Reason              string `json:"reason"`
	MaintenanceWindowID *uint  `json:"maintenance_window_id"`
}

// ApiMonitoringSilencesCreate is POST /api/monitoring/silences.
func (ctrl *Controller) ApiMonitoringSilencesCreate(c *echo.Context) error {
	var body silenceBody
	if err := c.Bind(&body); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid body")
	}
	starts, err := time.Parse(time.RFC3339, strings.TrimSpace(body.StartsAt))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "starts_at must be RFC3339")
	}
	ends, err := time.Parse(time.RFC3339, strings.TrimSpace(body.EndsAt))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "ends_at must be RFC3339")
	}
	author := sessionUserLabel(c)
	if author == "" {
		author = ctrl.currentUsername(c)
	}
	s := &models.MonitorSilence{
		ScopeKind:           body.ScopeKind,
		ResourceKind:        body.ResourceKind,
		ResourceID:          body.ResourceID,
		CheckID:             body.CheckID,
		Fingerprint:         body.Fingerprint,
		StartsAt:            starts.UTC(),
		EndsAt:              ends.UTC(),
		Reason:              body.Reason,
		Author:              author,
		MaintenanceWindowID: body.MaintenanceWindowID,
	}
	if err := alert.CreateSilence(c.Request().Context(), ctrl.DB, s); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusCreated, map[string]any{"silence": s})
}

// ApiMonitoringOutbox is GET /api/monitoring/outbox (admin).
func (ctrl *Controller) ApiMonitoringOutbox(c *echo.Context) error {
	rows, err := alert.ListOutbox(c.Request().Context(), ctrl.DB, strings.TrimSpace(c.QueryParam("status")), 100)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"outbox": rows})
}
