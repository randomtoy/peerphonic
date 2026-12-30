package peerphonic

import (
	"errors"
	"net/http"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func NewDiscoverySettingsHandler(settings *services.DiscoverySettingsService, authenticator ports.Authenticator) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := requirePermission(w, r, authenticator, domain.PermissionSourcesManage)
		if !ok {
			return
		}
		var view services.DiscoverySettings
		var err error
		switch r.Method {
		case http.MethodGet:
			view, err = settings.Settings(r.Context(), actor)
		case http.MethodPut:
			var input services.DiscoverySettingsUpdate
			if !decodeJSONRequest(w, r, 256<<10, &input) {
				return
			}
			view, err = settings.Update(r.Context(), actor, input)
		default:
			w.Header().Set("Allow", "GET, PUT")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		switch {
		case errors.Is(err, services.ErrInvalidSettings):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, ports.ErrDiscoverySettingsConflict):
			http.Error(w, "reload discovery settings before saving", http.StatusConflict)
		case errors.Is(err, ports.ErrForbidden):
			http.Error(w, "operation is not permitted", http.StatusForbidden)
		case err != nil:
			http.Error(w, "manage discovery settings", http.StatusInternalServerError)
		default:
			writeJSON(w, http.StatusOK, view)
		}
	})
}
