package peering

import (
	"errors"
	"fmt"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// MissingCLIError is the miss from LookupCLI. Error text matches
// cfgmgmt.MissingCLIObjectMessage.
type MissingCLIError struct {
	Object   string
	Platform string
}

func (e *MissingCLIError) Error() string {
	if e == nil {
		return "no CLI object"
	}
	return "no CLI object for " + e.Object + "/" + cfgmgmt.NormalizePlatform(e.Platform)
}

// LookupCLI returns the kind=cli object for a peering object and platform.
// The path is global/_catalog/peering/<object>/<platform>. service_type_id
// stays null. A miss is MissingCLIError.
func LookupCLI(db *gorm.DB, object, platform string) (*models.ConfigScope, error) {
	plat := cfgmgmt.NormalizePlatform(platform)
	if object == "" || plat == "" {
		return nil, &MissingCLIError{Object: object, Platform: platform}
	}
	parent, err := objectFolder(db, object)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, &MissingCLIError{Object: object, Platform: plat}
	}
	obj, err := platformCLI(db, parent.ID, plat)
	if err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, &MissingCLIError{Object: object, Platform: plat}
	}
	return obj, nil
}

// RenderCLI looks up the object and renders it. includeRemove is false on
// the first push of a prefix-list, route-map, or edge ACL, and on a BGP
// plan whose delete list is empty.
func RenderCLI(db *gorm.DB, object, platform string, data any, includeRemove bool) ([]string, error) {
	obj, err := LookupCLI(db, object, platform)
	if err != nil {
		return nil, err
	}
	return cfgmgmt.RenderCLITranslation(db, obj, data, includeRemove)
}

// RenderCLIRemove renders only the remove blobs of the same CLI object
// RenderCLI uses. Withdraw uses it so the add blob is not sent again.
func RenderCLIRemove(db *gorm.DB, object, platform string, data any) ([]string, error) {
	obj, err := LookupCLI(db, object, platform)
	if err != nil {
		return nil, err
	}
	return cfgmgmt.RenderCLIObjectRemove(db, obj, data)
}

func objectFolder(db *gorm.DB, object string) (*models.ConfigScope, error) {
	root, err := cfgmgmt.RootScope(db)
	if err != nil {
		return nil, err
	}
	catalog, err := childFolder(db, root.ID, models.ConfigCatalogName)
	if err != nil || catalog == nil {
		return nil, err
	}
	peering, err := childFolder(db, catalog.ID, models.ConfigCatalogPeeringName)
	if err != nil || peering == nil {
		return nil, err
	}
	return childFolder(db, peering.ID, object)
}

func childFolder(db *gorm.DB, parentID uint, name string) (*models.ConfigScope, error) {
	var s models.ConfigScope
	err := db.Where("parent_id = ? AND kind = ? AND name = ?", parentID, models.ConfigScopeKindFolder, name).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func platformCLI(db *gorm.DB, parentID uint, platform string) (*models.ConfigScope, error) {
	var rows []models.ConfigScope
	err := db.Where("parent_id = ? AND kind = ? AND platform = ?", parentID, models.ConfigScopeKindCLI, platform).
		Order("id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if len(rows) > 1 {
		return nil, fmt.Errorf("multiple CLI objects for platform %s under scope %d", platform, parentID)
	}
	return &rows[0], nil
}
