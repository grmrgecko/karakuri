package api_test

import (
	"net/http"
	"testing"

	"github.com/grmrgecko/karakuri/internal/config"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFlowsPinFollowsAssistFeatures locks the Flows pin's dependence on
// Karakuri Assist. Home Assistant draws a blank for an unregistered karakuri:
// icon and ignores the new tab and placement keys, so each is refused until
// karakuri_assist/info reports it, while a plain mdi: pin is accepted either way.
// Once reported, the choices are saved beside the iframe strategy, where the
// sidebar module reads them.
func TestFlowsPinFollowsAssistFeatures(t *testing.T) {
	ts, bearer, fake, mgr := setupHAAPITest(t)
	previous := config.C.Server.BaseURL
	config.C.Server.BaseURL = "https://karakuri.example.com"
	t.Cleanup(func() { config.C.Server.BaseURL = previous })

	status, resp := doJSON(t, ts, bearer, http.MethodPost, "/api/connections", map[string]any{
		"name": "Home Assistant", "kind": "homeassistant",
		"config": map[string]any{"base_url": fake.URL, "token": haTestToken},
	})
	require.Equalf(t, http.StatusCreated, status, "the connection must be created: %v", resp)
	connID := resp["data"].(map[string]any)["id"].(string)
	waitForConnected(t, mgr, connID)
	path := "/api/connections/" + connID + "/home-assistant/flows-pin"

	// Without Karakuri Assist, which answers unknown_command.
	status, resp = doJSON(t, ts, bearer, http.MethodGet, path, nil)
	require.Equalf(t, http.StatusOK, status, "the pin status must be served: %v", resp)
	assert.Empty(t, resp["data"].(map[string]any)["assist_features"],
		"a Home Assistant without Karakuri Assist offers no sidebar features")

	pin := func(extra map[string]any) (int, map[string]any) {
		body := map[string]any{"title": "Karakuri Flows", "icon": "mdi:transit-detour", "require_admin": true}
		for key, value := range extra {
			body[key] = value
		}
		return doJSON(t, ts, bearer, http.MethodPut, path, body)
	}
	refused := []struct {
		name  string
		extra map[string]any
	}{
		{"kuri icon", map[string]any{"icon": "karakuri:kuri"}},
		{"new tab", map[string]any{"new_tab": true}},
		{"below Settings", map[string]any{"below_settings": true}},
	}
	for _, tc := range refused {
		status, resp = pin(tc.extra)
		assert.Equalf(t, http.StatusBadRequest, status, "the %s needs Karakuri Assist: %v", tc.name, resp)
	}
	status, resp = pin(nil)
	require.Equalf(t, http.StatusOK, status, "a plain mdi: pin needs nothing from Karakuri Assist: %v", resp)
	assert.Equal(t, map[string]any{
		"karakuri_page": "flows",
		"strategy":      map[string]any{"type": "iframe", "url": "https://karakuri.example.com/flows"},
	}, fake.DashboardConfig("karakuri-flows"), "a plain pin stores no Karakuri Assist keys")

	// With Karakuri Assist reporting every feature.
	fake.SetAssistFeatures([]string{homeassistant.AssistSidebarBottom, homeassistant.AssistSidebarNewTab, homeassistant.AssistIconKuri})
	status, resp = pin(map[string]any{"icon": "karakuri:kuri", "new_tab": true, "below_settings": true})
	require.Equalf(t, http.StatusOK, status, "every reported feature is accepted: %v", resp)
	assert.Equal(t, map[string]any{
		"karakuri_page":           "flows",
		"karakuri_new_tab":        true,
		"karakuri_below_settings": true,
		"strategy":                map[string]any{"type": "iframe", "url": "https://karakuri.example.com/flows"},
	}, fake.DashboardConfig("karakuri-flows"), "the sidebar module reads both choices beside the strategy")

	status, resp = doJSON(t, ts, bearer, http.MethodGet, path, nil)
	require.Equalf(t, http.StatusOK, status, "the pin status must be served: %v", resp)
	saved := resp["data"].(map[string]any)["pin"].(map[string]any)
	assert.Equal(t, "karakuri:kuri", saved["icon"], "the icon is read back from Home Assistant")
	assert.Equal(t, true, saved["new_tab"], "the new tab choice is read back from Home Assistant")
	assert.Equal(t, true, saved["below_settings"], "the placement is read back from Home Assistant")
}
