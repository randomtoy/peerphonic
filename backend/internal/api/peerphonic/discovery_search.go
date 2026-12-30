package peerphonic

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func RegisterDiscoverySearches(mux *http.ServeMux, searches *services.SearchSessions, authenticator ports.Authenticator) {
	const endpoint = "/api/v1/discovery/searches"
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := requirePermission(w, r, authenticator, domain.PermissionSourcesManage)
		if !ok {
			return
		}
		id := r.PathValue("searchId")
		var snapshot services.SearchSnapshot
		var err error
		switch r.Method {
		case http.MethodPost:
			var query domain.CollectionSearchQuery
			if !decodeJSONRequest(w, r, 16<<10, &query) {
				return
			}
			snapshot, err = searches.Start(r.Context(), actor, query)
		case http.MethodDelete:
			snapshot, err = searches.Cancel(actor, id)
		default:
			params := r.URL.Query()
			offset, limit := 0, 50
			if params.Has("offset") {
				offset, err = strconv.Atoi(params.Get("offset"))
			}
			if err == nil && params.Has("limit") {
				limit, err = strconv.Atoi(params.Get("limit"))
			}
			if err != nil || offset < 0 || limit < 1 || limit > 50 {
				http.Error(w, "offset must be nonnegative and limit between 1 and 50", http.StatusBadRequest)
				return
			}
			snapshot, err = searches.Poll(actor, id, services.SearchOptions{Offset: offset, Limit: limit})
		}
		switch {
		case errors.Is(err, domain.ErrInvalidCollectionQuery):
			http.Error(w, "invalid collection search query", http.StatusBadRequest)
		case errors.Is(err, ports.ErrNotFound):
			http.Error(w, "search not found", http.StatusNotFound)
		case errors.Is(err, ports.ErrForbidden):
			http.Error(w, "operation is not permitted", http.StatusForbidden)
		case err != nil:
			http.Error(w, "discovery search failed", http.StatusInternalServerError)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			status := http.StatusOK
			if r.Method == http.MethodPost {
				status = http.StatusAccepted
				w.Header().Set("Location", endpoint+"/"+snapshot.ID)
			}
			if snapshot.State == services.SearchRunning {
				w.Header().Set("Retry-After", "1")
			}
			writeJSON(w, status, searchResponse(snapshot))
		}
	}
	routes := http.NewServeMux()
	routes.HandleFunc("POST "+endpoint, handler)
	routes.HandleFunc("GET "+endpoint+"/{searchId}", handler)
	routes.HandleFunc("DELETE "+endpoint+"/{searchId}", handler)
	mux.Handle(endpoint, routes)
	mux.Handle(endpoint+"/", routes)
}

type discoverySearchResponse struct {
	SearchID  string                       `json:"searchId"`
	Scope     domain.CollectionSearchScope `json:"scope"`
	State     services.SearchState         `json:"state"`
	ExpiresAt time.Time                    `json:"expiresAt"`
	Sources   []services.SearchSource      `json:"sources"`
	Total     int                          `json:"total"`
	Results   []collectionResponse         `json:"results"`
}

type collectionResponse struct {
	ID             string                `json:"id"`
	Title          string                `json:"title"`
	ContentKind    domain.ContentKind    `json:"contentKind"`
	CollectionKind domain.CollectionKind `json:"collectionKind"`
	Artist         string                `json:"artist,omitempty"`
	Album          string                `json:"album,omitempty"`
	Author         string                `json:"author,omitempty"`
	Series         string                `json:"series,omitempty"`
	Year           int                   `json:"year,omitempty"`
	Offers         []offerResponse       `json:"offers"`
}

// Only public display fields cross the API boundary. Retrieval handles and
// indexer cursors stay in the session.
type offerResponse struct {
	ConnectionID string     `json:"connectionId"`
	IndexerID    string     `json:"indexerId"`
	IndexerName  string     `json:"indexerName,omitempty"`
	Title        string     `json:"title"`
	SizeBytes    *int64     `json:"sizeBytes,omitempty"`
	PublishedAt  *time.Time `json:"publishedAt,omitempty"`
}

func searchResponse(s services.SearchSnapshot) discoverySearchResponse {
	view := discoverySearchResponse{
		SearchID: s.ID, Scope: s.Scope, State: s.State, ExpiresAt: s.ExpiresAt,
		Sources: s.Sources, Total: s.Total, Results: make([]collectionResponse, len(s.Results)),
	}
	for i, item := range s.Results {
		row := collectionResponse{
			ID: item.ID, Title: item.Title, ContentKind: item.ContentKind, CollectionKind: item.CollectionKind,
			Artist: item.Artist, Album: item.Album, Author: item.Author, Series: item.Series, Year: item.Year,
			Offers: make([]offerResponse, len(item.Offers)),
		}
		for j, offer := range item.Offers {
			row.Offers[j] = offerResponse{
				ConnectionID: offer.Ref.ConnectionID, IndexerID: offer.Ref.IndexerID, IndexerName: offer.IndexerName,
				Title: offer.Title, SizeBytes: offer.SizeBytes, PublishedAt: offer.PublishedAt,
			}
		}
		view.Results[i] = row
	}
	return view
}
