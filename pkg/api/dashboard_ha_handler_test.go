package api_test

import (
	"net/http"
	"testing"

	db "github.com/grmrgecko/karakuri/pkg/database"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant"
	"github.com/grmrgecko/karakuri/pkg/models"
	"github.com/grmrgecko/karakuri/pkg/permissions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDashboardHAPinRequiresAdministration keeps normal shares from using an administrator's Home Assistant credentials.
func TestDashboardHAPinRequiresAdministration(t *testing.T) {
	ts, admin := setupTestServer(t)
	owner := sessionWith(t, "pin-owner", permissions.PermDashboardsWrite, permissions.PermConnectionsInvoke)
	editor := sessionWith(t, "pin-editor", permissions.PermDashboardsWrite, permissions.PermConnectionsInvoke)
	status, result := doJSON(t, ts, owner, http.MethodPost, "/api/dashboards", map[string]any{"name": "Kitchen"})
	require.Equal(t, http.StatusCreated, status, result)
	dashboardPath := "/api/dashboards/" + result["data"].(map[string]any)["id"].(string)
	status, result = doJSON(t, ts, owner, http.MethodPost, dashboardPath+"/shares",
		map[string]any{"username": "pin-editor", "permission": "edit"})
	require.Equal(t, http.StatusCreated, status, result)

	var connectionOwner models.User
	require.NoError(t, db.DB.Where("username = ?", "admin").First(&connectionOwner).Error)
	connection := models.Connection{Name: "HA", Kind: homeassistant.Kind, OwnerID: &connectionOwner.ID, Enabled: true}
	require.NoError(t, models.SaveConnection(&connection))
	status, result = doJSON(t, ts, admin, http.MethodPost, "/api/connections/"+connection.ID.String()+"/shares",
		map[string]any{"username": "pin-owner", "permission": "use"})
	require.Equal(t, http.StatusCreated, status, result)

	base := dashboardPath + "/home-assistant"
	status, result = doJSON(t, ts, editor, http.MethodGet, base, nil)
	assert.Equal(t, http.StatusForbidden, status, result)
	status, result = doJSON(t, ts, owner, http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, status, result)
	assert.Empty(t, result["data"].(map[string]any)["connections"])
	status, result = doJSON(t, ts, owner, http.MethodPut, base+"/"+connection.ID.String(),
		map[string]any{"title": "Kitchen", "icon": "mdi:home"})
	assert.Equal(t, http.StatusForbidden, status, result)
}
