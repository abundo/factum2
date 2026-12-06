package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/internal/worker"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

func peeringWriteError(c *echo.Context, err error) error {
	var se *peering.StatusError
	if errors.As(err, &se) {
		return c.JSON(se.Status, map[string]string{"error": se.Message})
	}
	if errors.Is(err, errPeeringBadID) || errors.Is(err, errPeeringJSON) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

var (
	errPeeringBadID = errors.New("bad id")
	errPeeringJSON  = errors.New("invalid json")
)

func peeringParamID(c *echo.Context) (uint, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return 0, errPeeringBadID
	}
	return uint(id), nil
}

func bindPeering(c *echo.Context, dst any) error {
	if err := c.Bind(dst); err != nil {
		return errPeeringJSON
	}
	return nil
}

type prefixListBody struct {
	Name   string `json:"name"`
	Family string `json:"family"`
	Origin string `json:"origin"`
	ASSet  string `json:"as_set"`
	MaxLen int    `json:"max_len"`
}

func (b prefixListBody) input() peering.PrefixListInput {
	return peering.PrefixListInput{Name: b.Name, Family: b.Family, Origin: b.Origin, ASSet: b.ASSet, MaxLen: b.MaxLen}
}

type prefixListDetail struct {
	models.PeeringPrefixList
	Entries []models.PeeringPrefixEntry `json:"entries"`
	Pending *peering.PendingDiff        `json:"pending"`
	Push    peering.PushProgress        `json:"push"`
}

type entriesBody struct {
	Entries []entryBody `json:"entries"`
}

type entryBody struct {
	Prefix string `json:"prefix"`
	GE     *int   `json:"ge"`
	LE     *int   `json:"le"`
	Seq    int    `json:"seq"`
}

type routeMapBody struct {
	Name   string `json:"name"`
	Family string `json:"family"`
}

type routeMapDetail struct {
	models.PeeringRouteMap
	Clauses []models.PeeringRouteMapClause `json:"clauses"`
}

type clausesBody struct {
	Clauses []clauseBody `json:"clauses"`
}

type clauseBody struct {
	Seq               int    `json:"seq"`
	Action            string `json:"action"`
	MatchPrefixListID *uint  `json:"match_prefix_list_id"`
	SetLocalPref      *int   `json:"set_local_pref"`
	SetPrepend        *int   `json:"set_prepend"`
	SetCommunity      string `json:"set_community"`
}

type policiesBody struct {
	Policies []policyBody `json:"policies"`
}

type policyBody struct {
	Relationship             string `json:"relationship"`
	Direction                string `json:"direction"`
	ObjectKind               string `json:"object_kind"`
	ObjectID                 uint   `json:"object_id"`
	AcknowledgeTransitFilter bool   `json:"acknowledge_transit_filter"`
}

func (ctrl *Controller) ApiPeeringPrefixListList(c *echo.Context) error {
	rows, err := peering.ListPrefixLists(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringPrefixListGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, entries, err := peering.GetPrefixList(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if entries == nil {
		entries = []models.PeeringPrefixEntry{}
	}
	pending, err := peering.PendingPrefixDiff(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	progress, err := peering.PrefixListPushProgress(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, prefixListDetail{
		PeeringPrefixList: *row, Entries: entries, Pending: pending, Push: progress,
	})
}

func (ctrl *Controller) ApiPeeringPrefixListCreate(c *echo.Context) error {
	var body prefixListBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreatePrefixList(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringPrefixListUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body prefixListBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdatePrefixList(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringPrefixListDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeletePrefixList(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringPrefixEntriesReplace(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body entriesBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	inputs := make([]peering.EntryInput, len(body.Entries))
	for i, e := range body.Entries {
		inputs[i] = peering.EntryInput{Prefix: e.Prefix, GE: e.GE, LE: e.LE, Seq: e.Seq}
	}
	if err := peering.ReplaceEntries(ctrl.DB, id, inputs); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringRouteMapList(c *echo.Context) error {
	rows, err := peering.ListRouteMaps(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringRouteMapGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, clauses, err := peering.GetRouteMap(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if clauses == nil {
		clauses = []models.PeeringRouteMapClause{}
	}
	return c.JSON(http.StatusOK, routeMapDetail{PeeringRouteMap: *row, Clauses: clauses})
}

func (ctrl *Controller) ApiPeeringRouteMapCreate(c *echo.Context) error {
	var body routeMapBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateRouteMap(ctrl.DB, peering.RouteMapInput{Name: body.Name, Family: body.Family})
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringRouteMapUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body routeMapBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateRouteMap(ctrl.DB, id, peering.RouteMapInput{Name: body.Name, Family: body.Family})
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringRouteMapDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteRouteMap(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringClausesReplace(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body clausesBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	inputs := make([]peering.ClauseInput, len(body.Clauses))
	for i, clause := range body.Clauses {
		inputs[i] = peering.ClauseInput{
			Seq: clause.Seq, Action: clause.Action, MatchPrefixListID: clause.MatchPrefixListID,
			SetLocalPref: clause.SetLocalPref, SetPrepend: clause.SetPrepend, SetCommunity: clause.SetCommunity,
		}
	}
	if err := peering.ReplaceClauses(ctrl.DB, id, inputs); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringRelationshipList(c *echo.Context) error {
	rows, err := peering.ListRelationshipPolicies(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringRelationshipPut(c *echo.Context) error {
	var body policiesBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	cells := make([]peering.PolicyCell, len(body.Policies))
	for i, p := range body.Policies {
		cells[i] = peering.PolicyCell{
			Relationship: p.Relationship, Direction: p.Direction,
			ObjectKind: p.ObjectKind, ObjectID: p.ObjectID,
			AcknowledgeTransitFilter: p.AcknowledgeTransitFilter,
		}
	}
	if err := peering.PutRelationshipPolicies(ctrl.DB, cells); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringPrefixListFetch(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	list, _, err := peering.GetPrefixList(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if list.Origin != "irr" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "list origin is not irr"})
	}
	row := models.PeeringFetchRequest{ListID: &id, State: "queued"}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	job, results, err := ctrl.RemoteManager.StartJob("sync", ctrl.currentUsername(c), []string{worker.PeeringIRRTarget})
	if err != nil {
		_ = ctrl.DB.Delete(&row).Error
		if errors.Is(err, worker.ErrSyncAlreadyRunning) {
			return c.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to dispatch sync request"})
	}
	task := results[0]
	if task.Matched == 0 {
		return c.JSON(http.StatusBadGateway, map[string]any{
			"error": "no connected worker node handles this sync target", "job_id": job.ID, "task_id": task.TaskID,
		})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"status": "queued", "target": worker.PeeringIRRTarget, "job_id": job.ID, "task_id": task.TaskID,
	})
}

func (ctrl *Controller) ApiPeeringChangeList(c *echo.Context) error {
	rows, err := peering.ListChanges(ctrl.DB, nil, c.QueryParam("state"))
	if err != nil {
		return peeringWriteError(c, err)
	}
	if rows == nil {
		rows = []peering.ChangeView{}
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringPrefixListChanges(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	rows, err := peering.ListChanges(ctrl.DB, &id, c.QueryParam("state"))
	if err != nil {
		return peeringWriteError(c, err)
	}
	if rows == nil {
		rows = []peering.ChangeView{}
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringChangeAccept(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.AcceptChange(ctrl.DB, id, ctrl.currentUsername(c)); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringChangeReject(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.RejectChange(ctrl.DB, id, ctrl.currentUsername(c)); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
