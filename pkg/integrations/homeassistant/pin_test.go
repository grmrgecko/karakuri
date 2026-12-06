package homeassistant

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant/hatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFrameOriginsFollowTheConnection locks discovery: a running connection
// contributes its own origin and the URLs Home Assistant is configured with,
// and stopping it withdraws them.
func TestFrameOriginsFollowTheConnection(t *testing.T) {
	srv := hatest.New(testToken)
	t.Cleanup(srv.Close)
	srv.SetConfig(map[string]any{"external_url": "https://HA.example.com/", "internal_url": "http://homeassistant.local:8123/lovelace"})

	driver := startTestDriver(t, srv)
	own := originsOf(srv.URL)
	require.Len(t, own, 1)
	want := []string{own[0], "https://ha.example.com", "http://homeassistant.local:8123"}
	waitFor(t, 5*time.Second, func() bool {
		origins := FrameOrigins()
		return slices.Contains(origins, want[1]) && slices.Contains(origins, want[2])
	}, "the configured Home Assistant URLs were never discovered")
	assert.Subset(t, FrameOrigins(), want)

	driver.Stop()
	for _, origin := range want {
		assert.NotContains(t, FrameOrigins(), origin, "a stopped connection frames nothing")
	}
}

// TestFlowsPinLifecycle locks the Flows sidebar entry: it is created hidden,
// filled, then shown; updates reuse it; unpinning only hides it; and an entry
// at the reserved path that Karakuri did not make is never touched.
func TestFlowsPinLifecycle(t *testing.T) {
	srv := hatest.New(testToken)
	t.Cleanup(srv.Close)
	driver := startTestDriver(t, srv)
	ctx := context.Background()

	pin, err := driver.GetFlowsPin(ctx)
	require.NoError(t, err)
	assert.Nil(t, pin, "nothing is pinned yet")

	entry := DashboardPin{Title: "Karakuri Flows", Icon: "mdi:robot", ShowInSidebar: true}
	require.NoError(t, driver.SaveFlowsPin(ctx, "https://karakuri.example.com/flows", entry))
	pin, err = driver.GetFlowsPin(ctx)
	require.NoError(t, err)
	require.NotNil(t, pin)
	assert.Equal(t, "Karakuri Flows", pin.Title)
	assert.True(t, pin.ShowInSidebar)
	assert.Equal(t, "https://karakuri.example.com/flows", pin.URL)
	assert.Equal(t, map[string]any{
		"karakuri_page": "flows",
		"strategy":      map[string]any{"type": "iframe", "url": "https://karakuri.example.com/flows"},
	}, srv.DashboardConfig("karakuri-flows"))

	entry.Title = "Automations"
	require.NoError(t, driver.SaveFlowsPin(ctx, "https://flows.example.com/flows", entry))
	require.Len(t, srv.Dashboards(), 1, "an update reuses the entry")
	pin, err = driver.GetFlowsPin(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Automations", pin.Title)
	assert.Equal(t, "https://flows.example.com/flows", pin.URL)
	assert.False(t, pin.NewTab)

	// The new tab choice is saved beside the strategy for Karakuri Assist, and
	// clearing it removes the key.
	entry.NewTab = true
	require.NoError(t, driver.SaveFlowsPin(ctx, "https://flows.example.com/flows", entry))
	assert.Equal(t, true, srv.DashboardConfig("karakuri-flows").(map[string]any)["karakuri_new_tab"])
	pin, err = driver.GetFlowsPin(ctx)
	require.NoError(t, err)
	assert.True(t, pin.NewTab)
	entry.NewTab = false
	require.NoError(t, driver.SaveFlowsPin(ctx, "https://flows.example.com/flows", entry))
	assert.NotContains(t, srv.DashboardConfig("karakuri-flows"), "karakuri_new_tab")

	// Placement below Settings is saved the same way.
	entry.BelowSettings = true
	require.NoError(t, driver.SaveFlowsPin(ctx, "https://flows.example.com/flows", entry))
	assert.Equal(t, true, srv.DashboardConfig("karakuri-flows").(map[string]any)["karakuri_below_settings"])
	pin, err = driver.GetFlowsPin(ctx)
	require.NoError(t, err)
	assert.True(t, pin.BelowSettings)
	entry.BelowSettings = false
	require.NoError(t, driver.SaveFlowsPin(ctx, "https://flows.example.com/flows", entry))
	assert.NotContains(t, srv.DashboardConfig("karakuri-flows"), "karakuri_below_settings")

	require.NoError(t, driver.RemoveFlowsPin(ctx))
	pin, err = driver.GetFlowsPin(ctx)
	require.NoError(t, err)
	require.NotNil(t, pin, "unpinning keeps the entry")
	assert.False(t, pin.ShowInSidebar)

	// A dashboard pin's entry is not the Flows entry.
	id := uuid.New()
	require.NoError(t, driver.SaveDashboardPin(ctx, id, "https://karakuri.example.com/embed/dashboard/"+id.String(), entry))
	pin, err = driver.GetDashboardPin(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "https://karakuri.example.com/embed/dashboard/"+id.String(), pin.URL)

	// Someone else's dashboard at the reserved path is left alone.
	srv.SetDashboardConfig("karakuri-flows", map[string]any{"views": []any{}})
	_, err = driver.GetFlowsPin(ctx)
	assert.ErrorIs(t, err, ErrDashboardPinConflict)
	assert.ErrorIs(t, driver.SaveFlowsPin(ctx, "https://karakuri.example.com/flows", entry), ErrDashboardPinConflict)
	assert.ErrorIs(t, driver.RemoveFlowsPin(ctx), ErrDashboardPinConflict)
}

// TestAssistFeatures reads what the Karakuri Assist integration offers, and
// reads none when it is missing or predates the question.
func TestAssistFeatures(t *testing.T) {
	srv := hatest.New(testToken)
	t.Cleanup(srv.Close)
	driver := startTestDriver(t, srv)
	ctx := context.Background()

	features, err := driver.AssistFeatures(ctx)
	require.NoError(t, err)
	assert.Empty(t, features, "no integration offers nothing")

	srv.SetAssistFeatures([]string{AssistSidebarBottom, AssistSidebarNewTab})
	features, err = driver.AssistFeatures(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{AssistSidebarBottom, AssistSidebarNewTab}, features)
}
