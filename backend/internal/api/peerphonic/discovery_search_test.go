package peerphonic

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestDiscoverySearchRejectsInvalidOptions(t *testing.T) {
	sessions := services.NewSearchSessions(t.Context(), nil, nil, nil, services.DiscoveryImporters{})
	t.Cleanup(sessions.Close)
	mux := http.NewServeMux()
	RegisterDiscoverySearches(mux, sessions, userAuthenticatorStub{user: domain.User{Username: "admin", Role: domain.UserRoleAdmin}})
	for _, query := range []string{
		"sort=peers", "order=ascending", "sort=size&sort=year", "format=flac&format=", "contentKind=all",
		"collectionKind=music", "maxSizeBytes=1&minSizeBytes=2", "fromYear=2000&toYear=1999",
		"minSeeders=-1", "minSizeBytes=9223372036854775808", "freeleechOnly=maybe", "indexerId=7",
		"connectionId=home", "offset=abc", "scope=music", "typo=flac",
	} {
		t.Run(query, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/v1/discovery/searches/missing?"+query, nil)
			req.SetBasicAuth("admin", "password")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("got HTTP %d", rec.Code)
			}
		})
	}
}

func TestDiscoverySelectionRequiresSourceManagement(t *testing.T) {
	mux := http.NewServeMux()
	RegisterDiscoverySearches(mux, nil, userAuthenticatorStub{user: domain.User{Username: "viewer"}})
	for _, action := range []string{"confirm", "import"} {
		for _, authenticated := range []bool{false, true} {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/searches/unknown/"+action, nil)
			want := http.StatusUnauthorized
			if authenticated {
				req.SetBasicAuth("viewer", "password")
				want = http.StatusForbidden
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("got %d, want %d with no-store", rec.Code, want)
			}
		}
	}
}
