package services

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/adapters/auth"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/discovery/torznab"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type probeFunc func(context.Context, ports.DiscoveryConnection, string, bool) ports.DiscoveryStatus

func (f probeFunc) Check(ctx context.Context, c ports.DiscoveryConnection, key string, options ports.DiscoveryProbeOptions) ports.DiscoveryStatus {
	return f(ctx, c, key, options.Managed)
}

func newProbeService(t *testing.T, probe probeFunc) *DiscoverySettingsService {
	t.Helper()
	catalog, err := sqlite.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { catalog.Close() })
	codec, err := auth.NewCredentialCodec(filepath.Join(t.TempDir(), "auth.key"))
	if err != nil {
		t.Fatal(err)
	}
	checks := NewDiscoveryChecks(t.Context(), probe)
	t.Cleanup(checks.Close)
	return NewDiscoverySettingsService(catalog, codec, nil, checks)
}

func TestDiscoveryCheckLifetime(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	s := newProbeService(t, func(_ context.Context, c ports.DiscoveryConnection, key string, _ bool) ports.DiscoveryStatus {
		calls.Add(1)
		result := unknownStatus(c.ID)
		result.Server = ports.DiscoveryAvailable
		result.Indexers = []ports.IndexerStatus{{ID: "1", Capabilities: &ports.IndexerCapabilities{Text: true}}}
		return result
	})
	now := time.Now()
	s.checks.now = func() time.Time { return now }
	actor := domain.User{Permissions: []domain.Permission{domain.PermissionSourcesManage}}
	initial, err := s.Statuses(ctx, actor)
	if err != nil || len(initial) != 1 || initial[0].Server != ports.DiscoveryDisabled {
		t.Fatalf("initial status: %+v, %v", initial, err)
	}
	key := "key"
	update := DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{{
		DiscoveryConnection: ports.DiscoveryConnection{Name: "Music", Provider: "prowlarr", URL: "https://host/1/api", TimeoutSeconds: 3}, APIKey: &key,
	}}}
	view, err := s.Update(ctx, actor, update)
	if err != nil {
		t.Fatal(err)
	}
	id := view.Connections[0].ID
	check := func(force bool, want int32) {
		t.Helper()
		status, err := s.CheckConnection(ctx, actor, id, force)
		if err != nil || status.CheckedAt == nil || len(status.Indexers) != 1 || calls.Load() != want {
			t.Fatalf("check: %+v, %v, calls=%d want %d", status, err, calls.Load(), want)
		}
	}
	check(false, 1)
	now = now.Add(6*time.Hour - time.Second)
	check(false, 1)
	now = now.Add(time.Second)
	status, err := s.Statuses(ctx, actor)
	if err != nil || status[1].Server != ports.DiscoveryUnknown || calls.Load() != 1 {
		t.Fatal("viewing expired status must not poll")
	}
	check(false, 2)
	check(true, 3)
	update.Connections[0].ID = id
	update.Connections[0].APIKey = nil
	update.Version = view.Version
	update.Filters.MinSeeders = 3
	view, err = s.Update(ctx, actor, update)
	if err != nil {
		t.Fatal(err)
	}
	check(false, 3)
	update.Version = view.Version
	update.Connections[0].APIKey = &key
	if _, err := s.Update(ctx, actor, update); err != nil {
		t.Fatal(err)
	}
	check(false, 4)
	if _, err := s.CheckConnection(ctx, domain.User{}, id, true); !errors.Is(err, ports.ErrForbidden) {
		t.Fatal("permission check missing")
	}
	if _, err := s.CheckConnection(ctx, actor, "missing", true); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("unexpected connection accepted")
	}
}

func TestSaveChecksInBackgroundAndCancelsSupersededRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	started, canceled := make(chan struct{}), make(chan struct{})
	s := newProbeService(t, func(ctx context.Context, c ports.DiscoveryConnection, key string, _ bool) ports.DiscoveryStatus {
		result := unknownStatus(c.ID)
		if key == "old" {
			close(started)
			<-ctx.Done()
			close(canceled)
			result.Server = ports.DiscoveryUnavailable
		} else {
			result.Server = ports.DiscoveryAvailable
		}
		return result
	})
	actor := domain.User{Role: domain.UserRoleAdmin}
	old, newKey := "old", "new"
	update := DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{{
		DiscoveryConnection: ports.DiscoveryConnection{Name: "Music", Provider: "jackett", URL: "https://host/torznab", TimeoutSeconds: 3}, APIKey: &old,
	}}}
	view, err := s.Update(ctx, actor, update)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("save did not trigger a check")
	}
	id := view.Connections[0].ID
	update.Version = view.Version
	update.Connections[0].ID = id
	update.Connections[0].APIKey = &newKey
	if _, err := s.Update(ctx, actor, update); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("old check still running")
	}
	if got, err := s.CheckConnection(ctx, actor, id, false); err != nil || got.Server != ports.DiscoveryAvailable {
		t.Fatalf("obsolete check replaced fresh status: %+v %v", got, err)
	}
}

func TestSearchFeedbackDoesNotOverwriteNewerChecks(t *testing.T) {
	s := newProbeService(t, func(_ context.Context, c ports.DiscoveryConnection, _ string, _ bool) ports.DiscoveryStatus {
		status := unknownStatus(c.ID)
		status.Server = ports.DiscoveryAvailable
		status.Indexers = []ports.IndexerStatus{{ID: "one", Tracker: ports.DiscoveryUnknown}, {ID: "two", Tracker: ports.DiscoveryUnknown}}
		return status
	})
	actor := domain.User{Role: domain.UserRoleAdmin}
	s.managed = &ManagedJackett{Key: func() (string, error) { return "key", nil }}
	ctx := t.Context()
	first, err := s.CheckConnection(ctx, actor, ManagedJackettID, true)
	if err != nil {
		t.Fatal(err)
	}
	s.checks.ObserveSearch(first, "one", ports.DiscoveryRateLimited)
	got, err := s.CheckConnection(ctx, actor, ManagedJackettID, false)
	if err != nil || got.Indexers[0].Tracker != ports.DiscoveryRateLimited || got.Indexers[1].Tracker != ports.DiscoveryUnknown ||
		first.Indexers[0].Tracker != ports.DiscoveryUnknown {
		t.Fatalf("reported status: %+v, %v", got, err)
	}
	if _, err := s.CheckConnection(ctx, actor, ManagedJackettID, true); err != nil {
		t.Fatal(err)
	}
	s.checks.ObserveSearch(first, "one", ports.DiscoveryDenied)
	got, err = s.CheckConnection(ctx, actor, ManagedJackettID, false)
	if err != nil || got.Authorization != ports.DiscoveryUnknown || got.Indexers[0].Tracker != ports.DiscoveryUnknown {
		t.Fatal("obsolete response affected new status")
	}
}

func TestDisabledDiscoveryConnectionRetainsKeyWithoutNetworkAccess(t *testing.T) {
	ctx := t.Context()
	actor := domain.User{Permissions: []domain.Permission{domain.PermissionSourcesManage}}
	key := "secret"
	var calls atomic.Int32
	s := newProbeService(t, func(_ context.Context, c ports.DiscoveryConnection, got string, _ bool) ports.DiscoveryStatus {
		calls.Add(1)
		if got != key {
			t.Error("stored key was not reused")
		}
		status := unknownStatus(c.ID)
		status.Server = ports.DiscoveryAvailable
		return status
	})
	connection := ports.DiscoveryConnection{Name: "Music", Provider: "jackett", URL: "https://host/api", TimeoutSeconds: 5}
	var version int64
	for _, disabled := range []bool{false, true, false} {
		connection.Disabled = disabled
		input := DiscoveryConnectionUpdate{DiscoveryConnection: connection}
		if connection.ID == "" {
			input.APIKey = &key
		}
		saved, err := s.Update(ctx, actor, DiscoverySettingsUpdate{Version: version, Connections: []DiscoveryConnectionUpdate{input}})
		if err != nil {
			t.Fatal(err)
		}
		version, connection = saved.Version, saved.Connections[0]
		settings, err := s.Settings(ctx, actor)
		if err != nil || settings.Connections[0].Disabled != disabled {
			t.Fatalf("read settings: %+v, %v", settings, err)
		}
		if !disabled {
			status, err := s.CheckConnection(ctx, actor, connection.ID, false)
			if err != nil || status.Server != ports.DiscoveryAvailable || len(initialSources(settings)) != 1 {
				t.Fatalf("enabled: %+v, %v", status, err)
			}
			continue
		}
		statuses, err := s.Statuses(ctx, actor)
		if err != nil || statuses[1].Server != ports.DiscoveryDisabled || len(initialSources(settings)) != 0 {
			t.Fatalf("disabled: %+v, %v", statuses, err)
		}
		if _, err := s.CheckConnection(ctx, actor, connection.ID, true); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("disabled check: %v", err)
		}
		if _, _, err := s.ResolveConnection(ctx, actor, connection.ID); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("disabled resolve: %v", err)
		}
	}
	s.checks.Close()
	if calls.Load() != 2 {
		t.Fatalf("got %d probes, want two", calls.Load())
	}
}

func TestPartialCapabilityFailureRetriesOnlyFailedIndexer(t *testing.T) {
	var healthy, flaky atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1/api":
			healthy.Add(1)
		case "/2/api":
			if flaky.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		default:
			t.Error("unexpected indexer")
		}
		io.WriteString(w, `<caps><searching><search available="yes" supportedParams="q"/></searching></caps>`)
	}))
	defer server.Close()
	s := newProbeService(t, nil)
	s.checks.probe = torznab.New()
	start := time.Now()
	now := start
	s.checks.now = func() time.Time { return now }
	actor := domain.User{Role: domain.UserRoleAdmin}
	key := "secret"
	view, err := s.Update(t.Context(), actor, DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{{
		DiscoveryConnection: ports.DiscoveryConnection{Name: "Library", Provider: "prowlarr", URL: server.URL + "/1/api", TimeoutSeconds: 3, Indexers: []ports.IndexerSelection{{ID: "1"}, {ID: "2"}}}, APIKey: &key,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want ports.DiscoveryState, good, bad int32) {
		t.Helper()
		status, err := s.CheckConnection(t.Context(), actor, view.Connections[0].ID, false)
		if err != nil || len(status.Indexers) != 2 || status.Indexers[0].State != ports.DiscoveryAvailable ||
			status.Indexers[1].State != want || healthy.Load() != good || flaky.Load() != bad {
			t.Fatalf("status %+v, %v, requests %d/%d", status, err, healthy.Load(), flaky.Load())
		}
	}
	check(ports.DiscoveryUnavailable, 1, 1)
	now = start.Add(29 * time.Second)
	check(ports.DiscoveryUnavailable, 1, 1)
	now = start.Add(30 * time.Second)
	check(ports.DiscoveryAvailable, 1, 2)
	now = start.Add(6 * time.Hour)
	check(ports.DiscoveryAvailable, 2, 3)
}

func TestSearchPublishesResultsWhileSiblingCapabilitiesArePending(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		name := "selected"
		if automatic {
			name = "discovered"
		}
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			slow := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("t") {
				case "indexers":
					io.WriteString(w, `<indexers><indexer configured="true" id="slow"/><indexer configured="true" id="fast"/></indexers>`)
				case "caps":
					if strings.Contains(r.URL.Path, "/slow/") {
						close(slow)
						select {
						case <-release:
						case <-r.Context().Done():
							return
						}
					}
					io.WriteString(w, `<caps><searching><search available="yes" supportedParams="q"/></searching><categories><category id="3000"/></categories></caps>`)
				case "search":
					io.WriteString(w, `<rss><channel><item><title>Winter</title><link>https://example.invalid/file</link></item></channel></rss>`)
				default:
					t.Error("unexpected request")
				}
			}))
			t.Cleanup(server.Close)
			client := torznab.New()
			s := newProbeService(t, nil)
			s.checks.probe = client
			actor := domain.User{Username: "manager", Role: domain.UserRoleAdmin}
			key := "secret"
			conn := ports.DiscoveryConnection{Name: "Library", Provider: "jackett", URL: server.URL + "/api/v2.0/indexers/all/results/torznab/api", TimeoutSeconds: 30}
			if !automatic {
				conn.Indexers = []ports.IndexerSelection{{ID: "slow"}, {ID: "fast"}}
			}
			settings, err := s.Update(t.Context(), actor, DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{{DiscoveryConnection: conn, APIKey: &key}}})
			if err != nil {
				t.Fatal(err)
			}
			m := NewSearchSessions(t.Context(), func(actor domain.User, q domain.CollectionSearchQuery) (*CollectionSearch, error) {
				return NewCollectionSearch(s, client.NewSearch(), actor, q)
			}, nil, nil, DiscoveryImporters{})
			t.Cleanup(m.Close)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			select {
			case <-slow:
			case <-ctx.Done():
				t.Fatal("slow probe never started")
			}
			start, err := m.Start(ctx, actor, domain.CollectionSearchQuery{Text: "winter", Scope: domain.SearchAllCollections})
			if err != nil {
				t.Fatal(err)
			}
			for {
				got, err := m.Poll(actor, start.ID, SearchOptions{Limit: 10})
				if err != nil {
					t.Fatal(err)
				}
				if got.State == SearchRunning && got.Total == 1 && len(got.Sources) == 2 && got.Sources[1].State == SearchCompleted {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatalf("fast result blocked: %+v", got.Sources)
				case <-time.After(5 * time.Millisecond):
				}
			}
			close(release)
			status, err := s.CheckConnection(ctx, actor, settings.Connections[0].ID, false)
			if err != nil || len(status.Indexers) != 2 || status.Indexers[1].Tracker != ports.DiscoveryAvailable {
				t.Fatalf("lost early search feedback: %+v %v", status, err)
			}
		})
	}
}
