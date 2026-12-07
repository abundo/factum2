package web

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/drivers"
	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

type applyBody struct {
	AcknowledgeTransitFilter bool  `json:"acknowledge_transit_filter"`
	TableID                  *uint `json:"table_id"`
}

func (ctrl *Controller) ApiPeeringSessionApply(c *echo.Context) error {
	if err := rejectApplyToken(c); err != nil {
		return peeringWriteError(c, err)
	}
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	body, err := bindApply(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	session, err := peering.GetSession(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if body.TableID != nil && *body.TableID != session.TableID {
		return peeringWriteError(c, &peering.StatusError{Status: http.StatusConflict, Message: "table does not match the session"})
	}
	view, err := peering.PreviewSession(ctrl.DB, id, peering.PreviewInput{
		AcknowledgeTransitFilter: body.AcknowledgeTransitFilter,
	})
	if err != nil {
		return peeringWriteError(c, err)
	}
	// eosELINESession stores this as factum-eline-peering-<id>.
	name := "peering-" + strconv.FormatUint(uint64(id), 10)
	return ctrl.finishApply(c, view, name, view.SessionIDs)
}

func (ctrl *Controller) ApiPeeringTableApply(c *echo.Context) error {
	if err := rejectApplyToken(c); err != nil {
		return peeringWriteError(c, err)
	}
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	body, err := bindApply(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	view, err := peering.PreviewTable(ctrl.DB, id, peering.PreviewInput{
		AcknowledgeTransitFilter: body.AcknowledgeTransitFilter,
	})
	if err != nil {
		return peeringWriteError(c, err)
	}
	// eosELINESession stores this as factum-eline-peering-table-<id>.
	name := "peering-table-" + strconv.FormatUint(uint64(id), 10)
	return ctrl.finishApply(c, view, name, view.SessionIDs)
}

func bindApply(c *echo.Context) (applyBody, error) {
	var body applyBody
	if c.Request().ContentLength == 0 {
		return body, nil
	}
	if err := c.Bind(&body); err != nil {
		return body, errPeeringJSON
	}
	return body, nil
}

func rejectApplyToken(c *echo.Context) error {
	if c.Get("auth_method") == "token" {
		return &peering.StatusError{Status: http.StatusForbidden, Message: "service token cannot apply"}
	}
	return nil
}

func peeringPushFlags(c *echo.Context) (push, force bool, err error) {
	push = c.QueryParam("push") == "true"
	force = c.QueryParam("force") == "true"
	if push && force {
		err = &peering.StatusError{Status: http.StatusBadRequest, Message: "push and force are exclusive"}
	}
	return push, force, err
}

// peeringCommitComment is the configure-session comment. The username is
// reduced to the charset sanitizeCommitComment will not treat as syntax.
// The comment never carries a secret or a prefix-list body.
func peeringCommitComment(label string) string {
	var b strings.Builder
	for _, r := range label {
		if peeringCommentRune(r) {
			b.WriteRune(r)
		}
	}
	who := strings.Join(strings.Fields(b.String()), " ")
	if who == "" {
		return "factum peering"
	}
	return "factum peering by " + who
}

func peeringCommentRune(r rune) bool {
	switch {
	case r >= 'A' && r <= 'Z':
		return true
	case r >= 'a' && r <= 'z':
		return true
	case r >= '0' && r <= '9':
		return true
	case r == ' ' || r == '.' || r == '_' || r == '@' || r == '-':
		return true
	default:
		return false
	}
}

// finishApply dials only after the plan exists. Push rows move after
// ApplyCLISession returns nil. The response is the push state, not the slice.
func (ctrl *Controller) finishApply(c *echo.Context, view *peering.Preview, name string, sessionIDs []uint) error {
	redacted, err := ctrl.commitPeering(c, view, name)
	if err != nil {
		if redacted != "" {
			if recErr := peering.RecordApply(ctrl.DB, view.DeviceID, view.Targets, sessionIDs, "failed", redacted); recErr != nil {
				slog.Error("peering apply record failed", "error", recErr.Error())
			}
			return peeringWriteError(c, &peering.StatusError{Status: http.StatusBadGateway, Message: redacted})
		}
		return peeringWriteError(c, err)
	}
	if err := peering.RecordApply(ctrl.DB, view.DeviceID, view.Targets, sessionIDs, "pushed", ""); err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{"push_state": "pushed"})
}

// commitPeering returns the redacted configure-session error. A pre-dial
// failure has an empty redacted string and does not change push rows.
func (ctrl *Controller) commitPeering(c *echo.Context, view *peering.Preview, name string) (string, error) {
	applier, err := ctrl.openPeeringApply(c, view)
	if err != nil {
		return "", err
	}
	if err := applier.ApplyCLISession(name, view.Commands, peeringCommitComment(sessionUserLabel(c))); err != nil {
		redacted := peering.RedactSecrets(err.Error(), view.Secrets)
		logPeeringApply(view, name, redacted)
		return redacted, err
	}
	logPeeringApply(view, name, "")
	return "", nil
}

// logPeeringApply is the apply info line: device, configure-session name,
// table VRF, and how many commands were sent. The command list stays out
// of the log. error is the redacted configure-session failure, when there
// is one.
func logPeeringApply(view *peering.Preview, name, redacted string) {
	args := []any{
		"device", view.DeviceName,
		"session", name,
		"vrf", view.VRF,
		"commands", len(view.Commands),
	}
	if redacted != "" {
		args = append(args, "error", redacted)
	}
	slog.Info("peering apply", args...)
}

func (ctrl *Controller) openPeeringApply(c *echo.Context, view *peering.Preview) (drivers.CLISessionApplier, error) {
	unavailable := &peering.StatusError{Status: http.StatusBadRequest, Message: "bgp asn check unavailable"}
	var device models.Device
	if err := ctrl.DB.First(&device, view.DeviceID).Error; err != nil {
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
	cfg, err := client.RunningConfigGet(false)
	if err != nil || cfg == nil {
		return nil, unavailable
	}
	if _, err := peering.ClassifyBGPConfig(view.ProcessASN, cfg.ConfigStr); err != nil {
		return nil, err
	}
	return applier, nil
}

// applyNeighborRemoval pushes `no neighbor` for a session that is leaving
// the device. The session row itself is not marked pushed.
func (ctrl *Controller) applyNeighborRemoval(c *echo.Context, row *models.PeeringSession) error {
	deleted := make([]string, 0, 2)
	if row.PeerIP4 != "" {
		deleted = append(deleted, row.PeerIP4)
	}
	if row.PeerIP6 != "" {
		deleted = append(deleted, row.PeerIP6)
	}
	view, err := peering.PreviewSession(ctrl.DB, row.ID, peering.PreviewInput{
		DeletedNeighbors: deleted,
	})
	if err != nil {
		return err
	}
	name := "peering-" + strconv.FormatUint(uint64(row.ID), 10)
	redacted, err := ctrl.commitPeering(c, view, name)
	if err != nil {
		if redacted != "" {
			ids := append(append([]uint{}, view.SessionIDs...), row.ID)
			if recErr := peering.RecordApply(ctrl.DB, view.DeviceID, view.Targets, ids, "failed", redacted); recErr != nil {
				slog.Error("peering apply record failed", "error", recErr.Error())
			}
			return &peering.StatusError{Status: http.StatusBadGateway, Message: redacted}
		}
		return err
	}
	return peering.RecordApply(ctrl.DB, view.DeviceID, view.Targets, view.SessionIDs, "pushed", "")
}

func (ctrl *Controller) deletePeeringSession(c *echo.Context, id uint) error {
	row, err := peering.GetSession(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if row.PushState != "pushed" {
		if err := peering.DeleteSession(ctrl.DB, id); err != nil {
			return peeringWriteError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}
	push, force, err := peeringPushFlags(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if !push && !force {
		return peeringWriteError(c, &peering.StatusError{Status: http.StatusConflict, Message: "session is pushed"})
	}
	if err := rejectApplyToken(c); err != nil {
		return peeringWriteError(c, err)
	}
	if force {
		slog.Info("peering session forgotten without push", "session_id", id)
		if err := ctrl.DB.Model(&models.PeeringSession{}).Where("id = ?", id).
			Update("last_error", peering.ForgottenWithoutPush).Error; err != nil {
			return peeringWriteError(c, err)
		}
		if err := ctrl.DB.Delete(&models.PeeringSession{}, id).Error; err != nil {
			return peeringWriteError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}
	if err := ctrl.applyNeighborRemoval(c, row); err != nil {
		return peeringWriteError(c, err)
	}
	if err := ctrl.DB.Delete(&models.PeeringSession{}, id).Error; err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// guardPushedDisable handles enabled=false on a session that is already on
// the device. A plain save would leave the neighbor in place.
func (ctrl *Controller) guardPushedDisable(c *echo.Context, id uint, body sessionBody) (bool, error) {
	if body.Enabled == nil || *body.Enabled {
		return false, nil
	}
	cur, err := peering.GetSession(ctrl.DB, id)
	if err != nil {
		return true, peeringWriteError(c, err)
	}
	if cur.PushState != "pushed" {
		return false, nil
	}
	push, force, err := peeringPushFlags(c)
	if err != nil {
		return true, peeringWriteError(c, err)
	}
	if !push && !force {
		return true, peeringWriteError(c, &peering.StatusError{Status: http.StatusConflict, Message: "session is pushed"})
	}
	if err := rejectApplyToken(c); err != nil {
		return true, peeringWriteError(c, err)
	}
	if force {
		row, err := peering.UpdateSession(ctrl.DB, id, body.input())
		if err != nil {
			return true, peeringWriteError(c, err)
		}
		if err := ctrl.DB.Model(&models.PeeringSession{}).Where("id = ?", id).Updates(map[string]any{
			"push_state": "none",
			"last_error": peering.ForgottenWithoutPush,
		}).Error; err != nil {
			return true, peeringWriteError(c, err)
		}
		slog.Info("peering session forgotten without push", "session_id", id)
		row.PushState = "none"
		row.LastError = peering.ForgottenWithoutPush
		return true, c.JSON(http.StatusOK, sessionJSON(*row))
	}
	if err := ctrl.applyNeighborRemoval(c, cur); err != nil {
		return true, peeringWriteError(c, err)
	}
	row, err := peering.UpdateSession(ctrl.DB, id, body.input())
	if err != nil {
		return true, peeringWriteError(c, err)
	}
	if err := ctrl.DB.Model(&models.PeeringSession{}).Where("id = ?", id).Updates(map[string]any{
		"push_state": "none",
		"last_error": "",
	}).Error; err != nil {
		return true, peeringWriteError(c, err)
	}
	row.PushState = "none"
	row.LastError = ""
	return true, c.JSON(http.StatusOK, sessionJSON(*row))
}
