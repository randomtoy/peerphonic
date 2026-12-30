package peerphonic

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestDiscoveryRequiresSourceManagement(t *testing.T) {
	auth := userAuthenticatorStub{user: domain.User{Username: "viewer", Permissions: []domain.Permission{domain.PermissionDashboardAccess}}}
	mux := http.NewServeMux()
	RegisterDiscoverySearches(mux, nil, auth)
	RegisterDiscoverySettings(mux, nil, auth)
	mux.Handle("/", NewHandlerWithAuthenticator(nil, &sourceImporterStub{}, &uriImporterStub{}, &sourceManagerStub{}, nil, nil, auth, nil, nil, nil, nil))
	const settings = "/api/v1/settings/discovery"
	const tracker = settings + "/managed-jackett/rutracker"
	const searches = "/api/v1/discovery/searches"
	const search = searches + "/unknown"
	for _, route := range []struct{ method, path string }{
		{"GET", settings}, {"PUT", settings}, {"GET", settings + "/status"}, {"POST", settings + "/check"},
		{"GET", tracker}, {"POST", tracker + "/setup"}, {"PUT", tracker},
		{"POST", searches}, {"GET", search}, {"DELETE", search}, {"POST", search + "/more"},
		{"GET", "/api/v1/imports"}, {"POST", "/api/v1/imports/job/retry"}, {"GET", "/api/v1/torrents"}, {"POST", "/api/v1/torrents"}, {"POST", "/api/v1/torrents/magnet"},
		{"POST", search + "/metadata"}, {"POST", search + "/preview"}, {"POST", search + "/confirm"}, {"POST", search + "/import"},
	} {
		for _, authenticated := range []bool{false, true} {
			req := httptest.NewRequest(route.method, route.path, nil)
			want := http.StatusUnauthorized
			if authenticated {
				req.SetBasicAuth("viewer", "password")
				want = http.StatusForbidden
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s %s: got %d, want %d with no-store", route.method, route.path, rec.Code, want)
			}
		}
	}
}

func TestRuTrackerSetupOnlyTargetsEnabledSidecar(t *testing.T) {
	mux := http.NewServeMux()
	settings := services.NewDiscoverySettingsService(nil, nil, nil, nil)
	RegisterDiscoverySettings(mux, settings, userAuthenticatorStub{user: domain.User{Username: "admin", Role: domain.UserRoleAdmin}})
	const tracker = "/api/v1/settings/discovery/managed-jackett/rutracker"
	for _, test := range []struct {
		method, path, contentType, body string
		status                          int
	}{
		{"GET", tracker, "", "", 404},
		{"POST", tracker + "/setup", "application/json", "{}", 404},
		{"PUT", tracker, "application/json", "{}", 404},
		{"POST", tracker + "/setup", "text/plain", "{}", 415},
		{"POST", tracker + "/setup", "application/json", "null", 400},
		{"POST", tracker + "/setup", "application/json", "{} {}", 400},
		{"POST", "/api/v1/settings/discovery/external/rutracker/setup", "application/json", "{}", 404},
	} {
		req := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		req.Header.Set("Content-Type", test.contentType)
		req.SetBasicAuth("admin", "pass")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != test.status {
			t.Errorf("%s %s: %d want %d", test.method, test.path, w.Code, test.status)
		}
	}
}
