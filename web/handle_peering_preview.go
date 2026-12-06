package web

import (
	"net/http"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

type previewBody struct {
	AcknowledgeTransitFilter bool `json:"acknowledge_transit_filter"`
	CheckASN                 bool `json:"check_asn"`
}

func (ctrl *Controller) ApiPeeringSessionPreview(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	body, err := bindPreview(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	view, err := peering.PreviewSession(ctrl.DB, id, peering.PreviewInput{
		AcknowledgeTransitFilter: body.AcknowledgeTransitFilter,
	})
	if err != nil {
		return peeringWriteError(c, err)
	}
	return ctrl.finishPeeringPreview(c, view, body.CheckASN)
}

func (ctrl *Controller) ApiPeeringTablePreview(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	body, err := bindPreview(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	view, err := peering.PreviewTable(ctrl.DB, id, peering.PreviewInput{
		AcknowledgeTransitFilter: body.AcknowledgeTransitFilter,
	})
	if err != nil {
		return peeringWriteError(c, err)
	}
	return ctrl.finishPeeringPreview(c, view, body.CheckASN)
}

func bindPreview(c *echo.Context) (previewBody, error) {
	var body previewBody
	if c.Request().ContentLength == 0 {
		return body, nil
	}
	if err := c.Bind(&body); err != nil {
		return body, errPeeringJSON
	}
	return body, nil
}

// finishPeeringPreview returns the command slice. It does not log that slice.
// The default request does not dial. check_asn reads running-config and
// does not write.
func (ctrl *Controller) finishPeeringPreview(c *echo.Context, view *peering.Preview, checkASN bool) error {
	if !checkASN {
		return c.JSON(http.StatusOK, view)
	}
	status, err := ctrl.readPeeringASN(c, view.DeviceID, view.ProcessASN)
	if err != nil {
		return peeringWriteError(c, err)
	}
	view.ASNCheck = status
	return c.JSON(http.StatusOK, view)
}

func (ctrl *Controller) readPeeringASN(c *echo.Context, deviceID uint, processASN int64) (string, error) {
	unavailable := &peering.StatusError{Status: http.StatusBadRequest, Message: "bgp asn check unavailable"}
	var device models.Device
	if err := ctrl.DB.First(&device, deviceID).Error; err != nil {
		return "", unavailable
	}
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return "", unavailable
	}
	creds, err := ctrl.deviceSyncCredentials(device.Name)
	if err != nil {
		return "", unavailable
	}
	client, err := ctrl.newDriverForDevice(&device, creds, settings, sessionUserLabel(c))
	if err != nil || client == nil {
		return "", unavailable
	}
	cfg, err := client.RunningConfigGet(false)
	if err != nil || cfg == nil {
		return "", unavailable
	}
	return peering.ClassifyBGPConfig(processASN, cfg.ConfigStr)
}
