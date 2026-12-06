package peering

import (
	"errors"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// FetchSource is one compiled IRR registry. Kind selects the host. The
// operator can enable or disable it. There is no operator-supplied URL.
type FetchSource struct {
	Kind     string `json:"kind"`
	Enabled  bool   `json:"enabled"`
	Position int    `json:"position"`
}

// FetchSourceInput updates the enabled flag of one existing source.
type FetchSourceInput struct {
	Kind    string `json:"kind"`
	Enabled *bool  `json:"enabled"`
}

// ListFetchSources returns the seeded registries in query order.
func ListFetchSources(db *gorm.DB) ([]FetchSource, error) {
	var rows []models.PeeringFetchSource
	if err := db.Order("position, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]FetchSource, len(rows))
	for i, row := range rows {
		out[i] = FetchSource{Kind: row.Kind, Enabled: row.Enabled, Position: row.Position}
	}
	return out, nil
}

// UpdateFetchSources sets enabled on existing compiled sources. An unknown
// kind is refused, so a caller cannot point a fetch at a new host.
func UpdateFetchSources(db *gorm.DB, rows []FetchSourceInput) error {
	if len(rows) == 0 {
		return statusErr(400, "no irr source")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		seen := map[string]struct{}{}
		for _, row := range rows {
			kind := strings.ToLower(strings.TrimSpace(row.Kind))
			if row.Enabled == nil {
				return statusErr(400, "enabled is required")
			}
			if _, ok := seen[kind]; ok {
				return statusErr(400, "duplicate irr source")
			}
			seen[kind] = struct{}{}
			if _, err := hostForKind(kind); err != nil {
				return statusErr(400, "unknown irr source")
			}
			var stored models.PeeringFetchSource
			err := tx.Where("kind = ?", kind).First(&stored).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return statusErr(400, "unknown irr source")
			}
			if err != nil {
				return err
			}
			if err := tx.Model(&stored).Update("enabled", *row.Enabled).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
