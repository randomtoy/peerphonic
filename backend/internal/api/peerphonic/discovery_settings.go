package peerphonic

import (
	"errors"
	"net/http"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func RegisterDiscoverySettings(mux *http.ServeMux, settings *services.DiscoverySettingsService, authenticator ports.Authenticator) {
	const endpoint = "/api/v1/settings/discovery"
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := requirePermission(w, r, authenticator, domain.PermissionSourcesManage)
		if !ok {
			return
		}
		var view any
		var err error
		switch {
		case r.URL.Path == endpoint+"/status":
			view, err = settings.Statuses(r.Context(), actor)
		case r.URL.Path == endpoint+"/check":
			var input struct {
				ConnectionID string `json:"connectionId"`
			}
			if !decodeJSONRequest(w, r, 4<<10, &input) {
				return
			}
			if input.ConnectionID == "" {
				http.Error(w, "connection ID required", http.StatusBadRequest)
				return
			}
			view, err = settings.CheckConnection(r.Context(), actor, input.ConnectionID, true)
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			view, err = settings.Settings(r.Context(), actor)
		case r.Method == http.MethodPut:
			var input services.DiscoverySettingsUpdate
			if !decodeJSONRequest(w, r, 256<<10, &input) {
				return
			}
			view, err = settings.Update(r.Context(), actor, input)
		}
		switch {
		case errors.Is(err, ports.ErrNotFound):
			http.Error(w, "discovery connection not found", http.StatusNotFound)
		case errors.Is(err, services.ErrInvalidSettings):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, ports.ErrDiscoverySettingsConflict):
			http.Error(w, "discovery settings changed, reload and retry", http.StatusConflict)
		case errors.Is(err, ports.ErrForbidden):
			http.Error(w, "operation is not permitted", http.StatusForbidden)
		case err != nil:
			http.Error(w, "manage discovery settings", http.StatusInternalServerError)
		default:
			writeJSON(w, http.StatusOK, view)
		}
	}
	routes := http.NewServeMux()
	registerRuTracker(routes, endpoint, settings, authenticator)
	routes.HandleFunc("GET "+endpoint, handler)
	routes.HandleFunc("PUT "+endpoint, handler)
	routes.HandleFunc("GET "+endpoint+"/status", handler)
	routes.HandleFunc("POST "+endpoint+"/check", handler)
	mux.Handle(endpoint, routes)
	mux.Handle(endpoint+"/", routes)
}
