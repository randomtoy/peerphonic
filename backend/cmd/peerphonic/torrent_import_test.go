package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/config"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// Other packages run in parallel against the same PostgreSQL test database.
// Give this installation a private search path, including across restarts.
func torrentPostgresURL(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("PEERPHONIC_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("PEERPHONIC_TEST_POSTGRES_URL is not configured")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("expected a PostgreSQL test URL")
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	schema := "torrent_" + strings.ToLower(rand.Text())
	if _, err := db.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestRootDiscsRetainCatalogReferences(t *testing.T) {
	info, err := bencode.Marshal(metainfo.Info{
		Name: "Example - Winter", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{
			{Length: 10, Path: []string{"CD 1", "01 First.flac"}},
			{Length: 20, Path: []string{"CD 2", "01 Second.flac"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	mi := metainfo.MetaInfo{InfoBytes: info}
	if err := mi.Write(&data); err != nil {
		t.Fatal(err)
	}
	provider := torrent.New()
	parsed, err := provider.ReadCatalog(&data)
	if err != nil || len(parsed.Tracks) != 2 {
		t.Fatalf("read catalog: %v", err)
	}
	old := parsed.Tracks[0]
	old.Track.Album, old.Track.DiscNumber = "CD 1", 0
	old.Track.AlbumID = domain.CanonicalAlbumID("Example", "CD 1")
	old.Track.ID, old.PreviousTrackID = domain.CanonicalTrackID(old.Track), ""
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			var c *sqlite.Catalog
			var err error
			if driver == "postgres" {
				c, err = sqlite.OpenPostgres(ctx, torrentPostgresURL(t))
			} else {
				c, err = sqlite.Open(ctx, ":memory:")
			}
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.SaveTrackSource(ctx, old); err != nil {
				t.Fatal(err)
			}
			if err := c.SavePlaylist(ctx, domain.Playlist{ID: "mix", Name: "Mix", Tracks: []domain.Track{old.Track}}); err != nil {
				t.Fatal(err)
			}
			if err := c.SetTrackPinned(ctx, old.Track.ID, true); err != nil {
				t.Fatal(err)
			}
			if err := c.UpdateMediaAnnotations(ctx, []ports.MediaAnnotationUpdate{{Owner: "user", Media: domain.MediaRef{Type: "song", ID: old.Track.ID}, PlayCountDelta: 2}}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := c.ReplaceProviderTracks(ctx, torrent.Name, parsed.Tracks, nil); err != nil {
					t.Fatal(err)
				}
			}
			tracks, err := c.TracksByAlbum(ctx, parsed.Tracks[0].Track.AlbumID)
			if err != nil || len(tracks) != 2 || tracks[0].DiscNumber != 1 || tracks[1].DiscNumber != 2 {
				t.Fatalf("discs: %+v %v", tracks, err)
			}
			id := tracks[0].ID
			if track, err := c.Track(ctx, old.Track.ID); err != nil || track.ID != id {
				t.Fatalf("old id: %+v %v", track, err)
			}
			if mix, err := c.Playlist(ctx, "mix"); err != nil || len(mix.Tracks) != 1 || mix.Tracks[0].ID != id {
				t.Fatalf("playlist: %+v %v", mix, err)
			}
			if pinned, err := c.TrackPinned(ctx, id); err != nil || !pinned {
				t.Fatalf("pin: %v %v", pinned, err)
			}
			if a, err := c.MediaAnnotations(ctx, "user"); err != nil || len(a) != 1 || a[0].Media.ID != id || a[0].PlayCount != 2 {
				t.Fatalf("annotations: %+v %v", a, err)
			}
		})
	}
}

func TestManualTorrentImportWithoutIndexer(t *testing.T) {
	info, err := bencode.Marshal(metainfo.Info{Name: "Example - Winter", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{{Length: 10, Path: []string{"01 First.flac"}}}})
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	mi := metainfo.MetaInfo{InfoBytes: info}
	if err := mi.Write(&data); err != nil {
		t.Fatal(err)
	}

	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
			cfg.Database = filepath.Join(t.TempDir(), "catalog.db")
			cfg.TorrentPort, cfg.ScanIntervalSeconds, cfg.Scan = 0, 0, true
			if driver == "postgres" {
				cfg.MetadataDriver, cfg.DatabaseURL = driver, torrentPostgresURL(t)
			}
			t.Run("upload", func(t *testing.T) { checkTorrentImport(t, cfg, data.Bytes()) })
			t.Run("restart", func(t *testing.T) { checkTorrentImport(t, cfg, nil) })
		})
	}
}

func checkTorrentImport(t *testing.T, cfg config.Config, upload []byte) {
	app, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	request := func(method, path string, body io.Reader, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.SetBasicAuth("admin", "admin")
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, rec.Code, want)
		}
		return rec
	}
	if upload != nil {
		request("GET", "/api/v1/settings/discovery", nil, 404)
		request("POST", "/api/v1/discovery/searches", nil, 404)
		request("POST", "/api/v1/torrents", bytes.NewReader(upload), 201)
	}
	var jobs struct{ Imports []domain.SourceImport }
	rec := request("GET", "/api/v1/imports", nil, 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &jobs); err != nil || len(jobs.Imports) != 1 || jobs.Imports[0].State != domain.SourceImportStateReady || jobs.Imports[0].Tracks != 1 {
		t.Fatalf("unexpected import status: %s", rec.Body)
	}
}
