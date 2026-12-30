package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytes"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/config"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

// Other packages run in parallel against the same PostgreSQL test database.
// Give this installation a private search path, including across restarts.
func discoveryPostgresURL(t *testing.T) string {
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
	schema := "discovery_" + strings.ToLower(rand.Text())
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

func TestDiscoveryToOpenSubsonic(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
			cfg.Database = filepath.Join(t.TempDir(), "catalog.db")
			cfg.TorrentPort, cfg.ScanIntervalSeconds, cfg.Scan = 0, 0, true
			if driver == "postgres" {
				cfg.MetadataDriver, cfg.DatabaseURL = driver, discoveryPostgresURL(t)
			}
			testDiscoveryToOpenSubsonic(t, cfg)
		})
	}
}

func testDiscoveryToOpenSubsonic(t *testing.T, cfg config.Config) {
	info, err := bencode.Marshal(metainfo.Info{
		Name: "Группа Пример", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{
			{Length: 10, Path: []string{"Альбомы", "2001 Первый", "CD 2", "01 Конец.flac"}},
			{Length: 20, Path: []string{"Альбомы", "2001 Первый", "CD 1", "01 Начало.flac"}},
			{Length: 30, Path: []string{"Альбомы", "2003 Второй", "01 Ветер.flac"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/api/v2.0/indexers/fixture/results/torznab/api"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.Method != "GET":
			t.Error("attempted to modify an external indexer")
		case r.URL.Path == "/dl/fixture/" && q.Get("jackett_apikey") == "fixture-key" && q.Get("path") == "private-id":
			meta := metainfo.MetaInfo{InfoBytes: info}
			if err := meta.Write(w); err != nil {
				t.Error(err)
			}
		case r.URL.Path != endpoint || q.Get("apikey") != "fixture-key":
			t.Error("unexpected Torznab request")
		case q.Get("t") == "caps":
			io.WriteString(w, `<caps><searching><search available="yes" supportedParams="q"/></searching>
				<categories><category id="3000"><subcat id="3030"/></category></categories></caps>`)
		case q.Get("t") == "search" && q.Get("q") == "Пример дискография":
			fmt.Fprintf(w, `<rss><channel><item><title>Пример дискография</title>
				<enclosure url="http://%s/dl/fixture/?jackett_apikey=fixture-key&amp;path=private-id&amp;file=test" type="application/x-bittorrent"/>
				<category>3000</category></item></channel></rss>`, r.Host)
		default:
			t.Error("unexpected query")
		}
	}))
	defer upstream.Close()

	start := func() *application {
		t.Helper()
		app, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := start()
	defer func() { app.Close() }()
	request := func(method, path, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetBasicAuth(cfg.Username, cfg.Password)
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), "fixture-key") || strings.Contains(rec.Body.String(), "private-id") {
			t.Fatalf("%s %s: unexpected response (HTTP %d)", method, path, rec.Code)
		}
		if out != nil {
			var err error
			if strings.Contains(rec.Header().Get("Content-Type"), "xml") {
				err = xml.Unmarshal(rec.Body.Bytes(), out)
			} else {
				err = json.Unmarshal(rec.Body.Bytes(), out)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	const settings = "/api/v1/settings/discovery"
	request("PUT", settings, `{"version":0,"connections":[{"provider":"jackett","name":"Fixture","url":"`+upstream.URL+endpoint+`","timeoutSeconds":5,"apiKey":"fixture-key"}]}`, 200, nil)
	const searches = "/api/v1/discovery/searches"
	var view struct {
		SearchID, State string
		Results         []struct {
			ID, CollectionKind string
			Offers             []struct{ OfferID string }
		}
	}
	request("POST", searches, `{"scope":"music","artist":"Пример","discography":true}`, 202, &view)
	path := searches + "/" + view.SearchID
	for deadline := time.Now().Add(5 * time.Second); view.State == "running" && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		request("GET", path, "", 200, &view)
	}
	if view.State != "completed" || len(view.Results) != 1 || view.Results[0].CollectionKind != "discography" || len(view.Results[0].Offers) != 1 {
		t.Fatalf("unexpected discography search: %+v", view)
	}
	item := view.Results[0]
	ids := fmt.Sprintf(`"resultId":%q,"offerId":%q`, item.ID, item.Offers[0].OfferID)
	var preview services.MetadataReceipt
	request("POST", path+"/preview", "{"+ids+"}", 200, &preview)
	if preview.Preview == nil || preview.Preview.Tracks != 3 || len(preview.Preview.Albums) != 2 || preview.PreviewID == "" {
		t.Fatal("incomplete discography preview")
	}
	body := fmt.Sprintf(`{%s,"previewId":%q}`, ids, preview.PreviewID)
	request("POST", path+"/confirm", body, 200, nil)
	request("POST", "/api/v1/users", `{"username":"other","password":"other-password","role":"admin"}`, 201, nil)
	// Even a second administrator cannot use another user's live selection.
	for _, step := range []struct{ route, payload string }{
		{"/preview", "{" + ids + "}"}, {"/confirm", body}, {"/import", body},
	} {
		req := httptest.NewRequest("POST", path+step.route, strings.NewReader(step.payload))
		req.SetBasicAuth("other", "other-password")
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("foreign selection %s: HTTP %d", step.route, rec.Code)
		}
	}
	request("POST", path+"/import", body, 201, nil)

	const search = "/rest/search3.view?u=admin&p=admin&f=json&query="
	var found struct {
		Response struct {
			SearchResult3 struct{ Album []struct{ ID string } }
		} `json:"subsonic-response"`
	}
	request("GET", search+url.QueryEscape("Первый"), "", 200, &found)
	if len(found.Response.SearchResult3.Album) != 1 {
		t.Fatal("imported album not found through OpenSubsonic")
	}
	album := "/rest/getAlbum.view?u=admin&p=admin&f=xml&id=" + found.Response.SearchResult3.Album[0].ID
	readAlbum := func() string {
		t.Helper()
		var result struct {
			Songs []struct {
				ID    string `xml:"id,attr"`
				Disc  int    `xml:"discNumber,attr"`
				Title string `xml:"title,attr"`
			} `xml:"album>song"`
		}
		request("GET", album, "", 200, &result)
		songs := result.Songs
		if len(songs) != 2 || songs[0].Disc != 1 || songs[0].Title != "Начало" || songs[1].Disc != 2 || songs[1].Title != "Конец" || songs[0].ID == "" {
			t.Fatalf("wrong album order: %+v", songs)
		}
		return songs[0].ID
	}
	first := readAlbum()
	request("PUT", settings, `{"version":1,"connections":[]}`, 200, nil)
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	app = start()
	if readAlbum() != first {
		t.Fatal("track ID changed after restart")
	}
	sources, err := app.torrentProvider.ManagedSources(t.Context())
	if err != nil || len(sources) != 1 || sources[0].Attached || sources[0].ContentKind != "music" || sources[0].Tracks != 3 {
		t.Fatalf("unexpected sources after restart: %+v, %v", sources, err)
	}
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
	preview, err := torrent.NewPreviewer(provider).PreviewTorrent(data.Bytes())
	if err != nil || len(preview.Albums) != 1 || len(preview.Albums[0].Discs) != 2 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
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
				c, err = sqlite.OpenPostgres(ctx, discoveryPostgresURL(t))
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
			album := preview.Albums[0]
			tracks, err := c.TracksByAlbum(ctx, domain.CanonicalAlbumID(album.Artist, album.Title))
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
