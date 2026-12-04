package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/abundo/factum2/models"
)

func TestApiUserDeleteKeepsOnlyTheLastAdmin(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	first := createTestUser(t, db, "admin", "admin-pass-1", true)
	second := createTestUser(t, db, "anders", "admin-pass-2", true)
	operator := createTestUser(t, db, "operator", "operator-pass", false)

	deleteUser := func(id uint) int {
		t.Helper()
		sid := strconv.FormatUint(uint64(id), 10)
		c, rec := jsonRequest(t, http.MethodDelete, "/api/admin/users/"+sid, nil, []string{"id"}, []string{sid})
		if err := ctrl.ApiUserDelete(c); err != nil {
			t.Fatal(err)
		}
		return rec.Code
	}

	if code := deleteUser(operator.ID); code != http.StatusNoContent {
		t.Fatalf("operator delete status = %d", code)
	}
	if code := deleteUser(second.ID); code != http.StatusNoContent {
		t.Fatalf("second admin delete status = %d", code)
	}
	if code := deleteUser(first.ID); code != http.StatusForbidden {
		t.Fatalf("last admin delete status = %d, want 403", code)
	}
	var left models.User
	if err := db.First(&left, first.ID).Error; err != nil {
		t.Fatalf("last admin row: %v", err)
	}
}

func TestApiUserUpdateKeepsLastAdminRole(t *testing.T) {
	db := newTestDB(t)
	ctrl := &Controller{DB: db}
	only := createTestUser(t, db, "admin", "admin-pass-1", true)

	var viewer models.Role
	if err := db.FirstOrCreate(&viewer, models.Role{Name: "viewer"}).Error; err != nil {
		t.Fatal(err)
	}
	sid := strconv.FormatUint(uint64(only.ID), 10)
	c, rec := jsonRequest(t, http.MethodPut, "/api/admin/users/"+sid, models.UserDTO{
		Username: only.Username,
		Name:     "Admin",
		RoleIDs:  []uint{viewer.ID},
	}, []string{"id"}, []string{sid})
	if err := ctrl.ApiUserUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("strip last admin status = %d body=%s", rec.Code, rec.Body.String())
	}

	other := createTestUser(t, db, "anders", "admin-pass-2", true)
	sid = strconv.FormatUint(uint64(other.ID), 10)
	c, rec = jsonRequest(t, http.MethodPut, "/api/admin/users/"+sid, models.UserDTO{
		Username: other.Username,
		Name:     "Anders",
		RoleIDs:  []uint{viewer.ID},
	}, []string{"id"}, []string{sid})
	if err := ctrl.ApiUserUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("strip extra admin status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestNormalizeSortLocale(t *testing.T) {
	got, err := normalizeSortLocale("  SV ")
	if err != nil || got != "sv" {
		t.Fatalf("sv: got %q err %v", got, err)
	}
	got, err = normalizeSortLocale("")
	if err != nil || got != "" {
		t.Fatalf("empty: got %q err %v", got, err)
	}
	if _, err := normalizeSortLocale("de"); err == nil {
		t.Fatal("expected de to be rejected")
	}
}

func TestApiMeUpdateSortLocale(t *testing.T) {
	db := newTestDB(t)
	user := createTestUser(t, db, "ada", "correct-horse", false)
	ctrl := &Controller{DB: db}

	sv := "sv"
	c, rec := jsonRequest(t, http.MethodPut, "/api/me", MeUpdateRequest{
		Name: user.Name, Email: user.Email, SortLocale: &sv,
	}, nil, nil)
	c.Set("user", user)
	if err := ctrl.ApiMeUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["sort_locale"] != "sv" {
		t.Fatalf("response sort_locale = %#v", body["sort_locale"])
	}

	// Omitting the field keeps the saved tag. The password form used to
	// send only name, email, and mobile.
	c, rec = jsonRequest(t, http.MethodPut, "/api/me", map[string]any{
		"name": user.Name, "email": user.Email, "mobile": "",
	}, nil, nil)
	c.Set("user", user)
	if err := ctrl.ApiMeUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("keep status %d body %s", rec.Code, rec.Body.String())
	}
	var stored models.User
	if err := db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.SortLocale != "sv" {
		t.Fatalf("stored sort_locale = %q, want sv", stored.SortLocale)
	}

	c, rec = jsonRequest(t, http.MethodPut, "/api/me", map[string]any{
		"name": user.Name, "email": user.Email, "sort_locale": "de",
	}, nil, nil)
	c.Set("user", user)
	if err := ctrl.ApiMeUpdate(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reject status %d body %s", rec.Code, rec.Body.String())
	}
	if err := db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.SortLocale != "sv" {
		t.Fatalf("rejected update changed sort_locale to %q", stored.SortLocale)
	}
}
