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

// DashboardPin describes a Karakuri dashboard registered in Home Assistant.
type DashboardPin struct {
	Title         string `json:"title"`
	Icon          string `json:"icon"`
	RequireAdmin  bool   `json:"require_admin"`
	ShowInSidebar bool   `json:"show_in_sidebar"`
}

type storedDashboard struct {
	DashboardPin
	ID      string `json:"id"`
	URLPath string `json:"url_path"`
	Mode    string `json:"mode"`
}

type webpageDashboard struct {
	KarakuriDashboardID string `json:"karakuri_dashboard_id"`
	Strategy            struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"strategy"`
}

func dashboardPinPath(id uuid.UUID) string {
	return "karakuri-" + id.String()
}

// pendingDashboardTitle identifies a managed entry that has yet to save its webpage.
func pendingDashboardTitle(id uuid.UUID) string {
	return "Karakuri: " + id.String()
}

// findDashboardPin reads the reserved path and checks that its content belongs to this dashboard.
func (d *Driver) findDashboardPin(ctx context.Context, id uuid.UUID) (*storedDashboard, string, error) {
	path := dashboardPinPath(id)
	reply, _, err := d.command(ctx, map[string]any{"type": "lovelace/dashboards/list"}, nil)
	if err != nil {
		return nil, "", err
	}
	var dashboards []storedDashboard
	if err := json.Unmarshal(reply.Result, &dashboards); err != nil {
		return nil, "", err
	}
	for _, dashboard := range dashboards {
		if dashboard.URLPath != path {
			continue
		}
		if dashboard.ID == "" || dashboard.Mode != "storage" {
			return nil, "", ErrDashboardPinConflict
		}
		reply, _, err := d.command(ctx, map[string]any{"type": "lovelace/config", "url_path": path}, nil)
		if err != nil {
			// A hidden entry can survive an interrupted create before its config was saved.
			if reply.Error != nil && reply.Error.Code == "config_not_found" {
				if !dashboard.ShowInSidebar && dashboard.Title == pendingDashboardTitle(id) {
					return &dashboard, "", nil
				}
				return nil, "", ErrDashboardPinConflict
			}
			return nil, "", err
		}
		var config webpageDashboard
		if err := json.Unmarshal(reply.Result, &config); err != nil {
			return nil, "", err
		}
		address, err := url.Parse(config.Strategy.URL)
		if err != nil || config.KarakuriDashboardID != id.String() || config.Strategy.Type != "iframe" ||
			!strings.HasSuffix(address.Path, "/embed/dashboard/"+id.String()) {
			return nil, "", ErrDashboardPinConflict
		}
		return &dashboard, config.Strategy.URL, nil
	}
	return nil, "", nil
}

// GetDashboardPin reads the current sidebar entry, if present.
func (d *Driver) GetDashboardPin(ctx context.Context, id uuid.UUID) (*DashboardPin, error) {
	entry, _, err := d.findDashboardPin(ctx, id)
	if err != nil || entry == nil {
		return nil, err
	}
	if !entry.ShowInSidebar && entry.Title == pendingDashboardTitle(id) {
		return nil, nil
	}
	return &entry.DashboardPin, nil
}

// SaveDashboardPin saves the content before exposing it in the sidebar.
func (d *Driver) SaveDashboardPin(ctx context.Context, id uuid.UUID, embedURL string, pin DashboardPin) error {
	d.dashboardMu.Lock()
	defer d.dashboardMu.Unlock()

	entry, existingURL, err := d.findDashboardPin(ctx, id)
	if err != nil {
		return err
	}
	path := dashboardPinPath(id)
	if entry == nil {
		reply, _, err := d.command(ctx, map[string]any{
			"type": "lovelace/dashboards/create", "url_path": path,
			"title": pendingDashboardTitle(id), "icon": pin.Icon, "require_admin": pin.RequireAdmin,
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
	if existingURL != embedURL {
		if _, _, err := d.command(ctx, map[string]any{
			"type": "lovelace/config/save", "url_path": path,
			"config": map[string]any{
				"karakuri_dashboard_id": id.String(),
				"strategy":              map[string]string{"type": "iframe", "url": embedURL},
			},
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

// RemoveDashboardPin hides the managed entry without deleting its dashboard configuration.
func (d *Driver) RemoveDashboardPin(ctx context.Context, id uuid.UUID) error {
	d.dashboardMu.Lock()
	defer d.dashboardMu.Unlock()

	entry, _, err := d.findDashboardPin(ctx, id)
	if err != nil || entry == nil || !entry.ShowInSidebar {
		return err
	}
	_, _, err = d.command(ctx, map[string]any{
		"type": "lovelace/dashboards/update", "dashboard_id": entry.ID, "show_in_sidebar": false,
	}, nil)
	return err
}
