package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestDiscoverySettingsSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "catalog.db")
	t.Run("sqlite", func(t *testing.T) {
		testDiscoverySettings(t, func() (*sqlite.Catalog, error) { return sqlite.Open(ctx, path) })
	})
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("PEERPHONIC_TEST_POSTGRES_URL")
		if url == "" {
			t.Skip("PEERPHONIC_TEST_POSTGRES_URL is not configured")
		}
		testDiscoverySettings(t, func() (*sqlite.Catalog, error) { return sqlite.OpenPostgres(ctx, url) })
	})
}

func testDiscoverySettings(t *testing.T, open func() (*sqlite.Catalog, error)) {
	ctx := context.Background()
	catalog, err := open()
	if err != nil {
		t.Fatal(err)
	}
	current, err := catalog.DiscoverySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := ports.DiscoverySettingsRecord{
		Version: current.Version,
		Connections: []ports.DiscoveryConnection{{ID: "one", Name: "Music", Provider: "jackett",
			URL: "https://example.test", TimeoutSeconds: 10}},
		EncryptedKeys:   map[string][]byte{"one": {1, 2, 255}},
		JackettIndexers: []ports.IndexerSelection{{ID: "index", Priority: 3, Categories: []int{3000}}},
		Filters:         ports.DiscoveryFilters{Formats: []string{"flac"}, MinSizeBytes: 1 << 35},
	}
	if err := catalog.SaveDiscoverySettings(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveDiscoverySettings(ctx, current); !errors.Is(err, ports.ErrDiscoverySettingsConflict) {
		t.Fatalf("stale write: %v", err)
	}
	if err := catalog.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.DiscoverySettings(ctx)
	next.Version++
	if err != nil || !reflect.DeepEqual(got, next) {
		t.Fatalf("settings after reopen = %+v, %v", got, err)
	}
}
