package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/access"
	"github.com/grmrgecko/karakuri/pkg/apiutil"
	"github.com/grmrgecko/karakuri/pkg/connops"
	"github.com/grmrgecko/karakuri/pkg/dashscope"
	db "github.com/grmrgecko/karakuri/pkg/database"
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
	AllowOperate bool   `json:"allow_operate" description:"Let people operate the dashboard's controls from the pin."`
}

// dashboardHAPin is a sidebar entry as the Share page edits it.
type dashboardHAPin struct {
	homeassistant.DashboardPin
	AllowOperate bool `json:"allow_operate" description:"Whether people may operate the dashboard's controls from the pin."`
}

type dashboardHATarget struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type dashboardHAOptions struct {
	Connections []dashboardHATarget `json:"connections"`
	PinError    string              `json:"pin_error,omitempty"`
	PinWarning  string              `json:"pin_warning,omitempty"`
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
func managedPinTarget(ctx context.Context, in dashboardHAPinInput) (*models.Dashboard, *models.Connection, *homeassistant.Driver, error) {
	dashboard, err := managedPinDashboard(ctx, in.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	connection, err := access.Connection(ctx, callerID(ctx), in.ConnectionID, access.Admin)
	if err != nil {
		return nil, nil, nil, err
	}
	if connection.Kind != homeassistant.Kind || !connection.Enabled {
		return nil, nil, nil, apperrors.ErrValidation.WithMessage("choose an enabled Home Assistant connection")
	}
	driver, err := connops.HADriver(connection.ID.String())
	return dashboard, connection, driver, err
}

// pinKeyFor returns the pin key a pinned address carries for the dashboard,
// or nil when it carries none, such as a pin made before pins had keys.
func pinKeyFor(dashboardID uuid.UUID, address string) *models.APIKey {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil
	}
	token := parsed.Query().Get("token")
	if token == "" {
		return nil
	}
	key, err := models.FindAPIKeyByToken(token)
	if err != nil || !key.IsPinKey() || *key.DashboardID != dashboardID {
		return nil
	}
	return key
}

// pinKeyAllowed checks that the caller's own access can back a pin key: a
// key carries its owner's view, and the manage permission does not count.
func pinKeyAllowed(dashboard *models.Dashboard, userID uuid.UUID, operate bool) error {
	groups, err := models.GetUserGroupIDs(userID)
	if err != nil {
		return apperrors.ErrInternal.WithError(err)
	}
	canView, err := models.CanAccessDashboard(dashboard.ID, userID, groups, models.DashboardAccessRead)
	if err != nil {
		return apperrors.ErrInternal.WithError(err)
	}
	if !canView {
		return apperrors.ErrValidation.WithMessage("a pin opens the dashboard with your own access, and the manage permission does not count; ask its owner to share it with you")
	}
	if operate && !dashscope.CanOperate(dashboard, userID) {
		return apperrors.ErrValidation.WithMessage("you may not operate this dashboard, so its pin cannot either")
	}
	return nil
}

// savePinWithKey saves the pin with a key the caller owns. It reuses the
// pin's current key when the caller owns it, and otherwise creates one and
// deletes the key it replaces once Home Assistant holds the new address.
func savePinWithKey(ctx context.Context, driver *homeassistant.Driver, dashboard *models.Dashboard,
	connection *models.Connection, base string, pin homeassistant.DashboardPin, operate bool) error {
	callerUser := callerID(ctx)

	// Find the pin's current key.
	var previous *models.APIKey
	current, err := driver.GetDashboardPin(ctx, dashboard.ID)
	if err != nil {
		return dashboardHAPinError(err)
	}
	if current != nil {
		previous = pinKeyFor(dashboard.ID, current.URL)
	}

	// Reuse the caller's key or create one.
	key, raw := previous, ""
	if key != nil && key.UserID == callerUser {
		raw, err = key.Raw()
	}
	created := raw == ""
	if created {
		dashboardID := dashboard.ID
		key = &models.APIKey{UserID: callerUser, Name: "Home Assistant pin: " + connection.Name,
			DashboardID: &dashboardID, Embed: true, Operate: operate}
		if raw, err = key.Generate(); err != nil {
			return apperrors.ErrInternal.WithError(err)
		}
		if err := db.DB.Create(key).Error; err != nil {
			return apperrors.ErrInternal.WithError(err)
		}
	}

	// Point Home Assistant at the keyed address.
	embedURL := base + "?" + url.Values{"token": {raw}}.Encode()
	if err := driver.SaveDashboardPin(ctx, dashboard.ID, embedURL, pin); err != nil {
		if created {
			db.DB.Delete(&models.APIKey{}, key.ID)
		}
		return dashboardHAPinError(err)
	}

	// Settle the key's operation and retire the key it replaced.
	if !created && key.Operate != operate {
		if err := db.DB.Model(key).Update("operate", operate).Error; err != nil {
			return apperrors.ErrInternal.WithError(err)
		}
	}
	if created && previous != nil {
		if err := db.DB.Delete(&models.APIKey{}, previous.ID).Error; err != nil {
			return apperrors.ErrInternal.WithError(err)
		}
	}
	return nil
}

// dashboardHAEmbedURL builds an embed address from trusted server configuration.
func dashboardHAEmbedURL(id uuid.UUID) (string, string) {
	base, pinError := haPinBaseURL()
	if pinError != "" {
		return "", pinError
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
		out.Data.PinWarning = haPinMixedContent()
		return nil
	})
	options.SetTitle("List Home Assistant Pin Targets")
	read := usecase.NewInteractor(func(ctx context.Context, in dashboardHAPinInput, out *apiutil.Success[*dashboardHAPin]) error {
		dashboard, _, driver, err := managedPinTarget(ctx, in)
		if err != nil {
			return err
		}
		pin, err := driver.GetDashboardPin(ctx, dashboard.ID)
		if err != nil || pin == nil {
			return dashboardHAPinError(err)
		}
		key := pinKeyFor(dashboard.ID, pin.URL)
		out.Data = &dashboardHAPin{DashboardPin: *pin, AllowOperate: key != nil && key.Operate}
		return nil
	})
	read.SetTitle("Read Home Assistant Pin")
	save := usecase.NewInteractor(func(ctx context.Context, in dashboardHAPinSaveInput, out *apiutil.Success[dashboardHAPin]) error {
		dashboard, connection, driver, err := managedPinTarget(ctx, dashboardHAPinInput{ID: in.ID, ConnectionID: in.ConnectionID})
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
		if err := pinKeyAllowed(dashboard, callerID(ctx), in.AllowOperate); err != nil {
			return err
		}
		pin := homeassistant.DashboardPin{Title: title, Icon: icon, RequireAdmin: in.RequireAdmin, ShowInSidebar: true}
		if err := savePinWithKey(ctx, driver, dashboard, connection, embedURL, pin, in.AllowOperate); err != nil {
			return err
		}
		out.Data = dashboardHAPin{DashboardPin: pin, AllowOperate: in.AllowOperate}
		return nil
	})
	save.SetTitle("Save Home Assistant Pin")
	remove := usecase.NewInteractor(func(ctx context.Context, in dashboardHAPinInput, out *apiutil.Success[bool]) error {
		dashboard, _, driver, err := managedPinTarget(ctx, in)
		if err != nil {
			return err
		}

		// Delete the key first, so the address stops working even if hiding
		// the entry fails and has to be retried.
		pin, err := driver.GetDashboardPin(ctx, dashboard.ID)
		if err != nil {
			return dashboardHAPinError(err)
		}
		if pin != nil {
			if key := pinKeyFor(dashboard.ID, pin.URL); key != nil {
				if err := db.DB.Delete(&models.APIKey{}, key.ID).Error; err != nil {
					return apperrors.ErrInternal.WithError(err)
				}
			}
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
