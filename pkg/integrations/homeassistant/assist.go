package homeassistant

import (
	"context"
	"encoding/json"
)

// Karakuri Assist features that change how sidebar pins behave.
const (
	// AssistSidebarBottom moves the Flows entry below Settings when its pin asks.
	AssistSidebarBottom = "sidebar_bottom"
	// AssistSidebarNewTab opens the Flows entry in a new tab when its pin asks.
	AssistSidebarNewTab = "sidebar_new_tab"
	// AssistIconKuri registers the karakuri:kuri icon in Home Assistant's frontend.
	AssistIconKuri = "icon_kuri"
)

// AssistFeatures asks the Karakuri Assist integration which sidebar features it
// provides. Without the integration, or with a version that predates the
// question, it returns none and no error.
func (d *Driver) AssistFeatures(ctx context.Context) ([]string, error) {
	reply, _, err := d.command(ctx, map[string]any{"type": "karakuri_assist/info"}, nil)
	if err != nil {
		if reply.Error != nil && reply.Error.Code == "unknown_command" {
			return []string{}, nil
		}
		return nil, err
	}
	var info struct {
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(reply.Result, &info); err != nil {
		return nil, err
	}
	if info.Features == nil {
		info.Features = []string{}
	}
	return info.Features, nil
}
