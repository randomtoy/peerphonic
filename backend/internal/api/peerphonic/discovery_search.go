package peerphonic

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
			if id != "" {
				var input struct {
					Batch uint64 `json:"batch"`
				}
				if !decodeJSONRequest(w, r, 1024, &input) {
					return
				}
				if input.Batch == 0 {
					http.Error(w, "current batch required", http.StatusBadRequest)
					return
				}
				snapshot, err = searches.LoadMore(actor, id, input.Batch)
				break
			}
			var query domain.CollectionSearchQuery
			if !decodeJSONRequest(w, r, 16<<10, &query) {
				return
			}
			snapshot, err = searches.Start(r.Context(), actor, query)
		case http.MethodDelete:
			snapshot, err = searches.Cancel(actor, id)
		default:
			options, parseErr := parseSearchOptions(r.URL.RawQuery)
			if parseErr != nil {
				http.Error(w, "invalid search parameters", http.StatusBadRequest)
				return
			}
			snapshot, err = searches.Poll(actor, id, options)
		}
		switch {
		case errors.Is(err, services.ErrSearchBatchConflict):
			http.Error(w, "no next batch available, refresh the search", http.StatusConflict)
		case errors.Is(err, services.ErrInvalidSearchOptions):
			http.Error(w, "invalid search parameters", http.StatusBadRequest)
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
	routes.HandleFunc("POST "+endpoint+"/{searchId}/more", handler)
	routes.HandleFunc("POST "+endpoint+"/{searchId}/metadata", discoveryMetadataHandler(searches, authenticator, false))
	routes.HandleFunc("POST "+endpoint+"/{searchId}/preview", discoveryMetadataHandler(searches, authenticator, true))
	routes.HandleFunc("POST "+endpoint+"/{searchId}/confirm", discoverySelectionHandler(searches, authenticator, false))
	routes.HandleFunc("POST "+endpoint+"/{searchId}/import", discoverySelectionHandler(searches, authenticator, true))
	routes.HandleFunc("GET "+endpoint+"/{searchId}", handler)
	routes.HandleFunc("DELETE "+endpoint+"/{searchId}", handler)
	mux.Handle(endpoint, routes)
	mux.Handle(endpoint+"/", routes)
}

func parseSearchOptions(raw string) (services.SearchOptions, error) {
	o := services.SearchOptions{Limit: 50}
	params, err := url.ParseQuery(raw)
	if err != nil {
		return o, services.ErrInvalidSearchOptions
	}
	var f services.SearchFilters
	for key, values := range params {
		if key != "format" && len(values) != 1 {
			return o, services.ErrInvalidSearchOptions
		}
		value := strings.TrimSpace(values[0])
		if value == "" {
			return o, services.ErrInvalidSearchOptions
		}
		switch key {
		case "anchorId":
			o.AnchorID = value
		case "limit":
			o.Limit, err = strconv.Atoi(value)
		case "offset":
			o.Offset, err = strconv.Atoi(value)
		case "sort":
			o.Sort = value
		case "order":
			o.Order = value
		default:
			o.Filters = &f
			switch key {
			case "defaults":
				if value != "false" {
					return o, services.ErrInvalidSearchOptions
				}
			case "contentKind":
				f.ContentKind = domain.ContentKind(value)
			case "collectionKind":
				f.CollectionKind = domain.CollectionKind(value)
			case "connectionId":
				f.ConnectionID = value
			case "indexerId":
				f.IndexerID = value
			case "format":
				f.Formats = values
			case "author":
				f.Author = value
			case "series":
				f.Series = value
			case "minSizeBytes":
				f.MinSizeBytes, err = strconv.ParseInt(value, 10, 64)
			case "maxSizeBytes":
				f.MaxSizeBytes, err = strconv.ParseInt(value, 10, 64)
			case "fromYear":
				f.FromYear, err = strconv.Atoi(value)
			case "toYear":
				f.ToYear, err = strconv.Atoi(value)
			case "minSeeders":
				f.MinSeeders, err = strconv.Atoi(value)
			case "freeleechOnly":
				f.FreeleechOnly, err = strconv.ParseBool(value)
			default:
				return o, services.ErrInvalidSearchOptions
			}
		}
		if err != nil {
			return o, services.ErrInvalidSearchOptions
		}
	}
	return o, nil
}

type discoverySearchResponse struct {
	Batch     uint64                       `json:"batch"`
	Offset    int                          `json:"offset"`
	Defaults  ports.DiscoveryFilters       `json:"defaults"`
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
	OfferID      string     `json:"offerId"`
	Format       string     `json:"format,omitempty"`
	Seeders      *int64     `json:"seeders,omitempty"`
	Freeleech    *bool      `json:"freeleech,omitempty"`
	ConnectionID string     `json:"connectionId"`
	IndexerID    string     `json:"indexerId"`
	IndexerName  string     `json:"indexerName,omitempty"`
	Title        string     `json:"title"`
	SizeBytes    *int64     `json:"sizeBytes,omitempty"`
	PublishedAt  *time.Time `json:"publishedAt,omitempty"`
}

func searchResponse(s services.SearchSnapshot) discoverySearchResponse {
	view := discoverySearchResponse{
		Batch: s.Batch, Offset: s.Offset, Defaults: s.Defaults, SearchID: s.ID, Scope: s.Scope, State: s.State, ExpiresAt: s.ExpiresAt,
		Sources: s.Sources, Total: s.Total, Results: make([]collectionResponse, len(s.Results)),
	}
	for i, item := range s.Results {
		row := collectionResponse{
			ID: item.ID, Title: item.Title, ContentKind: item.ContentKind, CollectionKind: item.CollectionKind,
			Artist: item.Artist, Album: item.Album, Author: item.Author, Series: item.Series, Year: item.Year,
			Offers: make([]offerResponse, len(item.Offers)),
		}
		for j, offer := range item.Offers {
			stats := s.Stats[offer.Ref]
			row.Offers[j] = offerResponse{
				OfferID: offer.ID, Format: stats.Format, Seeders: stats.Seeders, Freeleech: stats.Freeleech,
				ConnectionID: offer.Ref.ConnectionID, IndexerID: offer.Ref.IndexerID, IndexerName: offer.IndexerName,
				Title: offer.Title, SizeBytes: offer.SizeBytes, PublishedAt: offer.PublishedAt,
			}
		}
		view.Results[i] = row
	}
	return view
}
