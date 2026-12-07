package web

import (
	"net/http"
	"strconv"

	"github.com/abundo/factum2/internal/peering"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

type localASBody struct {
	ASN         int64  `json:"asn"`
	Name        string `json:"name"`
	IpamASNID   *uint  `json:"ipam_asn_id"`
	Description string `json:"description"`
}

type routerBody struct {
	DeviceID  uint   `json:"device_id"`
	LocalASID uint   `json:"local_as_id"`
	RouterID  string `json:"router_id"`
}

type tableBody struct {
	DeviceID  uint   `json:"device_id"`
	VRFName   string `json:"vrf_name"`
	IpamVRFID *uint  `json:"ipam_vrf_id"`
}

type ixBody struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	PeeringDB  *int64 `json:"peeringdb_ix_id"`
	ImportKind string `json:"import_policy_kind"`
	ImportID   *uint  `json:"import_policy_id"`
	ExportKind string `json:"export_policy_kind"`
	ExportID   *uint  `json:"export_policy_id"`
	Enabled    *bool  `json:"enabled"`
}

type ixLANBody struct {
	PeeringDB *int64 `json:"peeringdb_ixlan_id"`
	Prefix4   string `json:"prefix4"`
	Prefix6   string `json:"prefix6"`
	RSASN     *int64 `json:"rs_asn"`
}

type ixAttBody struct {
	DeviceID    uint   `json:"device_id"`
	InterfaceID uint   `json:"interface_id"`
	LocalIP4    string `json:"local_ip4"`
	LocalIP6    string `json:"local_ip6"`
}

type pniBody struct {
	Name        string `json:"name"`
	DeviceID    uint   `json:"device_id"`
	InterfaceID uint   `json:"interface_id"`
	LocalIP4    string `json:"local_ip4"`
	PeerIP4     string `json:"peer_ip4"`
	LocalIP6    string `json:"local_ip6"`
	PeerIP6     string `json:"peer_ip6"`
	RemoteASN   *int64 `json:"remote_asn"`
	Enabled     *bool  `json:"enabled"`
}

type groupBody struct {
	TableID         uint    `json:"table_id"`
	Name            string  `json:"name"`
	RemoteASN       *int64  `json:"remote_asn"`
	MD5Secret       *string `json:"md5_secret"`
	GTSMHops        *int    `json:"gtsm_hops"`
	BFDEnabled      *bool   `json:"bfd_enabled"`
	BFDMinTxMs      *int    `json:"bfd_min_tx_ms"`
	BFDMinRxMs      *int    `json:"bfd_min_rx_ms"`
	BFDMultiplier   *int    `json:"bfd_multiplier"`
	ImportKind      string  `json:"import_policy_kind"`
	ImportID        *uint   `json:"import_policy_id"`
	ExportKind      string  `json:"export_policy_kind"`
	ExportID        *uint   `json:"export_policy_id"`
	GracefulRestart *bool   `json:"graceful_restart"`
	GRRestartSec    *int    `json:"gr_restart_sec"`
	GRStaleSec      *int    `json:"gr_stale_sec"`
	Relationship    string  `json:"relationship"`
	Multihop        *bool   `json:"multihop"`
	LocalASID       *uint   `json:"local_as_id"`
}

type sessionBody struct {
	TableID         uint    `json:"table_id"`
	GroupID         *uint   `json:"group_id"`
	Kind            string  `json:"kind"`
	IXAttachmentID  *uint   `json:"ix_attachment_id"`
	PNIID           *uint   `json:"pni_id"`
	PeerIP4         string  `json:"peer_ip4"`
	PeerIP6         string  `json:"peer_ip6"`
	RemoteASN       *int64  `json:"remote_asn"`
	MD5Secret       *string `json:"md5_secret"`
	MD5Clear        *bool   `json:"md5_clear"`
	GTSMHops        *int    `json:"gtsm_hops"`
	BFDEnabled      *bool   `json:"bfd_enabled"`
	BFDMinTxMs      *int    `json:"bfd_min_tx_ms"`
	BFDMinRxMs      *int    `json:"bfd_min_rx_ms"`
	BFDMultiplier   *int    `json:"bfd_multiplier"`
	Import4Kind     string  `json:"import4_policy_kind"`
	Import4ID       *uint   `json:"import4_policy_id"`
	Export4Kind     string  `json:"export4_policy_kind"`
	Export4ID       *uint   `json:"export4_policy_id"`
	Import6Kind     string  `json:"import6_policy_kind"`
	Import6ID       *uint   `json:"import6_policy_id"`
	Export6Kind     string  `json:"export6_policy_kind"`
	Export6ID       *uint   `json:"export6_policy_id"`
	GracefulRestart *bool   `json:"graceful_restart"`
	GRRestartSec    *int    `json:"gr_restart_sec"`
	GRStaleSec      *int    `json:"gr_stale_sec"`
	Relationship    string  `json:"relationship"`
	Multihop        *bool   `json:"multihop"`
	LocalASID       *uint   `json:"local_as_id"`
	MaxPrefix       *int    `json:"max_prefix"`
	MaxPrefixSource string  `json:"max_prefix_source"`
	MaxPrefixAction string  `json:"max_prefix_action"`
	Enabled         *bool   `json:"enabled"`
	Description     string  `json:"description"`
}

type spoofBody struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	PNIID        uint   `json:"pni_id"`
	Family       string `json:"family"`
	PrefixListID uint   `json:"prefix_list_id"`
}

type groupDTO struct {
	models.PeeringGroup
	MD5Set bool `json:"md5_set"`
}

type sessionDTO struct {
	models.PeeringSession
	MD5Set bool `json:"md5_set"`
}

func (b localASBody) input() peering.LocalASInput {
	return peering.LocalASInput{ASN: b.ASN, Name: b.Name, IpamASNID: b.IpamASNID, Description: b.Description, LinkIPAM: b.IpamASNID == nil}
}

func (b routerBody) input() peering.RouterInput {
	return peering.RouterInput{DeviceID: b.DeviceID, LocalASID: b.LocalASID, RouterID: b.RouterID}
}

func (b tableBody) input() peering.TableInput {
	return peering.TableInput{DeviceID: b.DeviceID, VRFName: b.VRFName, IpamVRFID: b.IpamVRFID}
}

func (b ixBody) input() peering.IXInput {
	return peering.IXInput{
		Name: b.Name, Slug: b.Slug, PeeringDB: b.PeeringDB,
		ImportKind: b.ImportKind, ImportID: b.ImportID, ExportKind: b.ExportKind, ExportID: b.ExportID, Enabled: b.Enabled,
	}
}

func (b ixLANBody) input() peering.IXLANInput {
	return peering.IXLANInput{PeeringDB: b.PeeringDB, Prefix4: b.Prefix4, Prefix6: b.Prefix6, RSASN: b.RSASN}
}

func (b ixAttBody) input() peering.IXAttachmentInput {
	return peering.IXAttachmentInput{DeviceID: b.DeviceID, InterfaceID: b.InterfaceID, LocalIP4: b.LocalIP4, LocalIP6: b.LocalIP6}
}

func (b pniBody) input() peering.PNIInput {
	return peering.PNIInput{
		Name: b.Name, DeviceID: b.DeviceID, InterfaceID: b.InterfaceID,
		LocalIP4: b.LocalIP4, PeerIP4: b.PeerIP4, LocalIP6: b.LocalIP6, PeerIP6: b.PeerIP6,
		RemoteASN: b.RemoteASN, Enabled: b.Enabled,
	}
}

func (b groupBody) input() peering.GroupInput {
	in := peering.GroupInput{
		TableID: b.TableID, Name: b.Name, RemoteASN: b.RemoteASN,
		GTSMHops: b.GTSMHops, BFDEnabled: b.BFDEnabled, BFDMinTxMs: b.BFDMinTxMs, BFDMinRxMs: b.BFDMinRxMs, BFDMultiplier: b.BFDMultiplier,
		ImportKind: b.ImportKind, ImportID: b.ImportID, ExportKind: b.ExportKind, ExportID: b.ExportID,
		GracefulRestart: b.GracefulRestart, GRRestartSec: b.GRRestartSec, GRStaleSec: b.GRStaleSec,
		Relationship: b.Relationship, Multihop: b.Multihop, LocalASID: b.LocalASID,
	}
	if b.MD5Secret != nil {
		in.MD5Present = true
		in.MD5Secret = *b.MD5Secret
	}
	return in
}

func (b sessionBody) input() peering.SessionInput {
	in := peering.SessionInput{
		TableID: b.TableID, GroupID: b.GroupID, Kind: b.Kind, IXAttachmentID: b.IXAttachmentID, PNIID: b.PNIID,
		PeerIP4: b.PeerIP4, PeerIP6: b.PeerIP6, RemoteASN: b.RemoteASN, MD5Clear: b.MD5Clear,
		GTSMHops: b.GTSMHops, BFDEnabled: b.BFDEnabled, BFDMinTxMs: b.BFDMinTxMs, BFDMinRxMs: b.BFDMinRxMs, BFDMultiplier: b.BFDMultiplier,
		Import4Kind: b.Import4Kind, Import4ID: b.Import4ID, Export4Kind: b.Export4Kind, Export4ID: b.Export4ID,
		Import6Kind: b.Import6Kind, Import6ID: b.Import6ID, Export6Kind: b.Export6Kind, Export6ID: b.Export6ID,
		GracefulRestart: b.GracefulRestart, LocalASID: b.LocalASID, GRRestartSec: b.GRRestartSec, GRStaleSec: b.GRStaleSec,
		Relationship: b.Relationship, Multihop: b.Multihop, MaxPrefix: b.MaxPrefix,
		MaxPrefixSource: b.MaxPrefixSource, MaxPrefixAction: b.MaxPrefixAction, Enabled: b.Enabled, Description: b.Description,
	}
	if b.MD5Secret != nil {
		in.MD5Present = true
		in.MD5Secret = *b.MD5Secret
	}
	return in
}

func (b spoofBody) input() peering.SpoofACLInput {
	return peering.SpoofACLInput{Name: b.Name, Kind: b.Kind, PNIID: b.PNIID, Family: b.Family, PrefixListID: b.PrefixListID}
}

func groupJSON(row models.PeeringGroup) groupDTO {
	set := row.MD5Secret != ""
	row.MD5Secret = ""
	return groupDTO{PeeringGroup: row, MD5Set: set}
}

func sessionJSON(row models.PeeringSession) sessionDTO {
	set := row.MD5Secret != ""
	row.MD5Secret = ""
	return sessionDTO{PeeringSession: row, MD5Set: set}
}

func groupsJSON(rows []models.PeeringGroup) []groupDTO {
	out := make([]groupDTO, len(rows))
	for i := range rows {
		out[i] = groupJSON(rows[i])
	}
	return out
}

func sessionsJSON(rows []models.PeeringSession) []sessionDTO {
	out := make([]sessionDTO, len(rows))
	for i := range rows {
		out[i] = sessionJSON(rows[i])
	}
	return out
}

func optionalQueryUint(c *echo.Context, name string) (uint, error) {
	raw := c.QueryParam(name)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || n == 0 {
		return 0, errPeeringBadID
	}
	return uint(n), nil
}

func (ctrl *Controller) ApiPeeringLocalASList(c *echo.Context) error {
	rows, err := peering.ListLocalAS(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringLocalASGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetLocalAS(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringLocalASCreate(c *echo.Context) error {
	var body localASBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateLocalAS(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringLocalASUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body localASBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateLocalAS(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringLocalASDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteLocalAS(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringRouterList(c *echo.Context) error {
	rows, err := peering.ListRouters(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringRouterGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetRouter(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringRouterCreate(c *echo.Context) error {
	var body routerBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateRouter(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringRouterUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body routerBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateRouter(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringRouterDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteRouter(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringTableList(c *echo.Context) error {
	rows, err := peering.ListTables(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringTableGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetTable(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringTableCreate(c *echo.Context) error {
	var body tableBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateTable(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringTableUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body tableBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateTable(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringTableDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteTable(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringIXList(c *echo.Context) error {
	rows, err := peering.ListIX(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringIXGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetIX(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringIXCreate(c *echo.Context) error {
	var body ixBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateIX(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringIXUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body ixBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateIX(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringIXDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteIX(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringIXLANList(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	rows, err := peering.ListIXLANs(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringIXLANCreate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body ixLANBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateIXLAN(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringIXLANUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body ixLANBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateIXLAN(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringIXLANDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteIXLAN(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringIXAttachmentList(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	rows, err := peering.ListIXAttachments(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringIXAttachmentCreate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body ixAttBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateIXAttachment(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringIXAttachmentUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body ixAttBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateIXAttachment(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringIXAttachmentDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteIXAttachment(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringPNIList(c *echo.Context) error {
	rows, err := peering.ListPNIs(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringPNIGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetPNI(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringPNICreate(c *echo.Context) error {
	var body pniBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreatePNI(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringPNIUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body pniBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdatePNI(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringPNIDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeletePNI(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringGroupList(c *echo.Context) error {
	rows, err := peering.ListGroups(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, groupsJSON(rows))
}

func (ctrl *Controller) ApiPeeringGroupGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetGroup(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, groupJSON(*row))
}

func (ctrl *Controller) ApiPeeringGroupCreate(c *echo.Context) error {
	var body groupBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateGroup(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, groupJSON(*row))
}

func (ctrl *Controller) ApiPeeringGroupUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body groupBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateGroup(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, groupJSON(*row))
}

func (ctrl *Controller) ApiPeeringGroupDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteGroup(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiPeeringSessionList(c *echo.Context) error {
	deviceID, err := optionalQueryUint(c, "device_id")
	if err != nil {
		return peeringWriteError(c, err)
	}
	tableID, err := optionalQueryUint(c, "table_id")
	if err != nil {
		return peeringWriteError(c, err)
	}
	rows, err := peering.ListSessions(ctrl.DB, peering.SessionFilter{DeviceID: deviceID, TableID: tableID, Kind: c.QueryParam("kind")})
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, sessionsJSON(rows))
}

func (ctrl *Controller) ApiPeeringSessionGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetSession(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, sessionJSON(*row))
}

func (ctrl *Controller) ApiPeeringSessionCreate(c *echo.Context) error {
	var body sessionBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateSession(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, sessionJSON(*row))
}

func (ctrl *Controller) ApiPeeringSessionUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body sessionBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	if done, err := ctrl.guardPushedDisable(c, id, body); done || err != nil {
		return err
	}
	row, err := peering.UpdateSession(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, sessionJSON(*row))
}

func (ctrl *Controller) ApiPeeringSessionDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return ctrl.deletePeeringSession(c, id)
}

func (ctrl *Controller) ApiPeeringSpoofList(c *echo.Context) error {
	rows, err := peering.ListSpoofACLs(ctrl.DB)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiPeeringSpoofGet(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.GetSpoofACL(ctrl.DB, id)
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringSpoofCreate(c *echo.Context) error {
	var body spoofBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.CreateSpoofACL(ctrl.DB, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiPeeringSpoofUpdate(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	var body spoofBody
	if err := bindPeering(c, &body); err != nil {
		return peeringWriteError(c, err)
	}
	row, err := peering.UpdateSpoofACL(ctrl.DB, id, body.input())
	if err != nil {
		return peeringWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiPeeringSpoofDelete(c *echo.Context) error {
	id, err := peeringParamID(c)
	if err != nil {
		return peeringWriteError(c, err)
	}
	if err := peering.DeleteSpoofACL(ctrl.DB, id); err != nil {
		return peeringWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
