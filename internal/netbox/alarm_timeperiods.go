package netbox

import (
	"log/slog"

	"github.com/abundo/factum2/internal/jobevent"
	"github.com/abundo/factum2/internal/netboxtool"
	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

type alarmTimeperiodChoiceSource interface {
	GetAlarmTimeperiodChoices() ([]netboxtool.NamedChoice, error)
}

// syncAlarmTimeperiods upserts the NetBox alarm_timeperiod choice set into
// the Factum catalog. Local (source=factum) rows whose value is not in
// NetBox are kept. NetBox-sourced rows missing from the set are deleted
// when unused. An empty or failed fetch is a no-op so a glitch cannot
// wipe the catalog.
func syncAlarmTimeperiods(db *gorm.DB, src alarmTimeperiodChoiceSource, reporter jobevent.Reporter) error {
	if src == nil {
		return nil
	}
	choices, err := src.GetAlarmTimeperiodChoices()
	if err != nil {
		if reporter != nil {
			reporter.Emit(jobevent.Warning, "NetBox alarm timeperiods unavailable: %s", err)
		} else {
			slog.Warn("netbox: alarm timeperiods", "err", err)
		}
		return nil
	}
	if len(choices) == 0 {
		if reporter != nil {
			reporter.Emit(jobevent.Warning, "NetBox alarm timeperiods: empty choice list, leaving catalog unchanged")
		}
		return nil
	}
	n, err := upsertAlarmTimeperiods(db, choices)
	if err != nil {
		return err
	}
	if reporter != nil {
		reporter.Emit(jobevent.Info, "Netbox sync: %d alarm timeperiods", n)
	}
	return nil
}

func upsertAlarmTimeperiods(db *gorm.DB, choices []netboxtool.NamedChoice) (int, error) {
	var existing []models.AlarmTimeperiodChoice
	if err := db.Find(&existing).Error; err != nil {
		return 0, err
	}
	byValue := make(map[string]models.AlarmTimeperiodChoice, len(existing))
	for _, row := range existing {
		byValue[row.Value] = row
	}

	seen := make(map[string]bool, len(choices))
	for i, ch := range choices {
		value := ch.Value
		if value == "" {
			continue
		}
		seen[value] = true
		row, ok := byValue[value]
		if !ok {
			row = models.AlarmTimeperiodChoice{Value: value, Source: "netbox"}
		}
		row.Value = value
		row.Label = ch.Label
		if row.Label == "" {
			row.Label = value
		}
		row.SortOrder = i
		row.Source = "netbox"
		if err := db.Save(&row).Error; err != nil {
			return 0, err
		}
		byValue[value] = row
	}

	for _, row := range existing {
		if row.Source != "netbox" || seen[row.Value] {
			continue
		}
		inUse, err := alarmTimeperiodInUse(db, row.Value)
		if err != nil {
			return 0, err
		}
		if inUse {
			continue
		}
		if err := db.Delete(&row).Error; err != nil {
			return 0, err
		}
	}
	return len(seen), nil
}

func alarmTimeperiodInUse(db *gorm.DB, value string) (bool, error) {
	var n int64
	if err := db.Model(&models.InterfaceTemplate{}).Where("alarm_timeperiod = ?", value).Count(&n).Error; err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	if err := db.Model(&models.Interface{}).Where("cf_alarm_timeperiod = ?", value).Count(&n).Error; err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	if err := db.Model(&models.Device{}).Where("cf_alarm_timeperiod = ?", value).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}
