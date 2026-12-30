package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/adapters/auth"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestDiscoveryConnectionsFollowSavedSettings(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	codec, err := auth.NewCredentialCodec(filepath.Join(t.TempDir(), "auth.key"))
	if err != nil {
		t.Fatal(err)
	}
	s := NewDiscoverySettingsService(db, codec, nil, nil)
	actor := domain.User{Permissions: []domain.Permission{domain.PermissionSourcesManage}}
	if _, _, err := s.ResolveConnection(ctx, actor, ManagedJackettID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("managed Jackett should be disabled")
	}
	key := "external-key"
	input := DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{{
		DiscoveryConnection: ports.DiscoveryConnection{Name: "Music", Provider: "prowlarr", URL: "https://host/1/api", TimeoutSeconds: 10},
		APIKey:              &key,
	}}}
	saved, err := s.Update(ctx, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	id := saved.Connections[0].ID
	if id == "" || saved.JackettEnabled {
		t.Fatal("unexpected external connection")
	}
	check := func(wantName, wantKey string) {
		t.Helper()
		c, got, err := s.ResolveConnection(ctx, actor, id)
		if err != nil || c.Name != wantName || got != wantKey {
			t.Fatalf("resolve current connection: %v", err)
		}
	}
	check("Music", key)
	if _, _, err := s.ResolveConnection(ctx, domain.User{}, id); !errors.Is(err, ports.ErrForbidden) {
		t.Fatal("unprivileged key access")
	}
	input.Version = saved.Version
	c := &input.Connections[0]
	c.ID, c.APIKey, c.Name = id, nil, "Renamed"
	saved, err = s.Update(ctx, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	check("Renamed", key)
	input.Version = saved.Version
	c.URL = "https://other-host/2/api"
	if _, err := s.Update(ctx, actor, input); !errors.Is(err, ErrInvalidSettings) {
		t.Fatal("reused a secret at a new destination")
	}
	check("Renamed", key)
	rotated := "rotated-key"
	c.APIKey = &rotated
	saved, err = s.Update(ctx, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	check("Renamed", rotated)
	record, err := db.DiscoverySettings(ctx)
	if err != nil || bytes.Contains(record.EncryptedKeys[id], []byte(rotated)) {
		t.Fatal("key was not protected")
	}
	input.Version, input.Connections = saved.Version, []DiscoveryConnectionUpdate{}
	if _, err := s.Update(ctx, actor, input); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ResolveConnection(ctx, actor, id); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("removed connection is still usable")
	}
	record, err = db.DiscoverySettings(ctx)
	if err != nil || len(record.EncryptedKeys) != 0 {
		t.Fatal("orphaned key")
	}
}

func TestManagedJackettSettingsStaySeparate(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	actor := domain.User{Role: domain.UserRoleAdmin}
	server := &ManagedJackett{URL: "http://internal:9117", TimeoutSeconds: 15, Key: func() (string, error) { return "managed-secret", nil }}
	s := NewDiscoverySettingsService(db, nil, server, nil)
	input := DiscoverySettingsUpdate{Connections: []DiscoveryConnectionUpdate{}, JackettIndexers: []ports.IndexerSelection{{ID: "books", Priority: 1}}}
	view, err := s.Update(ctx, actor, input)
	if err != nil || !view.JackettEnabled {
		t.Fatalf("save indexers: %v", err)
	}
	c, key, err := s.ResolveConnection(ctx, actor, ManagedJackettID)
	if err != nil || c.URL != server.URL || key != "managed-secret" || len(c.Indexers) != 1 {
		t.Fatalf("resolve Jackett: %v", err)
	}
	record, err := db.DiscoverySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]any{record, view})
	if err != nil || strings.Contains(string(data), key) || strings.Contains(string(data), server.URL) {
		t.Fatal("managed secrets or internal address escaped deployment config")
	}
}

func TestInvalidDiscoverySettings(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewDiscoverySettingsService(db, nil, nil, nil)
	actor := domain.User{Role: domain.UserRoleAdmin}
	for _, raw := range []string{"http://user:secret@host", "http://host/?apikey=secret", "http://host/#secret", "file:///tmp", "http://:123", "http://host:99999"} {
		if domain.ValidDiscoveryURL(raw) {
			t.Errorf("accepted URL %q", raw)
		}
	}
	for _, update := range []DiscoverySettingsUpdate{
		{},
		{Connections: []DiscoveryConnectionUpdate{}, Filters: ports.DiscoveryFilters{MinSizeBytes: 10, MaxSizeBytes: 2}},
		{Connections: []DiscoveryConnectionUpdate{}, Filters: ports.DiscoveryFilters{MinSeeders: -1}},
		{Connections: []DiscoveryConnectionUpdate{}, JackettIndexers: []ports.IndexerSelection{{ID: "one"}, {ID: "one"}}},
		{Connections: []DiscoveryConnectionUpdate{}, JackettIndexers: []ports.IndexerSelection{{ID: "one", Categories: []int{-1}}}},
	} {
		if _, err := s.Update(ctx, actor, update); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("invalid update: %v", err)
		}
	}
}
