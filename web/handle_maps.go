package web

import (
	"errors"
	"net/http"

	"github.com/abundo/factum2/internal/maps"
	"github.com/abundo/factum2/models"
	"github.com/labstack/echo/v5"
)

func mapsError(c *echo.Context, err error) error {
	var e *maps.Error
	if errors.As(err, &e) {
		body := map[string]any{"error": e.Message}
		if e.Reason != "" {
			body["reason"] = e.Reason
		}
		return c.JSON(e.Status, body)
	}
	return c.JSON(http.StatusInternalServerError, map[string]any{"error": err.Error()})
}

func mapsUserID(c *echo.Context) (uint, bool) {
	user, ok := c.Get("user").(models.User)
	if !ok || user.ID == 0 {
		return 0, false
	}
	return user.ID, true
}

func (ctrl *Controller) ApiMapsList(c *echo.Context) error {
	rows, err := maps.List(ctrl.DB)
	if err != nil {
		return mapsError(c, err)
	}
	return c.JSON(http.StatusOK, rows)
}

func (ctrl *Controller) ApiMapsCreate(c *echo.Context) error {
	userID, ok := mapsUserID(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication required"})
	}
	var in maps.CreateInput
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := maps.Create(ctrl.DB, userID, in)
	if err != nil {
		return mapsError(c, err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (ctrl *Controller) ApiMapsGet(c *echo.Context) error {
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	row, err := maps.Get(ctrl.DB, id)
	if err != nil {
		return mapsError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}

func (ctrl *Controller) ApiMapsPut(c *echo.Context) error {
	userID, ok := mapsUserID(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication required"})
	}
	id, err := echo.PathParam[uint](c, "id")
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]any{"error": "Record not found"})
	}
	var in maps.SaveInput
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]any{"error": err.Error()})
	}
	row, err := maps.Save(ctrl.DB, id, userID, in)
	if err != nil {
		return mapsError(c, err)
	}
	return c.JSON(http.StatusOK, row)
}
