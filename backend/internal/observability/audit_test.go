package observability

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

type auditStoreStub struct{ entries []domain.AuditEntry }

func (s *auditStoreStub) AppendAuditEntry(_ context.Context, entry domain.AuditEntry) error {
	s.entries = append(s.entries, entry)
	return nil
}

func (s *auditStoreStub) AuditEntries(context.Context, int) ([]domain.AuditEntry, error) {
	return s.entries, nil
}

func TestAuditMiddlewarePersistsMutationsWithoutSecrets(t *testing.T) {
	t.Parallel()

	store := &auditStoreStub{}
	middleware := NewAuditMiddleware(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	middleware.now = func() time.Time { return time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC) }
	handler := middleware.Wrap(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusCreated)
	}))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/users?password=secret", nil)
	request.RemoteAddr = "192.0.2.4:9876"
	request.SetBasicAuth("Admin", "secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if len(store.entries) != 1 {
		t.Fatalf("audit entries = %#v", store.entries)
	}
	entry := store.entries[0]
	if entry.Actor != "Admin" || entry.Path != "/api/v1/users" || entry.Status != http.StatusCreated || entry.RemoteAddress != "192.0.2.4" {
		t.Fatalf("audit entry = %#v", entry)
	}
	if response.Header().Get("X-Request-ID") == "" || entry.RequestID != response.Header().Get("X-Request-ID") {
		t.Fatalf("request ID entry = %q, header = %q", entry.RequestID, response.Header().Get("X-Request-ID"))
	}

	read := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	handler.ServeHTTP(httptest.NewRecorder(), read)
	if len(store.entries) != 1 {
		t.Fatalf("read request was audited: %#v", store.entries)
	}
}

func TestDiscoveryDiagnosticsUseRouteTemplatesOnly(t *testing.T) {
	t.Parallel()
	store := &auditStoreStub{}
	var logs bytes.Buffer
	metrics := NewHTTPMetrics()
	audit := NewAuditMiddleware(store, slog.New(slog.NewTextHandler(&logs, nil)))
	mux := http.NewServeMux()
	routes := http.NewServeMux()
	mux.Handle("/api/v1/discovery/", routes)
	accepted := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }
	routes.HandleFunc("POST /api/v1/discovery/searches/{searchId}/import", accepted)
	mux.HandleFunc("POST /api/v1/imports/{id}/retry", accepted)
	mux.HandleFunc("PUT /api/v1/settings/discovery/managed-jackett/rutracker", accepted)
	handler := metrics.Wrap(audit.Wrap(mux))
	for _, tc := range []struct{ method, path, want string }{
		{"POST", "/discovery/searches/private-a/import", "/discovery/searches/{searchId}/import"},
		{"POST", "/discovery/searches/private-b/import", "/discovery/searches/{searchId}/import"},
		{"POST", "/imports/private-job/retry", "/imports/{id}/retry"},
		{"PUT", "/settings/discovery/managed-jackett/rutracker", "/settings/discovery/managed-jackett/rutracker"},
		{"POST", "/discovery/private-unknown", "/discovery/..."},
	} {
		req := httptest.NewRequest(tc.method, "/api/v1"+tc.path+"?apikey=private-query", strings.NewReader(
			`{"password":"private-password","apiKey":"private-key","text":"private-search","url":"https://private-tracker"}`))
		req.SetBasicAuth("admin", "private-login")
		req.Header.Set("X-Request-ID", "private-header")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		entry := store.entries[len(store.entries)-1]
		if entry.Path != "/api/v1"+tc.want || entry.Actor != "admin" || entry.RequestID != w.Header().Get("X-Request-ID") {
			t.Fatalf("unexpected audit entry: %+v", entry)
		}
	}
	out := httptest.NewRecorder()
	metrics.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/metrics", nil))
	if !strings.Contains(out.Body.String(), `peerphonic_discovery_requests_total{route="/api/v1/discovery/searches/{searchId}/import",method="POST",status="2xx"} 2`) {
		t.Fatal("expected one counter for both imports")
	}
	if strings.Contains(out.Body.String()+logs.String()+fmt.Sprint(store.entries), "private-") {
		t.Fatal("diagnostics exposed client-supplied values")
	}
}
