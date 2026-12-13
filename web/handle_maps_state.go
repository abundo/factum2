package web

import (
	"net/http"
	"strings"

	"github.com/abundo/factum2/internal/maps"
	"github.com/abundo/factum2/internal/providers/icingastatus"
	"github.com/abundo/factum2/internal/providers/librenmsstatus"
	"github.com/abundo/factum2/internal/providers/promql"
	"github.com/abundo/factum2/internal/util"
	"github.com/labstack/echo/v5"
)

// mapLiveDeps builds read clients from Settings. Tests may override
// Controller.mapLiveDepsFn.
func (ctrl *Controller) mapLiveDeps() (maps.LiveDeps, error) {
	if ctrl.mapLiveDepsFn != nil {
		return ctrl.mapLiveDepsFn()
	}
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return maps.LiveDeps{}, err
	}
	base := promql.QueryBaseFromReloadURL(settings.PrometheusReloadURL)
	deps := maps.LiveDeps{
		PromQL:   promql.New(base),
		Icinga:   icingastatus.New(settings.IcingaApiURL, settings.IcingaApiUser, settings.IcingaApiPass),
		LibreNMS: librenmsstatus.New(settings.LibrenmsApiURL, settings.LibrenmsApiToken),
	}
	if settings.VictoriaMetricsURL != "" {
		deps.Native = promql.New(strings.TrimRight(strings.TrimSpace(settings.VictoriaMetricsURL), "/"))
	}
	return deps, nil
}

// ApiMapsState is GET /api/maps/:id/state — live utilization/status snapshot.
// Prefer polling this over a WebSocket for M2 reliability. Layout JSON is
// unchanged; live values are never stored in map revisions.
func (ctrl *Controller) ApiMapsState(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	deps, err := ctrl.mapLiveDeps()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	snap, err := maps.State(c.Request().Context(), ctrl.DB, id, deps)
	if err != nil {
		return mapsError(c, err)
	}
	return c.JSON(http.StatusOK, snap)
}
