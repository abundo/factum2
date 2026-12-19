package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/internal/optical"
	"github.com/abundo/factum2/internal/util"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

func (ctrl *Controller) ApiIpamIPRangeList(c *echo.Context) error {
	var items []models.IpamIPRange
	if err := ctrl.DB.Order("start_address").Find(&items).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, items)
}

func (ctrl *Controller) ApiIpamIPRangeCreate(c *echo.Context) error {
	var row models.IpamIPRange
	if err := c.Bind(&row); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := normalizeIPRange(&row); err != nil {
		return httpErrorJSON(c, err)
	}
	row.ID = 0
	row.NetboxID = 0
	row.Source = models.VRFSourceFactum
	if err := ctrl.DB.Create(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamIPRangeUpdate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var existing models.IpamIPRange
	if err := ctrl.DB.First(&existing, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if existing.NetboxID != 0 || existing.Source == models.VRFSourceNetbox {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "a NetBox IP range is read-only here"})
	}
	var dto models.IpamIPRange
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := normalizeIPRange(&dto); err != nil {
		return httpErrorJSON(c, err)
	}
	existing.StartAddress = dto.StartAddress
	existing.EndAddress = dto.EndAddress
	existing.Size = dto.Size
	existing.VRF = dto.VRF
	existing.Status = dto.Status
	existing.Role = dto.Role
	existing.Description = dto.Description
	existing.Comments = dto.Comments
	existing.Tenant = dto.Tenant
	existing.MarkPopulated = dto.MarkPopulated
	existing.MarkUtilized = dto.MarkUtilized
	if err := ctrl.DB.Save(&existing).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, existing)
}

func (ctrl *Controller) ApiIpamIPRangeDelete(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var existing models.IpamIPRange
	if err := ctrl.DB.First(&existing, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if existing.NetboxID != 0 || existing.Source == models.VRFSourceNetbox {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "a NetBox IP range is read-only here"})
	}
	if err := ctrl.DB.Delete(&existing).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func normalizeIPRange(row *models.IpamIPRange) error {
	row.StartAddress = strings.TrimSpace(row.StartAddress)
	row.EndAddress = strings.TrimSpace(row.EndAddress)
	if row.StartAddress == "" || row.EndAddress == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "start_address and end_address are required")
	}
	row.VRF = strings.TrimSpace(row.VRF)
	row.Status = strings.TrimSpace(row.Status)
	if row.Status == "" {
		row.Status = "active"
	}
	row.Role = strings.TrimSpace(row.Role)
	row.Description = strings.TrimSpace(row.Description)
	row.Tenant = strings.TrimSpace(row.Tenant)
	return nil
}

func (ctrl *Controller) ApiDeviceJournals(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var items []models.JournalEntry
	if err := ctrl.DB.Where("device_id = ?", id).Order("created DESC, id DESC").Find(&items).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, items)
}

func (ctrl *Controller) ApiDeviceJournalCreate(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var device models.Device
	if err := ctrl.DB.First(&device, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "device not found"})
	}
	var dto struct {
		Kind     string `json:"kind"`
		Comments string `json:"comments"`
	}
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	comments := strings.TrimSpace(dto.Comments)
	if comments == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "comments are required"})
	}
	kind := strings.TrimSpace(dto.Kind)
	if kind == "" {
		kind = "info"
	}
	now := time.Now().UTC()
	entry := models.JournalEntry{
		DeviceID:  device.ID,
		Kind:      kind,
		Comments:  comments,
		CreatedBy: ctrl.currentUsername(c),
		Created:   &now,
	}
	if device.NetboxID != 0 && device.CfSource == "netbox" {
		nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured")
		if err != nil {
			return httpErrorJSON(c, err)
		}
		nbID, err := createNetboxJournal(nb, device, kind, comments)
		if err != nil {
			return netboxUpstream(c, err)
		}
		entry.NetboxID = nbID
	}
	if err := ctrl.DB.Create(&entry).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, entry)
}

func (ctrl *Controller) ApiDeviceJournalDelete(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	jid, err := echo.PathParam[uint](c, "journal_id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var entry models.JournalEntry
	if err := ctrl.DB.Where("id = ? AND device_id = ?", jid, id).First(&entry).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	if entry.NetboxID != 0 {
		nb, err := ctrl.netboxClientIfConfigured()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
		}
		if nb != nil {
			if err := nb.RestDelete("/api/extras/journal-entries/" + strconv.FormatUint(uint64(entry.NetboxID), 10) + "/"); err != nil {
				return netboxUpstream(c, err)
			}
		}
	}
	if err := ctrl.DB.Delete(&entry).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

func createNetboxJournal(nb *netboxtool.NetboxClient, device models.Device, kind, comments string) (uint, error) {
	objectType := "dcim.device"
	if device.VM {
		objectType = "virtualization.virtualmachine"
	}
	var out struct {
		ID uint `json:"id"`
	}
	err := nb.RestPost("/api/extras/journal-entries/", map[string]any{
		"assigned_object_type": objectType,
		"assigned_object_id":   device.NetboxID,
		"kind":                 kind,
		"comments":             comments,
	}, &out)
	if err != nil {
		return 0, err
	}
	return out.ID, nil
}

func (ctrl *Controller) ApiAttachments(c *echo.Context) error {
	kind := strings.TrimSpace(c.QueryParam("kind"))
	id := parseUintQuery(c, "id")
	if kind == "" || id == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "kind and id are required"})
	}
	var items []models.ImageAttachment
	if err := ctrl.DB.Where("object_kind = ? AND object_id = ?", kind, id).Order("name, id").Find(&items).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, items)
}

func (ctrl *Controller) ApiMedia(c *echo.Context) error {
	src := strings.TrimSpace(c.QueryParam("src"))
	if src == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "src is required"})
	}
	settings, err := util.GetOrCreateSettings(ctrl.DB)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if strings.TrimSpace(settings.NetboxApiURL) == "" || strings.TrimSpace(settings.NetboxApiToken) == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "NetBox is not configured"})
	}
	nb, err := ctrl.newNetboxClient(settings)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	body, ctype, err := nb.FetchMedia(src)
	if err != nil {
		return c.JSON(http.StatusBadGateway, map[string]any{"error": err.Error()})
	}
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	return c.Blob(http.StatusOK, ctype, body)
}

type cableTraceHop struct {
	Kind          string `json:"kind"`
	DeviceID      uint   `json:"device_id,omitempty"`
	DeviceName    string `json:"device_name,omitempty"`
	InterfaceID   uint   `json:"interface_id,omitempty"`
	InterfaceName string `json:"interface_name,omitempty"`
	ConnectionID  uint   `json:"connection_id,omitempty"`
	CableLabel    string `json:"cable_label,omitempty"`
	CableType     string `json:"cable_type,omitempty"`
	XConnectID    uint   `json:"xconnect_id,omitempty"`
	Via           string `json:"via,omitempty"`
}

func (ctrl *Controller) ApiDCIMCableTrace(c *echo.Context) error {
	start := parseUintQuery(c, "interface_id")
	if start == 0 {
		var req struct {
			InterfaceID uint `json:"interface_id"`
		}
		if err := c.Bind(&req); err == nil {
			start = req.InterfaceID
		}
	}
	if start == 0 {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "interface_id is required"})
	}
	hops, err := traceCables(ctrl.DB, start)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "interface not found"})
		}
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	g, gerr := optical.LoadGraph(ctrl.DB)
	var opticalResult any
	if gerr == nil {
		opticalResult = optical.Walk(g, start, 0, "")
	}
	return c.JSON(http.StatusOK, map[string]any{
		"interface_id": start,
		"hops":         hops,
		"optical":      opticalResult,
	})
}

func traceCables(db *gorm.DB, start uint) ([]cableTraceHop, error) {
	var iface models.Interface
	if err := db.First(&iface, start).Error; err != nil {
		return nil, err
	}
	var conns []models.Connection
	if err := db.Find(&conns).Error; err != nil {
		return nil, err
	}
	var xcs []models.OpticalXConnect
	if err := db.Find(&xcs).Error; err != nil {
		return nil, err
	}
	byIfaceConn := map[uint][]models.Connection{}
	for _, c := range conns {
		byIfaceConn[c.InterfaceAID] = append(byIfaceConn[c.InterfaceAID], c)
		byIfaceConn[c.InterfaceBID] = append(byIfaceConn[c.InterfaceBID], c)
	}
	byIfaceXC := map[uint][]models.OpticalXConnect{}
	for _, x := range xcs {
		byIfaceXC[x.InterfaceAID] = append(byIfaceXC[x.InterfaceAID], x)
		byIfaceXC[x.InterfaceBID] = append(byIfaceXC[x.InterfaceBID], x)
	}
	hops := []cableTraceHop{}
	visited := map[uint]struct{}{}
	cur := start
	for {
		if _, seen := visited[cur]; seen {
			break
		}
		visited[cur] = struct{}{}
		var row models.Interface
		if err := db.First(&row, cur).Error; err != nil {
			return nil, err
		}
		var dev models.Device
		_ = db.Select("id", "name").First(&dev, row.DeviceID).Error
		hops = append(hops, cableTraceHop{
			Kind:          "interface",
			DeviceID:      dev.ID,
			DeviceName:    dev.Name,
			InterfaceID:   row.ID,
			InterfaceName: row.Name,
		})
		next := uint(0)
		for _, c := range byIfaceConn[cur] {
			other := c.InterfaceBID
			if c.InterfaceBID == cur {
				other = c.InterfaceAID
			}
			if _, seen := visited[other]; seen {
				continue
			}
			hops = append(hops, cableTraceHop{
				Kind:         "cable",
				ConnectionID: c.ID,
				CableLabel:   c.Label,
				CableType:    c.CableType,
				Via:          "cable",
			})
			next = other
			break
		}
		if next == 0 {
			for _, x := range byIfaceXC[cur] {
				other := x.InterfaceBID
				if x.InterfaceBID == cur {
					other = x.InterfaceAID
				}
				if _, seen := visited[other]; seen {
					continue
				}
				hops = append(hops, cableTraceHop{
					Kind:       "xconnect",
					XConnectID: x.ID,
					Via:        "optical",
				})
				next = other
				break
			}
		}
		if next == 0 {
			break
		}
		cur = next
		if len(hops) > 256 {
			return nil, fmt.Errorf("cable trace exceeded hop limit")
		}
	}
	return hops, nil
}

func applyConnectionAttrs(db *gorm.DB, id uint, dto models.ConnectionWriteDTO) error {
	return db.Model(&models.Connection{}).Where("id = ?", id).Updates(map[string]any{
		"cable_type":  strings.TrimSpace(dto.CableType),
		"status":      strings.TrimSpace(dto.Status),
		"color":       strings.TrimSpace(dto.Color),
		"length":      dto.Length,
		"length_unit": strings.TrimSpace(dto.LengthUnit),
		"description": strings.TrimSpace(dto.Description),
		"comments":    strings.TrimSpace(dto.Comments),
		"tenant":      strings.TrimSpace(dto.Tenant),
	}).Error
}

func netboxCableExtraFromDTO(dto models.ConnectionWriteDTO) map[string]any {
	extra := map[string]any{"label": strings.TrimSpace(dto.Label)}
	if v := strings.TrimSpace(dto.CableType); v != "" {
		extra["type"] = v
	}
	if v := strings.TrimSpace(dto.Status); v != "" {
		extra["status"] = v
	}
	if v := strings.TrimSpace(dto.Color); v != "" {
		extra["color"] = v
	}
	if dto.Length != 0 {
		extra["length"] = dto.Length
	}
	if v := strings.TrimSpace(dto.LengthUnit); v != "" {
		extra["length_unit"] = v
	}
	if v := strings.TrimSpace(dto.Description); v != "" {
		extra["description"] = v
	}
	if v := strings.TrimSpace(dto.Comments); v != "" {
		extra["comments"] = v
	}
	return extra
}
