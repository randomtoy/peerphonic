package services

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/adapters/auth"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type probeFunc func(context.Context, ports.DiscoveryConnection, string, bool) ports.DiscoveryStatus

func (f probeFunc) Check(ctx context.Context, c ports.DiscoveryConnection, key string, managed bool) ports.DiscoveryStatus {
	return f(ctx, c, key, managed)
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
