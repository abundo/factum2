package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/monitor/dashboard"
	"github.com/abundo/factum2/internal/monitor/sla"
	"github.com/abundo/factum2/internal/providers/promql"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

func dashboardError(c *echo.Context, err error) error {
	var e *dashboard.Error
	if errors.As(err, &e) {
		body := map[string]any{"error": e.Message}
		if e.Reason != "" {
			body["reason"] = e.Reason
		}
		return c.JSON(e.Status, body)
	}
	return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
}

func (ctrl *Controller) requireNativeDashboards(c *echo.Context) error {
	s, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil || s == nil || s.NativeDashboardsEnabled == nil || !*s.NativeDashboardsEnabled {
		return echo.NewHTTPError(http.StatusNotFound, "native dashboards are disabled")
	}
	return nil
}

func (ctrl *Controller) metricQueryDeps() dashboard.QueryDeps {
	s, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil || s == nil {
		return dashboard.QueryDeps{}
	}
	deps := dashboard.QueryDeps{}
	if base := promql.QueryBaseFromReloadURL(s.PrometheusReloadURL); base != "" {
		deps.PromQL = promql.New(base)
	}
	if vm := strings.TrimRight(strings.TrimSpace(s.VictoriaMetricsURL), "/"); vm != "" {
		deps.Native = promql.New(vm)
	}
	return deps
}

// ApiMonitoringDashboardsList is GET /api/monitoring/dashboards.
func (ctrl *Controller) ApiMonitoringDashboardsList(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	rows, err := dashboard.List(ctrl.DB)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"dashboards": rows})
}

// ApiMonitoringDashboardsCreate is POST /api/monitoring/dashboards.
func (ctrl *Controller) ApiMonitoringDashboardsCreate(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	userID, ok := mapsUserID(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication required"})
	}
	var in dashboard.CreateInput
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := dashboard.Create(ctrl.DB, userID, in)
	if err != nil {
		return dashboardError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

// ApiMonitoringDashboardsGet is GET /api/monitoring/dashboards/:id.
func (ctrl *Controller) ApiMonitoringDashboardsGet(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	row, err := dashboard.Get(ctrl.DB, id)
	if err != nil {
		return dashboardError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

// ApiMonitoringDashboardsPut is PUT /api/monitoring/dashboards/:id.
func (ctrl *Controller) ApiMonitoringDashboardsPut(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	userID, ok := mapsUserID(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication required"})
	}
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var in dashboard.SaveInput
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := dashboard.Save(ctrl.DB, id, userID, in)
	if err != nil {
		return dashboardError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

// ApiMonitoringResourceDashboard is GET /api/monitoring/resources/:kind/:id/dashboard.
func (ctrl *Controller) ApiMonitoringResourceDashboard(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	kind := strings.TrimSpace(c.Param("kind"))
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	row, err := dashboard.BuiltinForResource(kind, uint(id))
	if err != nil {
		return dashboardError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

// ApiMonitoringSLA is GET /api/monitoring/resources/:kind/:id/sla.
func (ctrl *Controller) ApiMonitoringSLA(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	kind := strings.TrimSpace(c.Param("kind"))
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid id")
	}
	end := time.Now().UTC()
	start := end.Add(-24 * time.Hour)
	if s := c.QueryParam("start"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid start")
		}
		start = t.UTC()
	}
	if s := c.QueryParam("end"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid end")
		}
		end = t.UTC()
	}
	settings, _ := util.GetOrCreateSettings(ctrl.DB)
	var historyFrom time.Time
	if settings != nil {
		if s := strings.TrimSpace(settings.SLAHistoryStartsAt); s != "" {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				historyFrom = t.UTC()
			}
		}
	}
	excl, err := sla.LoadExclusions(c.Request().Context(), ctrl.DB, kind, uint(id), start, end)
	if err != nil {
		return err
	}
	var checkID uint
	if s := c.QueryParam("check_id"); s != "" {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid check_id")
		}
		checkID = uint(v)
	}
	rep, err := sla.Compute(c.Request().Context(), ctrl.DB, sla.ComputeInput{
		ResourceKind:  kind,
		ResourceID:    uint(id),
		CheckID:       checkID,
		PerspectiveID: strings.TrimSpace(c.QueryParam("perspective_id")),
		Start:         start,
		End:           end,
		HistoryFrom:   historyFrom,
		Exclusions:    excl,
		IncludeRaw:    c.QueryParam("raw") == "1",
	})
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, rep)
}

type metricsRangeBody struct {
	Source       string `json:"source"`
	Metric       string `json:"metric"`
	ResourceKind string `json:"resource_kind"`
	ResourceID   uint   `json:"resource_id"`
	Start        string `json:"start"`
	End          string `json:"end"`
	StepSeconds  int    `json:"step_seconds"`
	RateWindow   string `json:"rate_window"`
	Query        string `json:"query"`
	Format       string `json:"format"` // json (default) | csv
}

// ApiMetricsRange is POST /api/metrics/range.
func (ctrl *Controller) ApiMetricsRange(c *echo.Context) error {
	if err := ctrl.requireNativeDashboards(c); err != nil {
		return err
	}
	var body metricsRangeBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	req := dashboard.RangeRequest{
		Source:       body.Source,
		Metric:       body.Metric,
		ResourceKind: body.ResourceKind,
		ResourceID:   body.ResourceID,
		RateWindow:   body.RateWindow,
	}
	if body.StepSeconds > 0 {
		req.Step = time.Duration(body.StepSeconds) * time.Second
	}
	if body.Start != "" {
		t, err := time.Parse(time.RFC3339, body.Start)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid start"})
		}
		req.Start = t.UTC()
	}
	if body.End != "" {
		t, err := time.Parse(time.RFC3339, body.End)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid end"})
		}
		req.End = t.UTC()
	}
	raw := strings.TrimSpace(body.Query)
	if raw != "" {
		user, ok := c.Get("user").(models.User)
		if !ok || !user.HasRole("admin") {
			return echo.NewHTTPError(http.StatusForbidden, "raw PromQL requires admin")
		}
		req.RawQuery = raw
		if req.Source == "" {
			req.Source = "prometheus"
		}
	}
	res, err := dashboard.ResolveRange(c.Request().Context(), ctrl.DB, ctrl.metricQueryDeps(), req)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if strings.EqualFold(body.Format, "csv") {
		c.Response().Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.Response().Header().Set("Content-Disposition", "attachment; filename=\"metrics.csv\"")
		return c.String(http.StatusOK, dashboard.FormatCSV(res))
	}
	return c.JSON(http.StatusOK, res)
}
