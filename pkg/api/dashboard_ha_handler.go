package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/internal/config"
	"github.com/grmrgecko/karakuri/pkg/access"
	"github.com/grmrgecko/karakuri/pkg/apiutil"
	"github.com/grmrgecko/karakuri/pkg/connops"
	apperrors "github.com/grmrgecko/karakuri/pkg/errors"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant"
	"github.com/grmrgecko/karakuri/pkg/middleware"
	"github.com/grmrgecko/karakuri/pkg/models"
	perm "github.com/grmrgecko/karakuri/pkg/permissions"
	"github.com/swaggest/rest/nethttp"
	"github.com/swaggest/rest/web"
	"github.com/swaggest/usecase"
)

type dashboardHAInput struct {
	ID string `path:"id"`
}

type dashboardHAPinInput struct {
	ID           string `path:"id"`
	ConnectionID string `path:"connectionId"`
}

type dashboardHAPinSaveInput struct {
	ID           string `path:"id"`
	ConnectionID string `path:"connectionId"`
	Title        string `json:"title" maxLength:"120"`
	Icon         string `json:"icon" maxLength:"80"`
	RequireAdmin bool   `json:"require_admin"`
}

type dashboardHATarget struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type dashboardHAOptions struct {
	Connections []dashboardHATarget `json:"connections"`
	PinError    string              `json:"pin_error,omitempty"`
}

var haPinIcon = regexp.MustCompile(`^mdi:[a-z0-9]+(?:-[a-z0-9]+)*$`)

// managedPinDashboard loads the dashboard and checks its sharing permission.
func managedPinDashboard(ctx context.Context, rawID string) (*models.Dashboard, error) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return nil, apperrors.ErrNotFound.WithMessage("dashboard not found")
	}
	dashboard, err := models.FindDashboardByID(id)
	if err != nil {
		return nil, apperrors.ErrNotFound.WithMessage("dashboard not found")
	}
	if !canManageDashboard(ctx, dashboard) {
		if !canReadDashboard(ctx, dashboard) {
			return nil, apperrors.ErrNotFound.WithMessage("dashboard not found")
		}
		return nil, apperrors.ErrForbidden.WithMessage("dashboard admin access is required")
	}
	return dashboard, nil
}

// managedPinTarget authorizes the outbound dashboard administration operation.
func managedPinTarget(ctx context.Context, in dashboardHAPinInput) (*models.Dashboard, *homeassistant.Driver, error) {
	dashboard, err := managedPinDashboard(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	connection, err := access.Connection(ctx, callerID(ctx), in.ConnectionID, access.Admin)
	if err != nil {
		return nil, nil, err
	}
	if connection.Kind != homeassistant.Kind || !connection.Enabled {
		return nil, nil, apperrors.ErrValidation.WithMessage("choose an enabled Home Assistant connection")
	}
	driver, err := connops.HADriver(connection.ID.String())
	return dashboard, driver, err
}

// dashboardHAEmbedURL builds an embed address from trusted server configuration.
func dashboardHAEmbedURL(id uuid.UUID) (string, string) {
	if config.C.Security.HomeAssistantOrigin == "" {
		return "", "Set security.home_assistant_origin to the Home Assistant browser origin."
	}
	base, err := url.Parse(config.C.Server.BaseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" ||
		(base.Scheme != "https" && base.Scheme != "http") {
		return "", "Set server.base_url to the browser-accessible Karakuri URL."
	}
	if strings.HasPrefix(config.C.Security.HomeAssistantOrigin, "https:") && base.Scheme != "https" {
		return "", "Set an HTTPS server.base_url when Home Assistant uses HTTPS."
	}
	return base.JoinPath("embed", "dashboard", id.String()).String(), ""
}

// dashboardHAPinError reports failures without emitting credentials or request data.
func dashboardHAPinError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, homeassistant.ErrDashboardPinConflict) {
		return apperrors.ErrConflict.WithMessage(err.Error())
	}
	return apperrors.ErrBadGateway.WithMessage("Home Assistant dashboard request failed: " + err.Error())
}

// registerDashboardHARoutes registers Home Assistant pin management for share administrators.
func registerDashboardHARoutes(s *web.Service, bearerDoc func(http.Handler) http.Handler) {
	routes := s.With(middleware.Auth(), middleware.RequirePermission(perm.PermDashboardsWrite),
		middleware.RequirePermission(perm.PermConnectionsInvoke), bearerDoc)
	const path = "/dashboards/{id}/home-assistant"
	const target = path + "/{connectionId}"

	options := usecase.NewInteractor(func(ctx context.Context, in dashboardHAInput, out *apiutil.Success[dashboardHAOptions]) error {
		dashboard, err := managedPinDashboard(ctx, in.ID)
		if err != nil {
			return err
		}
		connections, err := models.ListConnections()
		if err != nil {
			return apperrors.ErrInternal.WithError(err)
		}
		out.Data.Connections = []dashboardHATarget{}
		for _, connection := range connections {
			if connection.Kind == homeassistant.Kind && connection.Enabled &&
				access.AuthorizeConnection(ctx, callerID(ctx), connection, access.Admin) == nil {
				out.Data.Connections = append(out.Data.Connections, dashboardHATarget{ID: connection.ID, Name: connection.Name})
			}
		}
		_, out.Data.PinError = dashboardHAEmbedURL(dashboard.ID)
		return nil
	})
	options.SetTitle("List Home Assistant Pin Targets")
	read := usecase.NewInteractor(func(ctx context.Context, in dashboardHAPinInput, out *apiutil.Success[*homeassistant.DashboardPin]) error {
		dashboard, driver, err := managedPinTarget(ctx, in)
		if err != nil {
			return err
		}
		out.Data, err = driver.GetDashboardPin(ctx, dashboard.ID)
		return dashboardHAPinError(err)
	})
	read.SetTitle("Read Home Assistant Pin")
	save := usecase.NewInteractor(func(ctx context.Context, in dashboardHAPinSaveInput, out *apiutil.Success[homeassistant.DashboardPin]) error {
		dashboard, driver, err := managedPinTarget(ctx, dashboardHAPinInput{ID: in.ID, ConnectionID: in.ConnectionID})
		if err != nil {
			return err
		}
		if dashboard.DeployedVersion == 0 {
			return apperrors.ErrValidation.WithMessage("deploy this dashboard before pinning it")
		}
		embedURL, pinError := dashboardHAEmbedURL(dashboard.ID)
		if pinError != "" {
			return apperrors.ErrValidation.WithMessage(pinError)
		}
		title, icon := strings.TrimSpace(in.Title), strings.TrimSpace(in.Icon)
		if title == "" || !haPinIcon.MatchString(icon) {
			return apperrors.ErrValidation.WithMessage("enter a sidebar title and an mdi: icon")
		}
		pin := homeassistant.DashboardPin{Title: title, Icon: icon, RequireAdmin: in.RequireAdmin, ShowInSidebar: true}
		if err := driver.SaveDashboardPin(ctx, dashboard.ID, embedURL, pin); err != nil {
			return dashboardHAPinError(err)
		}
		out.Data = pin
		return nil
	})
	save.SetTitle("Save Home Assistant Pin")
	remove := usecase.NewInteractor(func(ctx context.Context, in dashboardHAPinInput, out *apiutil.Success[bool]) error {
		dashboard, driver, err := managedPinTarget(ctx, in)
		if err != nil {
			return err
		}
		if err := driver.RemoveDashboardPin(ctx, dashboard.ID); err != nil {
			return dashboardHAPinError(err)
		}
		out.Data = true
		return nil
	})
	remove.SetTitle("Unpin from Home Assistant")

	routes.Method(http.MethodGet, path, nethttp.NewHandler(options))
	routes.Method(http.MethodGet, target, nethttp.NewHandler(read))
	routes.Method(http.MethodPut, target, nethttp.NewHandler(save))
	routes.Method(http.MethodDelete, target, nethttp.NewHandler(remove))
}
