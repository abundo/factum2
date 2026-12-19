package web

import (
	"errors"
	"net/http"

	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

func siteMirrorsNetbox(row models.Site) bool {
	return !row.IsLocal() || row.NetboxID != 0
}

func (ctrl *Controller) publishSite(nb *netboxtool.NetboxClient, row *models.Site, parent *models.Site) error {
	slug := models.Slugify(row.Name)
	if slug == "" {
		slug = "site"
	}
	kind, regionID, siteID, parentLoc, err := ctrl.netboxSitePlacement(parent)
	if err != nil {
		return err
	}
	var id uint
	switch kind {
	case models.SiteNetboxKindRegion:
		var parentID uint
		if parent != nil && parent.NetboxKind == models.SiteNetboxKindRegion {
			parentID = parent.NetboxID
		}
		id, err = nb.CreateRegion(row.Name, slug, parentID)
	case models.SiteNetboxKindLocation:
		id, err = nb.CreateLocation(row.Name, slug, siteID, parentLoc)
	default:
		kind = models.SiteNetboxKindSite
		extra := map[string]any{"status": "active"}
		if regionID != 0 {
			extra["region"] = regionID
		}
		if row.Latitude != 0 || row.Longitude != 0 {
			extra["latitude"] = row.Latitude
			extra["longitude"] = row.Longitude
		}
		created, cerr := nb.CreateSite(row.Name, slug, extra)
		if cerr != nil {
			return cerr
		}
		if created == nil || created.ID == 0 {
			return echo.NewHTTPError(http.StatusBadGateway, "NetBox created a site without an id")
		}
		id = created.ID
		err = nil
	}
	if err != nil {
		return err
	}
	row.Source = models.SiteSourceNetbox
	row.NetboxKind = kind
	row.NetboxID = id
	row.Slug = slug
	return nil
}

func (ctrl *Controller) netboxSitePlacement(parent *models.Site) (kind string, regionID, siteID, parentLoc uint, err error) {
	if parent == nil || parent.NetboxID == 0 {
		return models.SiteNetboxKindSite, 0, 0, 0, nil
	}
	switch parent.NetboxKind {
	case models.SiteNetboxKindRegion:
		return models.SiteNetboxKindSite, parent.NetboxID, 0, 0, nil
	case models.SiteNetboxKindLocation:
		siteID, err = ctrl.ancestorNetboxSiteID(*parent)
		if err != nil {
			return "", 0, 0, 0, err
		}
		return models.SiteNetboxKindLocation, 0, siteID, parent.NetboxID, nil
	default:
		return models.SiteNetboxKindLocation, 0, parent.NetboxID, 0, nil
	}
}

func (ctrl *Controller) ancestorNetboxSiteID(start models.Site) (uint, error) {
	cur := start
	for {
		if cur.NetboxKind == models.SiteNetboxKindSite && cur.NetboxID != 0 {
			return cur.NetboxID, nil
		}
		if cur.ParentID == nil || *cur.ParentID == 0 {
			break
		}
		var parent models.Site
		if err := ctrl.DB.First(&parent, *cur.ParentID).Error; err != nil {
			return 0, err
		}
		cur = parent
	}
	return 0, echo.NewHTTPError(http.StatusBadRequest, "NetBox location needs a parent site that exists in NetBox")
}

func (ctrl *Controller) patchNetboxSite(nb *netboxtool.NetboxClient, row models.Site) error {
	changes := map[string]any{"name": row.Name, "slug": models.Slugify(row.Name)}
	switch row.NetboxKind {
	case models.SiteNetboxKindRegion:
		return nb.UpdateRegion(row.NetboxID, changes)
	case models.SiteNetboxKindLocation:
		return nb.UpdateLocation(row.NetboxID, changes)
	default:
		changes["latitude"] = row.Latitude
		changes["longitude"] = row.Longitude
		if row.Status != "" {
			changes["status"] = row.Status
		}
		changes["facility"] = row.Facility
		changes["description"] = row.Description
		changes["physical_address"] = row.PhysicalAddress
		changes["shipping_address"] = row.ShippingAddress
		changes["comments"] = row.Comments
		if row.TimeZone != "" {
			changes["time_zone"] = row.TimeZone
		}
		return nb.UpdateSite(row.NetboxID, changes)
	}
}

func (ctrl *Controller) deleteNetboxSite(nb *netboxtool.NetboxClient, row models.Site) error {
	switch row.NetboxKind {
	case models.SiteNetboxKindRegion:
		return nb.DeleteRegion(row.NetboxID)
	case models.SiteNetboxKindLocation:
		return nb.DeleteLocation(row.NetboxID)
	default:
		return nb.DeleteSite(row.NetboxID)
	}
}

func (ctrl *Controller) loadSiteParent(parentID *uint) (*models.Site, error) {
	parentID = normalizeSiteParent(parentID)
	if parentID == nil {
		return nil, nil
	}
	var parent models.Site
	if err := ctrl.DB.First(&parent, *parentID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, echo.NewHTTPError(http.StatusBadRequest, "parent site not found")
		}
		return nil, err
	}
	return &parent, nil
}

func parentForcesNetbox(parent *models.Site) bool {
	return parent != nil && (parent.NetboxID != 0 || !parent.IsLocal())
}

func (ctrl *Controller) pushSiteCoordinates(row models.Site) error {
	if row.NetboxID == 0 || row.NetboxKind != models.SiteNetboxKindSite && row.NetboxKind != "" {
		return nil
	}
	nb, err := ctrl.requireConfiguredNetbox("NetBox is not configured; NetBox sites cannot be changed here")
	if err != nil {
		return err
	}
	return nb.UpdateSite(row.NetboxID, map[string]any{
		"latitude":  row.Latitude,
		"longitude": row.Longitude,
	})
}
