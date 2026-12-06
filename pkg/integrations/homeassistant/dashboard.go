package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// ErrDashboardPinConflict reports that a native dashboard occupies the managed path.
var ErrDashboardPinConflict = errors.New("the Home Assistant dashboard path is already in use")

// DashboardPin describes a Karakuri page registered in Home Assistant's sidebar.
type DashboardPin struct {
	Title         string `json:"title"`
	Icon          string `json:"icon"`
	RequireAdmin  bool   `json:"require_admin"`
	ShowInSidebar bool   `json:"show_in_sidebar"`
	// URL is the address the pin frames, read back from Home Assistant. A
	// dashboard pin's carries its pin key, so it never leaves the server.
	URL string `json:"-"`
	// NewTab asks Karakuri Assist to open the entry's address in a new tab
	// instead of framing it. Home Assistant itself ignores it.
	NewTab bool `json:"-"`
	// BelowSettings asks Karakuri Assist to show the entry below Settings
	// instead of among the dashboards. Home Assistant itself ignores it.
	BelowSettings bool `json:"-"`
}

// newTabKey and belowSettingsKey are saved beside the iframe strategy for
// Karakuri Assist when the pin opens in a new tab or sits below Settings.
const (
	newTabKey        = "karakuri_new_tab"
	belowSettingsKey = "karakuri_below_settings"
)

type storedDashboard struct {
	DashboardPin
	ID      string `json:"id"`
	URLPath string `json:"url_path"`
	Mode    string `json:"mode"`
}

// managedPage identifies a Webpage dashboard Karakuri keeps in Home Assistant:
// its reserved path, the marker its saved configuration carries, and the path
// its framed address ends with. An entry at the path without the marker
// belongs to someone else and is never changed.
type managedPage struct {
	path         string
	pendingTitle string
	markerKey    string
	markerValue  string
	suffix       string
}

// dashboardPage is the managed entry pinning one Karakuri dashboard.
func dashboardPage(id uuid.UUID) managedPage {
	return managedPage{
		path:         "karakuri-" + id.String(),
		pendingTitle: "Karakuri: " + id.String(),
		markerKey:    "karakuri_dashboard_id",
		markerValue:  id.String(),
		suffix:       "/embed/dashboard/" + id.String(),
	}
}

// flowsPage is the managed entry showing Karakuri's Flows page.
var flowsPage = managedPage{
	path:         "karakuri-flows",
	pendingTitle: "Karakuri: flows",
	markerKey:    "karakuri_page",
	markerValue:  "flows",
	suffix:       "/flows",
}

// findPage reads the reserved path and checks that its content belongs to the page.
func (d *Driver) findPage(ctx context.Context, page managedPage) (*storedDashboard, error) {
	reply, _, err := d.command(ctx, map[string]any{"type": "lovelace/dashboards/list"}, nil)
	if err != nil {
		return nil, err
	}
	var dashboards []storedDashboard
	if err := json.Unmarshal(reply.Result, &dashboards); err != nil {
		return nil, err
	}
	for _, dashboard := range dashboards {
		if dashboard.URLPath != page.path {
			continue
		}
		if dashboard.ID == "" || dashboard.Mode != "storage" {
			return nil, ErrDashboardPinConflict
		}
		reply, _, err := d.command(ctx, map[string]any{"type": "lovelace/config", "url_path": page.path}, nil)
		if err != nil {
			// A hidden entry can survive an interrupted create before its config was saved.
			if reply.Error != nil && reply.Error.Code == "config_not_found" {
				if !dashboard.ShowInSidebar && dashboard.Title == page.pendingTitle {
					return &dashboard, nil
				}
				return nil, ErrDashboardPinConflict
			}
			return nil, err
		}
		var stored map[string]any
		if err := json.Unmarshal(reply.Result, &stored); err != nil {
			return nil, err
		}
		strategy, _ := stored["strategy"].(map[string]any)
		kind, _ := strategy["type"].(string)
		address, _ := strategy["url"].(string)
		parsed, err := url.Parse(address)
		if err != nil || stored[page.markerKey] != page.markerValue || kind != "iframe" ||
			!strings.HasSuffix(parsed.Path, page.suffix) {
			return nil, ErrDashboardPinConflict
		}
		dashboard.URL = address
		dashboard.NewTab = stored[newTabKey] == true
		dashboard.BelowSettings = stored[belowSettingsKey] == true
		return &dashboard, nil
	}
	return nil, nil
}

// getPage reads the page's sidebar entry, if present, including one hidden by
// an unpin.
func (d *Driver) getPage(ctx context.Context, page managedPage) (*DashboardPin, error) {
	entry, err := d.findPage(ctx, page)
	if err != nil || entry == nil {
		return nil, err
	}
	if !entry.ShowInSidebar && entry.Title == page.pendingTitle {
		return nil, nil
	}
	pin := entry.DashboardPin
	return &pin, nil
}

// savePage saves the content before exposing it in the sidebar.
func (d *Driver) savePage(ctx context.Context, page managedPage, address string, pin DashboardPin) error {
	d.dashboardMu.Lock()
	defer d.dashboardMu.Unlock()

	entry, err := d.findPage(ctx, page)
	if err != nil {
		return err
	}
	if entry == nil {
		reply, _, err := d.command(ctx, map[string]any{
			"type": "lovelace/dashboards/create", "url_path": page.path,
			"title": page.pendingTitle, "icon": pin.Icon, "require_admin": pin.RequireAdmin,
			"show_in_sidebar": false,
		}, nil)
		if err != nil {
			return err
		}
		entry = &storedDashboard{}
		if err := json.Unmarshal(reply.Result, entry); err != nil {
			return err
		}
		if entry.ID == "" {
			return errors.New("Home Assistant did not return the dashboard ID")
		}
	}
	// An unchanged address and Karakuri Assist choices need no save.
	if entry.URL != address || entry.NewTab != pin.NewTab || entry.BelowSettings != pin.BelowSettings {
		config := map[string]any{
			page.markerKey: page.markerValue,
			"strategy":     map[string]string{"type": "iframe", "url": address},
		}
		if pin.NewTab {
			config[newTabKey] = true
		}
		if pin.BelowSettings {
			config[belowSettingsKey] = true
		}
		if _, _, err := d.command(ctx, map[string]any{
			"type": "lovelace/config/save", "url_path": page.path, "config": config,
		}, nil); err != nil {
			return err
		}
	}
	_, _, err = d.command(ctx, map[string]any{
		"type": "lovelace/dashboards/update", "dashboard_id": entry.ID,
		"title": pin.Title, "icon": pin.Icon, "require_admin": pin.RequireAdmin,
		"show_in_sidebar": true,
	}, nil)
	return err
}

// removePage hides the managed entry without deleting its configuration.
func (d *Driver) removePage(ctx context.Context, page managedPage) error {
	d.dashboardMu.Lock()
	defer d.dashboardMu.Unlock()

	entry, err := d.findPage(ctx, page)
	if err != nil || entry == nil || !entry.ShowInSidebar {
		return err
	}
	_, _, err = d.command(ctx, map[string]any{
		"type": "lovelace/dashboards/update", "dashboard_id": entry.ID, "show_in_sidebar": false,
	}, nil)
	return err
}

// GetDashboardPin reads a dashboard's sidebar entry, if present, including one
// hidden by an unpin.
func (d *Driver) GetDashboardPin(ctx context.Context, id uuid.UUID) (*DashboardPin, error) {
	return d.getPage(ctx, dashboardPage(id))
}

// SaveDashboardPin points a dashboard's sidebar entry at embedURL.
func (d *Driver) SaveDashboardPin(ctx context.Context, id uuid.UUID, embedURL string, pin DashboardPin) error {
	return d.savePage(ctx, dashboardPage(id), embedURL, pin)
}

// RemoveDashboardPin hides a dashboard's sidebar entry.
func (d *Driver) RemoveDashboardPin(ctx context.Context, id uuid.UUID) error {
	return d.removePage(ctx, dashboardPage(id))
}

// GetFlowsPin reads the Flows sidebar entry, if present, including one hidden
// by an unpin.
func (d *Driver) GetFlowsPin(ctx context.Context) (*DashboardPin, error) {
	return d.getPage(ctx, flowsPage)
}

// SaveFlowsPin points the Flows sidebar entry at flowsURL.
func (d *Driver) SaveFlowsPin(ctx context.Context, flowsURL string, pin DashboardPin) error {
	return d.savePage(ctx, flowsPage, flowsURL, pin)
}

// RemoveFlowsPin hides the Flows sidebar entry.
func (d *Driver) RemoveFlowsPin(ctx context.Context) error {
	return d.removePage(ctx, flowsPage)
}
