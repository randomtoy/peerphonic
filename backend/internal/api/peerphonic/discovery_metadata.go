package peerphonic

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func discoveryMetadataHandler(searches *services.SearchSessions, authenticator ports.Authenticator, preview bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := requirePermission(w, r, authenticator, domain.PermissionSourcesManage)
		if !ok {
			return
		}
		type selection struct {
			ResultID string `json:"resultId"`
			OfferID  string `json:"offerId"`
		}
		var input struct {
			selection
			FetchPeers bool `json:"fetchPeers"`
		}
		var body any = &input.selection
		if preview {
			body = &input
		}
		if !decodeJSONRequest(w, r, 1024, body) {
			return
		}
		if r.URL.RawQuery != "" || strings.TrimSpace(input.ResultID) == "" || strings.TrimSpace(input.OfferID) == "" {
			http.Error(w, "resultId and offerId are required", http.StatusBadRequest)
			return
		}
		var receipt services.MetadataReceipt
		var err error
		id := r.PathValue("searchId")
		if preview {
			receipt, err = searches.Preview(r.Context(), actor, id, input.ResultID, input.OfferID, input.FetchPeers)
		} else {
			receipt, err = searches.PrepareMetadata(r.Context(), actor, id, input.ResultID, input.OfferID)
		}
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, receipt)
		case errors.Is(err, ports.ErrNotFound):
			http.Error(w, "search result or offer not found", http.StatusNotFound)
		case errors.Is(err, ports.ErrForbidden):
			http.Error(w, "operation is not permitted", http.StatusForbidden)
		case errors.Is(err, ports.ErrDiscoverySettingsConflict):
			http.Error(w, "discovery settings changed, repeat the search", http.StatusConflict)
		case errors.Is(err, services.ErrPreviewSelection):
			http.Error(w, "preview the selected magnet again before contacting peers", http.StatusConflict)
		case errors.Is(err, ports.ErrUnsafeMetadataPath):
			http.Error(w, "torrent contains an unsafe file path", http.StatusUnprocessableEntity)
		case errors.Is(err, ports.ErrNoAudioFiles):
			http.Error(w, "torrent contains no supported audio files", http.StatusUnprocessableEntity)
		case errors.Is(err, ports.ErrPeersUnavailable):
			http.Error(w, "peers did not provide metadata in time", http.StatusGatewayTimeout)
		case errors.Is(err, ports.ErrMetadataMismatch):
			http.Error(w, "metadata does not match the selected offer", http.StatusConflict)
		case errors.Is(err, ports.ErrUnsafeMetadataLocation):
			http.Error(w, "untrusted metadata address or redirect", http.StatusUnprocessableEntity)
		case errors.Is(err, ports.ErrInvalidMetadata):
			http.Error(w, "invalid torrent metadata", http.StatusUnprocessableEntity)
		case errors.Is(err, ports.ErrMetadataTooLarge):
			http.Error(w, "metadata exceeds the size limit", http.StatusUnprocessableEntity)
		case errors.Is(err, ports.ErrUnsupportedSearch):
			http.Error(w, "metadata retrieval is not supported", http.StatusUnprocessableEntity)
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, ports.SearchError{State: ports.DiscoveryTimeout}):
			http.Error(w, "metadata request timed out", http.StatusGatewayTimeout)
		case errors.Is(err, ports.SearchError{State: ports.DiscoveryRateLimited}):
			http.Error(w, "indexer rate limit reached", http.StatusTooManyRequests)
		case errors.Is(err, ports.SearchError{State: ports.DiscoveryDenied}):
			http.Error(w, "indexer denied the metadata request", http.StatusBadGateway)
		default:
			http.Error(w, "could not retrieve metadata", http.StatusBadGateway)
		}
	}
}
