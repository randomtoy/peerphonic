package peerphonic

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestDiscoverySearchRejectsInvalidOptions(t *testing.T) {
	sessions := services.NewSearchSessions(t.Context(), nil, nil, nil)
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
