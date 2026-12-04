package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/connops"
	"github.com/grmrgecko/karakuri/pkg/integrations/notification"
)

// notificationIngress routes a callback to the current provider receiver.
func notificationIngress(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "connectionID"))
	manager := connops.Manager()
	if err != nil || manager == nil {
		http.NotFound(w, r)
		return
	}
	value, _ := manager.Get(id)
	driver, ok := value.(*notification.Driver)
	if !ok {
		http.NotFound(w, r)
		return
	}
	driver.ServeCallback(w, r)
}
