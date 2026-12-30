package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/config"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestDiscoveryMetadataAPI(t *testing.T) {
	const torrent = "d4:infod5:filesld6:lengthi1e4:pathl9:01 a.flaceed6:lengthi2e4:pathl9:notes.txteee" +
		"4:name14:Artist - Album12:piece lengthi4e6:pieces20:01234567890123456789ee"
	var downloads atomic.Int32
	var changed atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("apikey") != "secret-key" {
			t.Error("missing credential")
			w.WriteHeader(403)
			return
		}
		switch {
		case r.URL.Path == "/7/download":
			downloads.Add(1)
			if q.Get("link") != "private-link" {
				t.Error("wrong download")
			}
			if changed.Load() {
				io.WriteString(w, strings.Replace(torrent, "01 a.flac", "01 b.flac", 1))
			} else {
				io.WriteString(w, torrent)
			}
		case q.Get("t") == "caps":
			io.WriteString(w, `<caps><searching><search available="yes" supportedParams="q"/></searching><categories><category id="3000"/></categories></caps>`)
		case q.Get("t") == "search":
			fmt.Fprintf(w, `<rss><channel>
				<item><title>A</title><link>http://%s/7/download?apikey=secret-key&amp;link=private-link</link></item>
				<item><title>B</title><link>magnet:?xt=urn:btih:abcdef0123456789abcdef0123456789abcdef01</link></item>
				<item><title>C</title><link>http://%s/private?apikey=secret-key</link></item>
			</channel></rss>`, r.Host, r.Host)
		default:
			t.Error("untrusted request")
		}
	}))
	defer upstream.Close()

	cfg := config.Defaults()
	cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
	cfg.Database = filepath.Join(t.TempDir(), "catalog.db")
	cfg.TorrentPort, cfg.Scan = 0, false
	var logs bytes.Buffer
	app, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { app.Close() }()
	request := func(method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetBasicAuth(cfg.Username, cfg.Password)
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: got %d expected %d with no-store", method, path, rec.Code, status)
		}
		for _, secret := range []string{"secret-key", "private-link", "magnet:", "abcdef0123", "a.flac", "piece length", "private-source", "legacy-id"} {
			if strings.Contains(rec.Body.String(), secret) || strings.Contains(logs.String(), secret) {
				t.Fatal("private data in response or logs")
			}
		}
		return rec.Body.String()
	}
	const settings = "/api/v1/settings/discovery"
	request("PUT", settings, `{"version":0,"connections":[{"provider":"prowlarr","name":"Local","url":"`+upstream.URL+`/7/api","timeoutSeconds":2,"apiKey":"secret-key"}]}`, 200)
	const endpoint = "/api/v1/discovery/searches"
	var view struct {
		SearchID, State string
		Results         []struct {
			ID, Title string
			Offers    []struct{ OfferID string }
		}
	}
	if err := json.Unmarshal([]byte(request("POST", endpoint, `{"scope":"all","text":"winter"}`, 202)), &view); err != nil {
		t.Fatal(err)
	}
	path := endpoint + "/" + view.SearchID
	deadline := time.Now().Add(5 * time.Second)
	for view.State == "running" && time.Now().Before(deadline) {
		if err := json.Unmarshal([]byte(request("GET", path+"?sort=title", "", 200)), &view); err != nil {
			t.Fatal(err)
		}
		if view.State == "running" {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if len(view.Results) != 3 || downloads.Load() != 0 {
		t.Fatal("missing results or eager download")
	}
	payload := func(item, offer int) string {
		t.Helper()
		result := view.Results[offer]
		if len(result.Offers) != 1 || result.Offers[0].OfferID == "" {
			t.Fatal("missing offer ID")
		}
		return fmt.Sprintf(`{"resultId":%q,"offerId":%q}`, view.Results[item].ID, result.Offers[0].OfferID)
	}
	confirm := path + "/confirm"
	submit := path + "/import"
	preview := path + "/preview"
	path += "/metadata"
	request("POST", path, `{"resultId":"a","offerId":"b","url":"http://elsewhere.invalid/"}`, 400)
	request("POST", path+"?url=other", payload(0, 0), 400)
	request("POST", path, payload(0, 1), 404)
	request("POST", path, payload(2, 2), 422)
	if downloads.Load() != 0 {
		t.Fatal("downloaded before valid selection")
	}
	var receipt services.MetadataReceipt
	if err := json.Unmarshal([]byte(request("POST", path, payload(0, 0), 200)), &receipt); err != nil || receipt.Kind != "torrent" || receipt.SizeBytes != len(torrent) || receipt.OfferID != view.Results[0].Offers[0].OfferID {
		t.Fatal("wrong torrent receipt")
	}
	request("POST", path, payload(0, 0), 200)
	request("POST", preview, payload(0, 1), 404)
	request("POST", preview, `{"resultId":"a","offerId":"b","magnet":"untrusted"}`, 400)
	if err := json.Unmarshal([]byte(request("POST", preview, payload(0, 0), 200)), &receipt); err != nil ||
		receipt.Preview == nil || receipt.Preview.Tracks != 1 || receipt.Preview.Files != 2 || receipt.Preview.TotalBytes != 3 || receipt.NeedsPeers ||
		receipt.PreviewID == "" || receipt.ContentKind != domain.ContentUnknown || receipt.Preview.PossibleMatches != 0 || receipt.Preview.MatchesUnavailable || len(receipt.Preview.SkippedFiles) != 1 ||
		receipt.Preview.SkippedFiles[0].Path != "notes.txt" {
		t.Fatalf("incorrect preview: %+v, %v", receipt, err)
	}
	if artists, err := app.catalog.Artists(t.Context()); err != nil || len(artists) != 0 {
		t.Fatal("preview changed the library")
	}
	confirmation := func(previewID string) string {
		return strings.TrimSuffix(payload(0, 0), "}") + fmt.Sprintf(`,"previewId":%q,"contentKind":"music"}`, previewID)
	}
	first := confirmation(receipt.PreviewID)
	importBody := func(previewID string) string {
		return strings.TrimSuffix(payload(0, 0), "}") + fmt.Sprintf(`,"previewId":%q}`, previewID)
	}
	request("POST", submit, first, 400)
	request("POST", submit, importBody(receipt.PreviewID), 409)
	request("POST", submit, payload(0, 0), 400)
	request("POST", submit+"?url=other", importBody(receipt.PreviewID), 400)
	request("POST", confirm, payload(0, 0), 400)
	request("POST", confirm+"?url=other", first, 400)
	request("POST", confirm, strings.TrimSuffix(first, "}")+`,"url":"http://elsewhere.invalid/"}`, 400)
	request("POST", confirm, strings.Replace(first, "music", "video", 1), 422)
	request("POST", confirm, strings.Replace(first, `,"contentKind":"music"`, "", 1), 422)
	// The payload stays in memory, but hints must follow current catalog tags.
	track := domain.Track{
		ID: "legacy-id", Artist: "Artist", AlbumArtist: "Artist", ArtistID: domain.CanonicalArtistID("Artist"),
		Album: "Album", AlbumID: domain.CanonicalAlbumID("Artist", "Album"), TrackNumber: 1, Title: "A",
	}
	ref := domain.SourceRef{Provider: "local", Key: "private-source"}
	if err := app.catalog.SaveTrackSource(t.Context(), domain.TrackSource{Track: track, Ref: ref}); err != nil {
		t.Fatal(err)
	}
	receipt = services.MetadataReceipt{}
	if err := json.Unmarshal([]byte(request("POST", preview, payload(0, 0), 200)), &receipt); err != nil ||
		receipt.Preview == nil || receipt.Preview.PossibleMatches != 1 || len(receipt.Preview.Albums) != 1 {
		t.Fatalf("missing match: %+v, %v", receipt, err)
	}
	album := receipt.Preview.Albums[0]
	if album.Title != "Album" || len(album.Discs) != 1 || len(album.Discs[0].Tracks) != 1 ||
		!album.Discs[0].Tracks[0].PossibleMatch || album.Discs[0].Tracks[0].Title != "a" {
		t.Fatalf("wrong preview contents: %+v", album)
	}
	request("POST", confirm, first, 409)
	if downloads.Load() != 1 {
		t.Fatal("invalid confirmation fetched metadata")
	}
	latest := confirmation(receipt.PreviewID)
	var confirmed services.MetadataReceipt
	if err := json.Unmarshal([]byte(request("POST", confirm, latest, 200)), &confirmed); err != nil ||
		!confirmed.Confirmed || confirmed.PreviewID != receipt.PreviewID || confirmed.ContentKind != domain.ContentMusic ||
		confirmed.Preview != nil || confirmed.SizeBytes != len(torrent) || downloads.Load() != 2 {
		t.Fatalf("unexpected confirmation: %+v, %v", confirmed, err)
	}
	changed.Store(true)
	if !strings.Contains(request("POST", confirm, latest, 409), "metadata changed") {
		t.Fatal("changed torrent was not rejected")
	}
	request("POST", confirm, latest, 409)
	receipt = services.MetadataReceipt{}
	if err := json.Unmarshal([]byte(request("POST", preview, payload(0, 0), 200)), &receipt); err != nil ||
		receipt.Preview == nil || receipt.PreviewID == confirmed.PreviewID || receipt.Preview.PossibleMatches != 0 ||
		receipt.Preview.Albums[0].Discs[0].Tracks[0].Title != "b" || downloads.Load() != 4 {
		t.Fatalf("new preview reused old bytes: %+v, %v", receipt, err)
	}
	updated := confirmation(receipt.PreviewID)
	consent := strings.TrimSuffix(payload(1, 1), "}") + `,"fetchPeers":true}`
	request("POST", path, consent, 400)
	request("POST", preview, consent, 409)
	receipt = services.MetadataReceipt{}
	if err := json.Unmarshal([]byte(request("POST", preview, payload(1, 1), 200)), &receipt); err != nil ||
		receipt.Kind != "magnet" || receipt.PreviewID != "" || !receipt.NeedsPeers || receipt.Preview != nil {
		t.Fatalf("missing peer confirmation: %+v, %v", receipt, err)
	}
	if !strings.Contains(request("POST", path, payload(1, 1), 200), `"kind":"magnet"`) {
		t.Fatal("missing magnet indication")
	}
	request("POST", confirm, updated, 409)
	if downloads.Load() != 4 {
		t.Fatal("unexpected repeat download")
	}
	for _, dir := range []string{cfg.TorrentDir, cfg.CacheDir} {
		if err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				t.Error("metadata retrieval wrote media or files")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if sources, err := app.catalog.Sources(t.Context(), track.ID); err != nil || len(sources) != 1 || sources[0] != ref {
		t.Fatal("preview attached or replaced a source")
	}
	if tracks, err := app.catalog.TracksByAlbum(t.Context(), track.AlbumID); err != nil || len(tracks) != 1 || tracks[0].ID != track.ID || tracks[0].Title != "A" {
		t.Fatal("preview changed library tracks")
	}

	// Select the modified file, then change the upstream again. Import must
	// use the reviewed bytes without a third download or a new type choice.
	receipt = services.MetadataReceipt{}
	if err := json.Unmarshal([]byte(request("POST", preview, payload(0, 0), 200)), &receipt); err != nil {
		t.Fatal(err)
	}
	body := importBody(receipt.PreviewID)
	request("POST", confirm, strings.Replace(confirmation(receipt.PreviewID), "music", "audiobook", 1), 200)
	changed.Store(false)
	request("POST", submit, confirmation(receipt.PreviewID), 400)
	request("POST", submit, importBody(confirmed.PreviewID), 409)
	var imported services.MetadataReceipt
	if err := json.Unmarshal([]byte(request("POST", submit, body, 201)), &imported); err != nil ||
		imported.Import == nil || imported.Import.Tracks != 1 || imported.Import.SourceID == "" ||
		imported.Import.State != domain.SourceImportStateReady || imported.ContentKind != domain.ContentAudiobook || downloads.Load() != 6 {
		t.Fatalf("unexpected import: %+v, %v", imported, err)
	}
	var repeated services.MetadataReceipt
	if err := json.Unmarshal([]byte(request("POST", submit, body, 201)), &repeated); err != nil ||
		repeated.Import == nil || *repeated.Import != *imported.Import || downloads.Load() != 6 {
		t.Fatalf("repeated import: %+v, %v", repeated, err)
	}
	stored, err := os.ReadFile(filepath.Join(cfg.TorrentDir, imported.Import.SourceID+".torrent"))
	if err != nil || string(stored) != strings.Replace(torrent, "01 a.flac", "01 b.flac", 1) {
		t.Fatal("stored metadata differs from confirmed preview")
	}
	if tracks, err := app.catalog.TracksByAlbum(t.Context(), track.AlbumID); err != nil || len(tracks) != 1 || tracks[0].Title != "b" {
		t.Fatalf("import did not scan reviewed files: %+v %v", tracks, err)
	}
	if sources, err := app.torrentProvider.ManagedSources(t.Context()); err != nil || len(sources) != 1 || sources[0].ContentKind != domain.ContentAudiobook || sources[0].Attached {
		t.Fatalf("source classification or unexpected download: %+v %v", sources, err)
	}
	request("PUT", settings, `{"version":1,"connections":[]}`, 200)
	request("POST", preview, consent, 409)
	request("POST", confirm, updated, 409)
	request("POST", path, payload(1, 1), 409)
	request("POST", path, payload(0, 0), 409)
	request("POST", submit, body, 409)

	// A manual re-import and a startup scan must retain the user's choice
	// even when the listing had no usable type and the indexer is gone.
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	cfg.Scan = true
	reopened, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	app = reopened
	request("POST", "/api/v1/torrents", string(stored), 201)
	if sources, err := app.torrentProvider.ManagedSources(t.Context()); err != nil || len(sources) != 1 ||
		sources[0].ID != imported.Import.SourceID || sources[0].ContentKind != domain.ContentAudiobook || sources[0].Attached {
		t.Fatalf("audiobook lost after restart: %+v, %v", sources, err)
	}

	if tracks, err := app.catalog.TracksByAlbum(t.Context(), track.AlbumID); err != nil || len(tracks) != 1 || tracks[0].Title != "b" {
		t.Fatalf("chapter lost on rescan: %+v %v", tracks, err)
	}
	rec := httptest.NewRecorder()
	app.handler.ServeHTTP(rec, httptest.NewRequest("GET", "/rest/getRandomSongs.view?u=admin&p=admin&f=json", nil))
	var result struct {
		Response struct {
			Status      string
			RandomSongs *struct{ Song []json.RawMessage }
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Response.Status != "ok" ||
		result.Response.RandomSongs == nil || len(result.Response.RandomSongs.Song) != 0 {
		t.Fatalf("expected empty music selection after restart: %s", rec.Body.String())
	}
}
