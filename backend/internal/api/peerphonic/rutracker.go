package peerphonic

import (
	"context"
	"errors"
	"mime"
	"net/http"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func registerRuTracker(routes *http.ServeMux, base string, settings *services.DiscoverySettingsService, auth ports.Authenticator) {
	endpoint := base + "/managed-jackett/rutracker"
	handle := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := requirePermission(w, r, auth, domain.PermissionSourcesManage)
		if !ok {
			return
		}
		if r.URL.RawQuery != "" {
			http.Error(w, "query parameters are not supported", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if media != "application/json" {
				http.Error(w, "application/json required", http.StatusUnsupportedMediaType)
				return
			}
		}
		var result any
		var err error
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			var configured bool
			configured, err = settings.RuTrackerConfigured(r.Context(), actor)
			result = map[string]bool{"configured": configured}
		case http.MethodPost:
			var input *struct{}
			if !decodeJSONRequest(w, r, 1024, &input) {
				return
			}
			if input == nil {
				http.Error(w, "expected an empty object", http.StatusBadRequest)
				return
			}
			result, err = settings.PrepareRuTracker(r.Context(), actor)
		case http.MethodPut:
			var input struct {
				SetupID     string `json:"setupId"`
				Username    string `json:"username"`
				Password    string `json:"password"`
				CaptchaText string `json:"captchaText"`
			}
			if !decodeJSONRequest(w, r, 16<<10, &input) {
				return
			}
			err = settings.ConfigureRuTracker(r.Context(), actor, input.SetupID, input.Username, input.Password, input.CaptchaText)
			result = map[string]bool{"configured": true}
		}
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, result)
		case errors.Is(err, ports.ErrNotFound):
			http.Error(w, "managed Jackett is disabled", http.StatusNotFound)
		case errors.Is(err, ports.ErrForbidden):
			http.Error(w, "operation is not permitted", http.StatusForbidden)
		case errors.Is(err, services.ErrSetupInput):
			http.Error(w, "check username, password and captcha", http.StatusBadRequest)
		case errors.Is(err, services.ErrSetupBusy):
			http.Error(w, "another setup operation is in progress", http.StatusConflict)
		case errors.Is(err, services.ErrSetupExpired):
			http.Error(w, "start a new RuTracker setup", http.StatusConflict)
		case errors.Is(err, services.ErrSetupSaved):
			http.Error(w, "RuTracker was saved, reload discovery settings", http.StatusInternalServerError)
		case errors.Is(err, ports.ErrTrackerChallengeRequired):
			http.Error(w, "RuTracker requires a browser check. Enable FlareSolverr for managed Jackett", http.StatusServiceUnavailable)
		case errors.Is(err, ports.ErrTrackerChallengeFailed):
			http.Error(w, "RuTracker’s browser check failed. Check FlareSolverr health and the Jackett timeout", http.StatusServiceUnavailable)
		case errors.Is(err, ports.ErrTrackerRejected):
			http.Error(w, "RuTracker rejected login, start a new setup", http.StatusUnprocessableEntity)
		case errors.Is(err, ports.ErrSidecarLimited):
			http.Error(w, "Jackett rate limit reached", http.StatusTooManyRequests)
		case errors.Is(err, context.DeadlineExceeded):
			if r.Method == http.MethodPost {
				http.Error(w, "RuTracker login form timed out. Check tracker access and FlareSolverr in Jackett", http.StatusGatewayTimeout)
			} else {
				http.Error(w, "Jackett request timed out", http.StatusGatewayTimeout)
			}
		case errors.Is(err, ports.ErrSidecarDenied):
			http.Error(w, "Jackett administration denied", http.StatusBadGateway)
		case errors.Is(err, ports.ErrSidecarResponse):
			http.Error(w, "unexpected Jackett response", http.StatusBadGateway)
		default:
			http.Error(w, "managed Jackett unavailable", http.StatusBadGateway)
		}
	}
	routes.HandleFunc("GET "+endpoint, handle)
	routes.HandleFunc("POST "+endpoint+"/setup", handle)
	routes.HandleFunc("PUT "+endpoint, handle)
}
