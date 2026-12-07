package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

var errAlarmTimeperiodUnknown = errors.New("alarm timeperiod is not one of the choices")

func (ctrl *Controller) ApiGetAlarmTimeperiods(c *echo.Context) error {
	var items []models.AlarmTimeperiodChoice
	if err := ctrl.DB.Order("sort_order, label, value").Find(&items).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if items == nil {
		items = []models.AlarmTimeperiodChoice{}
	}
	return c.JSON(http.StatusOK, items)
}

func (ctrl *Controller) ApiGetAlarmTimeperiod(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var item models.AlarmTimeperiodChoice
	if err := ctrl.DB.First(&item, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	return c.JSON(http.StatusOK, item)
}

func (ctrl *Controller) ApiCreateAlarmTimeperiod(c *echo.Context) error {
	var dto models.AlarmTimeperiodChoiceDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row := models.AlarmTimeperiodChoice{
		Value:     strings.TrimSpace(dto.Value),
		Label:     strings.TrimSpace(dto.Label),
		SortOrder: dto.SortOrder,
		Source:    "factum",
	}
	if err := validateAlarmTimeperiodChoice(ctrl.DB, &row, 0); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if row.SortOrder == 0 {
		row.SortOrder = nextAlarmTimeperiodSortOrder(ctrl.DB)
	}
	if err := ctrl.DB.Create(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiUpdateAlarmTimeperiod(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.AlarmTimeperiodChoice
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var dto models.AlarmTimeperiodChoiceDTO
	if err := c.Bind(&dto); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	oldValue := row.Value
	row.Value = strings.TrimSpace(dto.Value)
	row.Label = strings.TrimSpace(dto.Label)
	if err := validateAlarmTimeperiodChoice(ctrl.DB, &row, row.ID); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	if err := ctrl.DB.Transaction(func(tx *gorm.DB) error {
		if oldValue != row.Value {
			if err := tx.Model(&models.InterfaceTemplate{}).Where("alarm_timeperiod = ?", oldValue).Update("alarm_timeperiod", row.Value).Error; err != nil {
				return err
			}
			if err := tx.Model(&models.Interface{}).Where("cf_alarm_timeperiod = ?", oldValue).Update("cf_alarm_timeperiod", row.Value).Error; err != nil {
				return err
			}
			if err := tx.Model(&models.Device{}).Where("cf_alarm_timeperiod = ?", oldValue).Update("cf_alarm_timeperiod", row.Value).Error; err != nil {
				return err
			}
		}
		return tx.Save(&row).Error
	}); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiDeleteAlarmTimeperiod(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var row models.AlarmTimeperiodChoice
	if err := ctrl.DB.First(&row, id).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	inUse, err := alarmTimeperiodChoiceInUse(ctrl.DB, row.Value)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	if inUse {
		return c.JSON(http.StatusConflict, map[string]any{"error": "alarm timeperiod is in use"})
	}
	if err := ctrl.DB.Delete(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
	return c.NoContent(http.StatusNoContent)
}

// requireNetboxOff refuses catalog writes while NetBox integration is on.
// The choice list then comes from the NetBox custom field.
func (ctrl *Controller) requireNetboxOff(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if netboxIntegrationEnabled(ctrl.DB) {
			return c.JSON(http.StatusForbidden, map[string]any{
				"error": "alarm timeperiods are managed in NetBox while integration is enabled",
			})
		}
		return next(c)
	}
}

func validateAlarmTimeperiodChoice(db *gorm.DB, row *models.AlarmTimeperiodChoice, exceptID uint) error {
	if row.Value == "" {
		return errors.New("value is required")
	}
	if row.Label == "" {
		row.Label = row.Value
	}
	q := db.Model(&models.AlarmTimeperiodChoice{}).Where("value = ?", row.Value)
	if exceptID != 0 {
		q = q.Where("id <> ?", exceptID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return errors.New("value already exists")
	}
	return nil
}

func nextAlarmTimeperiodSortOrder(db *gorm.DB) int {
	var max int
	_ = db.Model(&models.AlarmTimeperiodChoice{}).Select("COALESCE(MAX(sort_order), -1)").Scan(&max)
	return max + 1
}

func alarmTimeperiodChoiceInUse(db *gorm.DB, value string) (bool, error) {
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

func rejectAlarmTimeperiod(c *echo.Context, err error) error {
	if errors.Is(err, errAlarmTimeperiodUnknown) {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
}

func alarmTimeperiodAllowed(db *gorm.DB, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	var n int64
	if err := db.Model(&models.AlarmTimeperiodChoice{}).Where("value = ?", value).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return errAlarmTimeperiodUnknown
	}
	return nil
}
