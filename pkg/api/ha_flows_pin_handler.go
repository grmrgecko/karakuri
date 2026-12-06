package api

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/grmrgecko/karakuri/internal/config"
	"github.com/grmrgecko/karakuri/pkg/access"
	"github.com/grmrgecko/karakuri/pkg/apiutil"
	"github.com/grmrgecko/karakuri/pkg/connops"
	apperrors "github.com/grmrgecko/karakuri/pkg/errors"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant"
	"github.com/grmrgecko/karakuri/pkg/middleware"
	perm "github.com/grmrgecko/karakuri/pkg/permissions"
	"github.com/swaggest/rest/nethttp"
	"github.com/swaggest/rest/web"
	"github.com/swaggest/usecase"
)

type haFlowsPinInput struct {
	ID string `path:"id"`
}

type haFlowsPinSaveInput struct {
	ID            string `path:"id"`
	Title         string `json:"title" maxLength:"120"`
	Icon          string `json:"icon" maxLength:"80"`
	RequireAdmin  bool   `json:"require_admin"`
	NewTab        bool   `json:"new_tab" description:"Open Karakuri in a new tab from the entry. Needs Karakuri Assist."`
	BelowSettings bool   `json:"below_settings" description:"Show the entry below Settings. Needs Karakuri Assist."`
}

// haFlowsPin is the Flows sidebar entry as a connection's settings edit it.
type haFlowsPin struct {
	homeassistant.DashboardPin
	NewTab        bool `json:"new_tab" description:"Whether Karakuri Assist opens the entry in a new tab."`
	BelowSettings bool `json:"below_settings" description:"Whether Karakuri Assist shows the entry below Settings."`
}

// haFlowsPinStatus is the Flows sidebar entry as a connection's settings show it.
type haFlowsPinStatus struct {
	Pin            *haFlowsPin `json:"pin"`
	FrameOrigins   []string    `json:"frame_origins" description:"Browser origins allowed to frame Karakuri, from security.frame_origins and the Home Assistant connections."`
	AssistFeatures []string    `json:"assist_features" description:"Sidebar features the installed Karakuri Assist integration provides, such as sidebar_bottom and sidebar_new_tab."`
	PinError       string      `json:"pin_error,omitempty"`
	PinWarning     string      `json:"pin_warning,omitempty"`
}

// haFlowsPinIcon admits Material Design Icons and the karakuri icon set that
// Karakuri Assist registers.
var haFlowsPinIcon = regexp.MustCompile(`^(?:mdi|karakuri):[a-z0-9]+(?:-[a-z0-9]+)*$`)

// haPinBaseURL parses server.base_url, the browser-facing address every sidebar
// entry frames, or explains why it cannot be used.
func haPinBaseURL() (*url.URL, string) {
	base, err := url.Parse(config.C.Server.BaseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" ||
		(base.Scheme != "https" && base.Scheme != "http") {
		return nil, "Set server.base_url to the browser-accessible Karakuri URL."
	}
	return base, ""
}

// TrustedFrameOrigins lists the origins allowed to frame Karakuri's signed-in
// pages: security.frame_origins and those Home Assistant connections report.
func TrustedFrameOrigins() []string {
	origins := slices.Clone(config.C.Security.FrameOrigins)
	for _, origin := range homeassistant.FrameOrigins() {
		if !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	return origins
}

// haPinMixedContent warns when Home Assistant is reached over HTTPS but
// Karakuri is not, since browsers refuse an HTTP frame inside an HTTPS page.
func haPinMixedContent() string {
	base, pinError := haPinBaseURL()
	if pinError != "" || base.Scheme == "https" {
		return ""
	}
	for _, origin := range TrustedFrameOrigins() {
		if strings.HasPrefix(origin, "https:") {
			return "Home Assistant is reached at " + origin + ", and browsers there will not show an HTTP server.base_url. Serve Karakuri over HTTPS."
		}
	}
	return ""
}

// haFlowsPinDriver resolves the connection's driver for a sidebar change.
func haFlowsPinDriver(ctx context.Context, id string) (*homeassistant.Driver, error) {
	connection, err := access.Connection(ctx, callerID(ctx), id, access.Admin)
	if err != nil {
		return nil, err
	}
	if connection.Kind != homeassistant.Kind || !connection.Enabled {
		return nil, apperrors.ErrValidation.WithMessage("choose an enabled Home Assistant connection")
	}
	return connops.HADriver(connection.ID.String())
}

// registerHAFlowsPinRoutes registers the Flows sidebar entry a Home Assistant
// connection's administrators manage.
func registerHAFlowsPinRoutes(s *web.Service, bearerDoc func(http.Handler) http.Handler) {
	routes := s.With(middleware.Auth(), middleware.RequirePermission(perm.PermConnectionsWrite),
		requireConnection(access.Admin), bearerDoc)
	const path = "/connections/{id}/home-assistant/flows-pin"

	read := usecase.NewInteractor(func(ctx context.Context, in haFlowsPinInput, out *apiutil.Success[haFlowsPinStatus]) error {
		driver, err := haFlowsPinDriver(ctx, in.ID)
		if err != nil {
			return err
		}
		out.Data.FrameOrigins = TrustedFrameOrigins()
		_, out.Data.PinError = haPinBaseURL()
		out.Data.PinWarning = haPinMixedContent()
		if out.Data.AssistFeatures, err = driver.AssistFeatures(ctx); err != nil {
			return dashboardHAPinError(err)
		}
		pin, err := driver.GetFlowsPin(ctx)
		if err != nil {
			return dashboardHAPinError(err)
		}
		if pin != nil {
			out.Data.Pin = &haFlowsPin{DashboardPin: *pin, NewTab: pin.NewTab, BelowSettings: pin.BelowSettings}
		}
		return nil
	})
	read.SetTitle("Read Home Assistant Flows Pin")
	save := usecase.NewInteractor(func(ctx context.Context, in haFlowsPinSaveInput, out *apiutil.Success[haFlowsPin]) error {
		driver, err := haFlowsPinDriver(ctx, in.ID)
		if err != nil {
			return err
		}
		base, pinError := haPinBaseURL()
		if pinError != "" {
			return apperrors.ErrValidation.WithMessage(pinError)
		}
		title, icon := strings.TrimSpace(in.Title), strings.TrimSpace(in.Icon)
		if title == "" || !haFlowsPinIcon.MatchString(icon) {
			return apperrors.ErrValidation.WithMessage("enter a sidebar title and an icon such as mdi:transit-detour")
		}

		// Options that rely on Karakuri Assist need an installed version that
		// provides them, or Home Assistant would show a blank icon or ignore the tab.
		kuri := strings.HasPrefix(icon, "karakuri:")
		if in.NewTab || in.BelowSettings || kuri {
			features, err := driver.AssistFeatures(ctx)
			if err != nil {
				return dashboardHAPinError(err)
			}
			if in.NewTab && !slices.Contains(features, homeassistant.AssistSidebarNewTab) {
				return apperrors.ErrValidation.WithMessage("opening in a new tab needs the Karakuri Assist integration in Home Assistant")
			}
			if in.BelowSettings && !slices.Contains(features, homeassistant.AssistSidebarBottom) {
				return apperrors.ErrValidation.WithMessage("showing the entry below Settings needs the Karakuri Assist integration in Home Assistant")
			}
			if kuri && !slices.Contains(features, homeassistant.AssistIconKuri) {
				return apperrors.ErrValidation.WithMessage("karakuri: icons need the Karakuri Assist integration in Home Assistant")
			}
		}
		pin := homeassistant.DashboardPin{Title: title, Icon: icon, RequireAdmin: in.RequireAdmin, ShowInSidebar: true,
			NewTab: in.NewTab, BelowSettings: in.BelowSettings}
		if err := driver.SaveFlowsPin(ctx, base.JoinPath("flows").String(), pin); err != nil {
			return dashboardHAPinError(err)
		}
		out.Data = haFlowsPin{DashboardPin: pin, NewTab: in.NewTab, BelowSettings: in.BelowSettings}
		return nil
	})
	save.SetTitle("Pin Flows to Home Assistant")
	remove := usecase.NewInteractor(func(ctx context.Context, in haFlowsPinInput, out *apiutil.Success[bool]) error {
		driver, err := haFlowsPinDriver(ctx, in.ID)
		if err != nil {
			return err
		}
		if err := driver.RemoveFlowsPin(ctx); err != nil {
			return dashboardHAPinError(err)
		}
		out.Data = true
		return nil
	})
	remove.SetTitle("Unpin Flows from Home Assistant")

	routes.Method(http.MethodGet, path, nethttp.NewHandler(read))
	routes.Method(http.MethodPut, path, nethttp.NewHandler(save))
	routes.Method(http.MethodDelete, path, nethttp.NewHandler(remove))
}
