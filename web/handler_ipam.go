package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/abundo/factum2/internal/ipam"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

func (ctrl *Controller) ipamOn() bool {
	return ipam.Enabled(ctrl.DB)
}

// RequireIpamEnabled 404s IPAM routes when the Factum setting is off.
// Rows are left untouched — this is a visibility gate, not a delete.
func (ctrl *Controller) RequireIpamEnabled(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if !ctrl.ipamOn() {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "IPAM is disabled"})
		}
		return next(c)
	}
}

func ipamWriteError(c *echo.Context, err error) error {
	var se *ipam.StatusError
	if errors.As(err, &se) {
		return c.JSON(se.Status, map[string]any{"error": se.Message})
	}
	return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
}

func pathUint(c *echo.Context, name string) (uint, error) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(id), nil
}

func (ctrl *Controller) ApiIpamNamespaceList(c *echo.Context) error {
	rows, err := ipam.ListNamespaces(ctrl.DB)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiIpamNamespaceGet(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	row, err := ipam.GetNamespace(ctrl.DB, id)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

type ipamNamespaceBody struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (ctrl *Controller) ApiIpamNamespaceCreate(c *echo.Context) error {
	var body ipamNamespaceBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := ipam.CreateNamespace(ctrl.DB, body.Name, body.Description)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamNamespaceUpdate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var body ipamNamespaceBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := ipam.UpdateNamespace(ctrl.DB, id, body.Name, body.Description)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiIpamNamespaceDelete(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	if err := ipam.DeleteNamespace(ctrl.DB, id); err != nil {
		return ipamWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiIpamPoolList(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	rows, err := ipam.ListPools(ctrl.DB, id)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

type ipamPrefixBody struct {
	Prefix         string `json:"prefix"`
	VRFID          uint   `json:"vrf_id"`
	Description    string `json:"description"`
	DhcpEnabled    bool   `json:"dhcp_enabled"`
	DhcpRangeStart string `json:"dhcp_range_start"`
	DhcpRangeEnd   string `json:"dhcp_range_end"`
	DhcpGateway    string `json:"dhcp_gateway"`
	DhcpDnsServers string `json:"dhcp_dns_servers"`
	// Pointers so a description-only update does not clear the NetBox fields.
	Status     *string `json:"status"`
	Role       *string `json:"role"`
	IsPool     *bool   `json:"is_pool"`
	CustomerID *uint   `json:"customer_id"`
	Comment    *string `json:"comment"`
}

func prefixAttrs(body ipamPrefixBody, base *models.IpamPrefix) ipam.PrefixAttrs {
	var a ipam.PrefixAttrs
	if base != nil {
		a.Status = base.Status
		a.Role = base.Role
		a.IsPool = base.IsPool
		a.Comment = base.Comment
		if base.CustomerID != nil {
			a.CustomerID = *base.CustomerID
		}
	}
	if body.Status != nil {
		a.Status = strings.TrimSpace(*body.Status)
	}
	if body.Role != nil {
		a.Role = strings.TrimSpace(*body.Role)
	}
	if body.IsPool != nil {
		a.IsPool = *body.IsPool
	}
	if body.Comment != nil {
		a.Comment = strings.TrimSpace(*body.Comment)
	}
	if body.CustomerID != nil {
		a.CustomerID = *body.CustomerID
	}
	return a
}

func (ctrl *Controller) requireCustomer(id uint) error {
	if id == 0 {
		return nil
	}
	var n int64
	if err := ctrl.DB.Model(&models.Customer{}).Where("id = ?", id).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return &ipam.StatusError{Status: 400, Message: "customer not found"}
	}
	return nil
}

func (b ipamPrefixBody) dhcp() ipam.PrefixDHCP {
	return ipam.PrefixDHCP{
		Enabled:    b.DhcpEnabled,
		RangeStart: b.DhcpRangeStart,
		RangeEnd:   b.DhcpRangeEnd,
		Gateway:    b.DhcpGateway,
		DnsServers: b.DhcpDnsServers,
	}
}

func (ctrl *Controller) ApiIpamPoolCreate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var body ipamPrefixBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := ipam.AddPool(ctrl.DB, id, body.Prefix)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamPoolDelete(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	poolID, err := pathUint(c, "poolId")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid pool id"})
	}
	if err := ipam.DeletePool(ctrl.DB, id, poolID); err != nil {
		return ipamWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiIpamVRFListAll(c *echo.Context) error {
	rows, err := ipam.ListAllVRFs(ctrl.DB)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiIpamPrefixHosts(c *echo.Context) error {
	prefixID, err := pathUint(c, "prefixId")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid prefix id"})
	}
	page := 0
	if raw := c.QueryParam("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid page"})
		}
		page = n
	}
	out, err := ipam.PrefixHosts(ctrl.DB, prefixID, page)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, out)
}

func (ctrl *Controller) ApiIpamVRFList(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	rows, err := ipam.ListVRFs(ctrl.DB, id)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

type ipamVRFBody struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	RD          string `json:"rd"`
	ImportRT    string `json:"import_rt"`
	ExportRT    string `json:"export_rt"`
}

func (b ipamVRFBody) write() ipam.VRFWrite {
	return ipam.VRFWrite{
		Name:        b.Name,
		Description: b.Description,
		RD:          b.RD,
		ImportRT:    b.ImportRT,
		ExportRT:    b.ExportRT,
	}
}

func (ctrl *Controller) ApiIpamVRFCreate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var body ipamVRFBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := ipam.CreateVRF(ctrl.DB, id, body.write())
	if err != nil {
		return ipamWriteError(c, err)
	}
	if err := ctrl.publishNewVRF(row); err != nil {
		_ = ipam.DeleteVRF(ctrl.DB, row.NamespaceID, row.ID)
		return ipamWriteError(c, err)
	}
	if err := ctrl.DB.First(row, row.ID).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamVRFUpdate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	vrfID, err := pathUint(c, "vrfId")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid vrf id"})
	}
	var body ipamVRFBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	var before models.IpamVRF
	if err := ctrl.DB.Where("id = ? AND namespace_id = ?", vrfID, id).First(&before).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return ipamWriteError(c, err)
	}
	row, err := ipam.UpdateVRF(ctrl.DB, id, vrfID, body.write())
	if err != nil {
		return ipamWriteError(c, err)
	}
	if err := ctrl.publishVRFUpdate(&before, row); err != nil {
		_, _ = ipam.UpdateVRF(ctrl.DB, id, vrfID, ipam.VRFWrite{
			Name: before.Name, Description: before.Description,
			RD: before.RD, ImportRT: before.ImportRT, ExportRT: before.ExportRT,
		})
		return ipamWriteError(c, err)
	}
	if err := ctrl.DB.First(row, row.ID).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiIpamVRFDelete(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	vrfID, err := pathUint(c, "vrfId")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid vrf id"})
	}
	var row models.IpamVRF
	if err := ctrl.DB.Where("id = ? AND namespace_id = ?", vrfID, id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "VRF not found"})
		}
		return ipamWriteError(c, err)
	}
	nsName, err := ctrl.ipamNamespaceName(row.NamespaceID)
	if err != nil {
		return ipamWriteError(c, err)
	}
	if ipamMirrorsNetbox(nsName, row.NetboxID, row.Source) {
		if row.IsDefault {
			return c.JSON(http.StatusConflict, map[string]any{"error": "the default VRF cannot be deleted"})
		}
		var n int64
		if err := ctrl.DB.Model(&models.IpamPrefix{}).Where("vrf_id = ?", row.ID).Count(&n).Error; err != nil {
			return ipamWriteError(c, err)
		}
		if n > 0 {
			return c.JSON(http.StatusConflict, map[string]any{"error": "VRF still has allocated prefixes"})
		}
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeleteVRF(row.NetboxID); err != nil {
				return ipamWriteError(c, netboxUpstreamErr(err))
			}
		}
		if err := ipam.DeleteVRFMirrored(ctrl.DB, id, vrfID); err != nil {
			return ipamWriteError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}
	if err := ipam.DeleteVRF(ctrl.DB, id, vrfID); err != nil {
		return ipamWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (ctrl *Controller) ApiIpamPrefixList(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	rows, err := ipam.ListPrefixes(ctrl.DB, id)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiIpamPrefixCreate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	var body ipamPrefixBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := ipam.Allocate(ctrl.DB, id, body.VRFID, body.Prefix, body.Description, body.dhcp())
	if err != nil {
		return ipamWriteError(c, err)
	}
	attrs := prefixAttrs(body, nil)
	if err := ctrl.requireCustomer(attrs.CustomerID); err != nil {
		_ = ipam.DeletePrefix(ctrl.DB, row.NamespaceID, row.ID)
		return ipamWriteError(c, err)
	}
	if err := ipam.ApplyPrefixAttrs(ctrl.DB, row, attrs); err != nil {
		_ = ipam.DeletePrefix(ctrl.DB, row.NamespaceID, row.ID)
		return ipamWriteError(c, err)
	}
	if err := ctrl.publishNewPrefix(row); err != nil {
		_ = ipam.DeletePrefix(ctrl.DB, row.NamespaceID, row.ID)
		return ipamWriteError(c, err)
	}
	if err := ctrl.DB.First(row, row.ID).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiIpamPrefixUpdate(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	prefixID, err := pathUint(c, "prefixId")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid prefix id"})
	}
	var body ipamPrefixBody
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	var before models.IpamPrefix
	if err := ctrl.DB.Where("id = ? AND namespace_id = ?", prefixID, id).First(&before).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return ipamWriteError(c, err)
	}
	attrs := prefixAttrs(body, &before)
	if err := ctrl.requireCustomer(attrs.CustomerID); err != nil {
		return ipamWriteError(c, err)
	}
	row, err := ipam.UpdatePrefix(ctrl.DB, id, prefixID, body.Description, body.dhcp(), attrs)
	if err != nil {
		return ipamWriteError(c, err)
	}
	if err := ctrl.publishPrefixUpdate(&before, row); err != nil {
		_, _ = ipam.UpdatePrefix(ctrl.DB, id, prefixID, before.Description, ipam.PrefixDHCP{
			Enabled: before.DhcpEnabled, RangeStart: before.DhcpRangeStart,
			RangeEnd: before.DhcpRangeEnd, Gateway: before.DhcpGateway, DnsServers: before.DhcpDnsServers,
		}, prefixAttrs(ipamPrefixBody{}, &before))
		return ipamWriteError(c, err)
	}
	if err := ctrl.DB.First(row, row.ID).Error; err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiIpamPrefixDelete(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	prefixID, err := pathUint(c, "prefixId")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid prefix id"})
	}
	var row models.IpamPrefix
	if err := ctrl.DB.Where("id = ? AND namespace_id = ?", prefixID, id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "prefix not found"})
		}
		return ipamWriteError(c, err)
	}
	nsName, err := ctrl.ipamNamespaceName(row.NamespaceID)
	if err != nil {
		return ipamWriteError(c, err)
	}
	if ipamMirrorsNetbox(nsName, row.NetboxID, row.Source) {
		if err := prefixDeleteBlocked(ctrl.DB, row); err != nil {
			return ipamWriteError(c, err)
		}
		nb, err := ctrl.requireNetboxClient()
		if err != nil {
			return ipamWriteError(c, err)
		}
		if row.NetboxID != 0 {
			if err := nb.DeletePrefix(row.NetboxID); err != nil {
				return ipamWriteError(c, netboxUpstreamErr(err))
			}
		}
		if err := ipam.DeletePrefixMirrored(ctrl.DB, id, prefixID); err != nil {
			return ipamWriteError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}
	if err := ipam.DeletePrefix(ctrl.DB, id, prefixID); err != nil {
		return ipamWriteError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func prefixDeleteBlocked(db *gorm.DB, row models.IpamPrefix) error {
	parent, err := ipam.ParsePrefix(row.Prefix)
	if err != nil {
		return err
	}
	var siblings []models.IpamPrefix
	if err := db.Where("namespace_id = ? AND vrf_id = ? AND id <> ?", row.NamespaceID, row.VRFID, row.ID).Find(&siblings).Error; err != nil {
		return err
	}
	for _, s := range siblings {
		child, err := ipam.ParsePrefix(s.Prefix)
		if err != nil {
			continue
		}
		if parent.Bits() < child.Bits() && parent.Contains(child.Addr()) && parent.Overlaps(child) {
			return &ipam.StatusError{Status: 409, Message: "prefix still has more-specific allocations"}
		}
	}
	var n int64
	if err := db.Model(&models.Address{}).Where("prefix_id = ?", row.ID).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return &ipam.StatusError{Status: 409, Message: "prefix still has IP addresses"}
	}
	return nil
}

func (ctrl *Controller) ApiIpamTree(c *echo.Context) error {
	id, err := pathUint(c, "id")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "invalid id"})
	}
	nodes, err := ipam.Tree(ctrl.DB, id, c.QueryParam("prefix"))
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, nodes)
}

// ApiIpamForestSearch prunes the prefix forest to q. vrf, when present,
// limits the tree: empty is the default VRF, otherwise an exact name.
func (ctrl *Controller) ApiIpamForestSearch(c *echo.Context) error {
	q := strings.TrimSpace(c.QueryParam("q"))
	if q == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "q is required"})
	}
	var vrf *string
	if c.Request().URL.Query().Has("vrf") {
		v := c.QueryParam("vrf")
		vrf = &v
	}
	nodes, err := ipam.ForestSearch(ctrl.DB, q, vrf)
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, nodes)
}

// ApiIpamForest is the single-tree API: no parent → namespaces; parent is
// a node key (ns:1, vrf:2, pool:3, pfx:4) → that node's children.
func (ctrl *Controller) ApiIpamForest(c *echo.Context) error {
	parent := c.QueryParam("parent")
	var nodes []ipam.TreeNode
	var err error
	if parent == "" {
		nodes, err = ipam.Roots(ctrl.DB)
	} else {
		nodes, err = ipam.Children(ctrl.DB, parent)
	}
	if err != nil {
		return ipamWriteError(c, err)
	}
	return c.JSON(http.StatusOK, nodes)
}
