package api_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	db "github.com/grmrgecko/karakuri/pkg/database"
	"github.com/grmrgecko/karakuri/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPinKeyOpensOnlyItsEmbed locks the Home Assistant pin key contract: the
// key reads its own dashboard and nothing else, never signs anyone in, is not a
// render key, operates only when its pin allows it and its owner may, and stops
// working when its owner loses view access or the key is deleted.
func TestPinKeyOpensOnlyItsEmbed(t *testing.T) {
	ts, admin := setupTestServer(t)
	withEncryptionKey(t)

	makeDashboard := func(name string) string {
		status, resp := doJSON(t, ts, admin, http.MethodPost, "/api/dashboards", map[string]any{"name": name})
		require.Equalf(t, http.StatusCreated, status, "creating %s: %v", name, resp)
		return resp["data"].(map[string]any)["id"].(string)
	}
	hall := makeDashboard("Hall panel")
	other := makeDashboard("Other panel")

	makePinKey := func(username string, operate bool) (*models.APIKey, string) {
		var user models.User
		require.NoError(t, db.DB.Where("username = ?", username).First(&user).Error)
		dashboardID := uuid.MustParse(hall)
		key := &models.APIKey{UserID: user.ID, Name: "Home Assistant pin: HA", DashboardID: &dashboardID, Embed: true, Operate: operate}
		raw, err := key.Generate()
		require.NoError(t, err)
		require.NoError(t, db.DB.Create(key).Error)
		return key, raw
	}
	canOperate := func(raw string) any {
		status, resp := doJSON(t, ts, raw, http.MethodGet, "/api/dashboards/"+hall, nil)
		require.Equalf(t, http.StatusOK, status, "the pin key reads its dashboard: %v", resp)
		return resp["data"].(map[string]any)["can_operate"]
	}

	t.Run("a pin key reads only its dashboard and never signs in", func(t *testing.T) {
		key, raw := makePinKey("admin", false)
		assert.Equal(t, false, canOperate(raw), "a pin that does not allow operation shows readings")

		status, _ := doJSON(t, ts, raw, http.MethodGet, "/api/dashboards/"+other, nil)
		assert.Equal(t, http.StatusNotFound, status, "the pin key opens no other private dashboard")
		status, _ = doJSON(t, ts, raw, http.MethodGet, "/api/auth/me", nil)
		assert.Equal(t, http.StatusUnauthorized, status, "the pin key signs nobody in")
		assert.Equal(t, http.StatusNotFound, getStatus(t, ts, "/dashboard/"+hall+"/render/100x100.png?token="+raw),
			"the pin key is not a render key")

		status, resp := doJSON(t, ts, admin, http.MethodGet, "/api/api_keys?dashboard_id="+hall, nil)
		require.Equal(t, http.StatusOK, status)
		assert.Empty(t, resp["data"], "the render page's key list omits pin keys")
		status, _ = doJSON(t, ts, admin, http.MethodGet, fmt.Sprintf("/api/api_keys/%d/value", key.ID), nil)
		assert.Equal(t, http.StatusForbidden, status, "a pin key's value is never revealed again")

		require.NoError(t, db.DB.Model(key).Update("operate", true).Error)
		assert.Equal(t, true, canOperate(raw), "the owner may operate, so a pin that allows it operates")

		require.NoError(t, db.DB.Delete(&models.APIKey{}, key.ID).Error)
		status, _ = doJSON(t, ts, raw, http.MethodGet, "/api/dashboards/"+hall, nil)
		assert.Equal(t, http.StatusNotFound, status, "a deleted pin key opens nothing")
	})

	t.Run("a pin key carries no more than its owner holds", func(t *testing.T) {
		sessionWith(t, "pin-reader")
		status, resp := doJSON(t, ts, admin, http.MethodPost, "/api/dashboards/"+hall+"/shares",
			map[string]any{"username": "pin-reader", "permission": "read"})
		require.Equalf(t, http.StatusCreated, status, "sharing: %v", resp)
		shareID := fmt.Sprint(resp["data"].(map[string]any)["id"])

		_, raw := makePinKey("pin-reader", true)
		assert.Equal(t, false, canOperate(raw), "a read share cannot operate, so neither can its pin")

		status, _ = doJSON(t, ts, admin, http.MethodDelete, "/api/dashboards/"+hall+"/shares/"+shareID, nil)
		require.Equal(t, http.StatusOK, status)
		status, _ = doJSON(t, ts, raw, http.MethodGet, "/api/dashboards/"+hall, nil)
		assert.Equal(t, http.StatusNotFound, status, "unsharing the owner stops the pin")
	})
}
