package peering

import (
	"strings"

	"github.com/abundo/factum2/internal/cfgmgmt"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

type cliDefault struct {
	object  string
	feature string
	add     string
	remove  string
	ctx     *models.CLIContext
}

// SeedCLI inserts the shipped EOS peering templates and the IRR source
// rows. It calls cfgmgmt.Seed so global/_catalog exists.
//
// A missing object is inserted. When seed_checksum still equals the hash
// of the stored blobs, a new product version may replace them. Any other
// checksum, including an empty one, means the operator edited the object
// and seed leaves it alone. This does not call writeTranslationCLI.
func SeedCLI(db *gorm.DB) error {
	if err := cfgmgmt.Seed(db); err != nil {
		return err
	}
	defs, err := eosDefaults()
	if err != nil {
		return err
	}
	for i := range defs {
		if err := upsertCLI(db, &defs[i]); err != nil {
			return err
		}
	}
	if err := ensureFetchSources(db); err != nil {
		return err
	}
	return EnsureBogons(db)
}

func eosDefaults() ([]cliDefault, error) {
	read := func(name string) (string, error) {
		return readEOSTemplate(name)
	}
	prefixAdd, err := read("prefix-list-add.jet")
	if err != nil {
		return nil, err
	}
	prefixRemove, err := read("prefix-list-remove.jet")
	if err != nil {
		return nil, err
	}
	rmAdd, err := read("route-map-add.jet")
	if err != nil {
		return nil, err
	}
	rmRemove, err := read("route-map-remove.jet")
	if err != nil {
		return nil, err
	}
	aclAdd, err := read("edge-acl-add.jet")
	if err != nil {
		return nil, err
	}
	aclRemove, err := read("edge-acl-remove.jet")
	if err != nil {
		return nil, err
	}
	bgpAdd, err := read("bgp-add.jet")
	if err != nil {
		return nil, err
	}
	bgpRemove, err := read("bgp-remove.jet")
	if err != nil {
		return nil, err
	}
	bgpEnter, err := read("bgp-enter.jet")
	if err != nil {
		return nil, err
	}
	bgpExit, err := read("bgp-exit.jet")
	if err != nil {
		return nil, err
	}
	return []cliDefault{
		{object: ObjectPrefixList, feature: featureBody, add: prefixAdd, remove: prefixRemove},
		{object: ObjectRouteMap, feature: featureBody, add: rmAdd, remove: rmRemove},
		{object: ObjectEdgeACL, feature: featureBody, add: aclAdd, remove: aclRemove},
		{
			object:  ObjectBGP,
			feature: featureSession,
			add:     bgpAdd,
			remove:  bgpRemove,
			ctx: &models.CLIContext{
				Enter: strings.TrimSpace(bgpEnter),
				Exit:  strings.TrimSpace(bgpExit),
			},
		},
	}, nil
}

func upsertCLI(db *gorm.DB, def *cliDefault) error {
	return db.Transaction(func(tx *gorm.DB) error {
		parent, err := ensureObjectFolder(tx, def.object)
		if err != nil {
			return err
		}
		feat := models.ConfigCLIFeature{
			Name:           def.feature,
			SortOrder:      0,
			AddCommands:    def.add,
			RemoveCommands: def.remove,
		}
		kind := models.PayloadKindCLI
		sum := cfgmgmt.CLIObjectChecksum(PlatformEOS, kind, def.ctx, []models.ConfigCLIFeature{feat})
		existing, err := platformCLI(tx, parent.ID, PlatformEOS)
		if err != nil {
			return err
		}
		if existing == nil {
			obj := models.ConfigScope{
				ParentID:     &parent.ID,
				Name:         PlatformEOS,
				Kind:         models.ConfigScopeKindCLI,
				Platform:     PlatformEOS,
				PayloadKind:  kind,
				SeedChecksum: sum,
				Payload:      models.ConfigScopePayload{Context: def.ctx},
			}
			created, err := cfgmgmt.CreateScope(tx, &obj)
			if err != nil {
				return err
			}
			feat.ScopeID = created.ID
			if _, err := cfgmgmt.CreateCLIFeature(tx, created.ID, &feat); err != nil {
				return err
			}
			return nil
		}
		stored, err := cfgmgmt.ListCLIFeatures(tx, existing.ID)
		if err != nil {
			return err
		}
		current := cfgmgmt.CLIObjectChecksum(existing.Platform, existing.PayloadKind, existing.Payload.Context, stored)
		if existing.SeedChecksum == "" || existing.SeedChecksum != current {
			return nil
		}
		if existing.SeedChecksum == sum {
			return nil
		}
		existing.Platform = PlatformEOS
		existing.PayloadKind = kind
		existing.Payload.Context = def.ctx
		existing.SeedChecksum = sum
		if err := tx.Save(existing).Error; err != nil {
			return err
		}
		if err := tx.Where("scope_id = ?", existing.ID).Delete(&models.ConfigCLIFeature{}).Error; err != nil {
			return err
		}
		feat.ScopeID = existing.ID
		_, err = cfgmgmt.CreateCLIFeature(tx, existing.ID, &feat)
		return err
	})
}

func ensureObjectFolder(db *gorm.DB, object string) (*models.ConfigScope, error) {
	root, err := cfgmgmt.RootScope(db)
	if err != nil {
		return nil, err
	}
	catalog, err := ensureFolder(db, root.ID, models.ConfigCatalogName)
	if err != nil {
		return nil, err
	}
	peering, err := ensureFolder(db, catalog.ID, models.ConfigCatalogPeeringName)
	if err != nil {
		return nil, err
	}
	return ensureFolder(db, peering.ID, object)
}

func ensureFolder(db *gorm.DB, parentID uint, name string) (*models.ConfigScope, error) {
	existing, err := childFolder(db, parentID, name)
	if err != nil || existing != nil {
		return existing, err
	}
	folder := models.ConfigScope{
		ParentID: &parentID,
		Name:     name,
		Kind:     models.ConfigScopeKindFolder,
	}
	return cfgmgmt.CreateScope(db, &folder)
}

func ensureFetchSources(db *gorm.DB) error {
	rows := []models.PeeringFetchSource{
		{Kind: "ripe", Enabled: true, Position: 1},
		{Kind: "radb", Enabled: true, Position: 2},
		{Kind: "apnic", Enabled: false, Position: 3},
		{Kind: "arin", Enabled: false, Position: 4},
		{Kind: "afrinic", Enabled: false, Position: 5},
		{Kind: "lacnic", Enabled: false, Position: 6},
	}
	for i := range rows {
		var n int64
		if err := db.Model(&models.PeeringFetchSource{}).Where("kind = ?", rows[i].Kind).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := db.Create(&rows[i]).Error; err != nil {
			return err
		}
	}
	return nil
}
