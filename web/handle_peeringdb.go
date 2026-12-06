package web

import (
	"net/http"
	"strings"

	"github.com/abundo/factum2/internal/mail"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

type peeringSettingsPut struct {
	APIKey *string `json:"peeringdb_api_key"`
	Clear  bool    `json:"peeringdb_api_key_clear"`
	Notify *string `json:"peering_notify_to"`
}

type acceptCandidateBody struct {
	DeviceID    uint `json:"device_id"`
	InterfaceID uint `json:"interface_id"`
	TableID     uint `json:"table_id"`
}

func (ctrl *Controller) ApiPeeringSettingsGet(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, peeringSettingsJSON(settings))
}

func (ctrl *Controller) ApiPeeringSettingsPut(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	var body peeringSettingsPut
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid json"})
	}
	switch {
	case body.Clear:
		settings.PeeringDBAPIKey = ""
	case body.APIKey != nil && strings.TrimSpace(*body.APIKey) != "":
		settings.PeeringDBAPIKey = strings.TrimSpace(*body.APIKey)
	}
	if body.Notify != nil {
		settings.PeeringNotifyTo = strings.Join(mail.ParseRecipients(*body.Notify), "\n")
	}
	if err := saveSettings(ctrl.DB, settings); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, peeringSettingsJSON(settings))
}

func peeringSettingsJSON(settings *models.Settings) map[string]any {
	return map[string]any{
		"peeringdb_api_key_set": settings.PeeringDBAPIKey != "",
		"peering_notify_to":     settings.PeeringNotifyTo,
	}
}

func (ctrl *Controller) ApiPeeringCandidateList(c *echo.Context) error {
	rows, err := peering.ListCandidates(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if rows == nil {
		rows = []peering.Candidate{}
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringDBRefresh(c *echo.Context) error {
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	n, err := peering.Refresh(c.Request().Context(), ctrl.DB, settings.PeeringDBAPIKey)
	if err != nil {
		return peeringWriteError(c, err)
	}
	// The fetch runs in this process. There is no peeringdb job target, so
	// the response has no job id.
	return c.JSON(http.StatusOK, map[string]any{"candidates": n})
}

func (ctrl *Controller) ApiPeeringCandidateAccept(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body acceptCandidateBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	rows, err := peering.AcceptCandidate(ctrl.DB, id, peering.AcceptInput{
		DeviceID: body.DeviceID, InterfaceID: body.InterfaceID, TableID: body.TableID,
	})
	if err != nil {
		return peeringWriteError(c, err)
	}
	out := make([]sessionDTO, len(rows))
	for i := range rows {
		out[i] = sessionJSON(rows[i])
	}
	return c.JSON(http.StatusCreated, map[string]any{"sessions": out})
}

func (ctrl *Controller) ApiPeeringCandidateDismiss(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DismissCandidate(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
