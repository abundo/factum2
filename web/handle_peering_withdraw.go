package web

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

func (ctrl *Controller) ApiPeeringPrefixListWithdraw(c *echo.Context) error {
	if err := rejectApplyToken(c); err != nil {
		return peeringWriteError(c, err)
	}
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	plans, err := peering.PlanPrefixListWithdraw(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	for _, plan := range plans {
		redacted, err := ctrl.commitWithdraw(c, id, plan)
		if err != nil {
			if redacted != "" {
				recErr := peering.RecordApply(ctrl.DB, plan.DeviceID, []peering.PushTarget{{
					Kind: peering.KindPrefixList, ID: id,
				}}, nil, "failed", redacted)
				if recErr != nil {
					slog.Error("peering withdraw record failed", "error", recErr.Error())
				}
				return peeringWriteError(c, &peering.StatusError{Status: http.StatusBadGateway, Message: redacted})
			}
			return peeringWriteError(c, err)
		}
		if err := peering.ClearDeviceObject(ctrl.DB, plan.DeviceID, peering.KindPrefixList, id); err != nil {
			return peeringWriteError(c, err)
		}
	}
	return c.JSON(http.StatusOK, map[string]int{"devices": len(plans)})
}

// commitWithdraw pushes the remove blob only. It does not read the running
// config. A configure-session error comes back redacted.
func (ctrl *Controller) commitWithdraw(c *echo.Context, listID uint, plan peering.WithdrawDevice) (string, error) {
	applier, err := ctrl.openWithdraw(c, plan.DeviceID)
	if err != nil {
		return "", err
	}
	name := "peering-list-" + strconv.FormatUint(uint64(listID), 10)
	if err := applier.ApplyCLISession(name, plan.Commands, peeringCommitComment(sessionUserLabel(c))); err != nil {
		redacted := peering.RedactSecrets(err.Error(), nil)
		slog.Error("peering withdraw failed", "error", redacted)
		return redacted, err
	}
	return "", nil
}

func (ctrl *Controller) openWithdraw(c *echo.Context, deviceID uint) (drivers.CLISessionApplier, error) {
	unavailable := &peering.StatusError{Status: http.StatusBadRequest, Message: "device session unavailable"}
	var device models.Device
	if err := ctrl.DB.First(&device, deviceID).Error; err != nil {
		return nil, unavailable
	}
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return nil, unavailable
	}
	creds, err := ctrl.deviceSyncCredentials(device.Name)
	if err != nil {
		return nil, unavailable
	}
	client, err := ctrl.newDriverForDevice(&device, creds, settings, sessionUserLabel(c))
	if err != nil || client == nil {
		return nil, unavailable
	}
	applier, ok := client.(drivers.CLISessionApplier)
	if !ok {
		return nil, &peering.StatusError{Status: http.StatusBadRequest, Message: "device does not apply CLI sessions"}
	}
	return applier, nil
}
