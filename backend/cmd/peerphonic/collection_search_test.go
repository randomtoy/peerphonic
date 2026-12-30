package main

import (
	"encoding/json"
	"errors"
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
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestSearchSavedIndexerWithoutImport(t *testing.T) {
	var probes, searches atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query()
		if r.URL.Path != "/7/api" || p.Get("apikey") != "fixture-secret" {
			t.Error("wrong endpoint or credential")
			w.WriteHeader(403)
			return
		}
		switch p.Get("t") {
		case "caps":
			probes.Add(1)
			io.WriteString(w, `<caps><searching><search available="yes" supportedParams="q"/></searching>
			<categories><category id="3000"><subcat id="3030"/></category></categories></caps>`)
		case "search":
			searches.Add(1)
			if p.Get("q") != "Автор Ветер Цикл" || p.Get("cat") != "3030" {
				t.Error("lost text or category selection")
			}
			switch p.Get("offset") {
			case "0":
				io.WriteString(w, `<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
				<item><title>Ветер</title><link>https://indexer.invalid/file?apikey=fixture-secret</link>
				<torznab:attr name="category" value="3030"/></item></channel></rss>`)
			case "1":
				http.Error(w, "fixture-secret", 429)
			default:
				t.Error("unexpected offset")
			}
		default:
			t.Error("unexpected indexer request")
		}
	}))
	defer upstream.Close()
	cfg := config.Defaults()
	cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
	cfg.Scan, cfg.TorrentPort = false, 0
	cfg.Database = filepath.Join(t.TempDir(), "catalog.db")
	app, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	settings := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/settings/discovery"+path, strings.NewReader(body))
		req.SetBasicAuth(cfg.Username, cfg.Password)
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "fixture-secret") {
			t.Fatalf("invalid settings response: HTTP %d", rec.Code)
		}
		return rec.Body.String()
	}
	var saved services.DiscoverySettings
	raw := settings("PUT", "", `{"version":0,"connections":[{"provider":"prowlarr","name":"Books","url":"`+upstream.URL+`/7/api","timeoutSeconds":2,"apiKey":"fixture-secret","indexers":[{"id":"7","categories":[3000]}]}]}`)
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	id := saved.Connections[0].ID
	q := domain.CollectionSearchQuery{Scope: domain.SearchAudiobooks, Author: "Автор", BookTitle: "Ветер", Series: "Цикл"}
	if _, err := app.newCollectionSearch(domain.User{}, q); !errors.Is(err, ports.ErrForbidden) {
		t.Fatal("unprivileged search allowed")
	}
	actor := domain.User{Username: "manager", Permissions: []domain.Permission{domain.PermissionSourcesManage}}
	search, err := app.newCollectionSearch(actor, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := search.SearchIndexer(t.Context(), id, "9", "", 1); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unselected indexer: %v", err)
	}
	page, err := search.SearchIndexer(t.Context(), id, "7", "", 1)
	if err != nil || len(page.Collections) != 1 || page.Collections[0].ContentKind != domain.ContentAudiobook || page.NextCursor != "1" {
		t.Fatalf("first page: %v", err)
	}
	if searches.Load() != 1 || probes.Load() != 1 {
		t.Fatal("unexpected automatic page or repeated probe")
	}
	if !strings.Contains(settings("GET", "/status", ""), `"tracker":"available"`) {
		t.Fatal("successful search did not update status")
	}
	_, err = search.SearchIndexer(t.Context(), id, "7", page.NextCursor, 1)
	if !errors.Is(err, ports.SearchError{State: ports.DiscoveryRateLimited}) || !strings.Contains(settings("GET", "/status", ""), `"tracker":"rate_limited"`) {
		t.Fatal("rate limit not reported")
	}
	if files, err := os.ReadDir(cfg.TorrentDir); err != nil || len(files) != 0 {
		t.Fatal("search wrote torrent metadata")
	}
	if artists, err := app.catalog.Artists(t.Context()); err != nil || len(artists) != 0 {
		t.Fatal("search changed catalog")
	}
}

func TestDiscoverySearchHTTP(t *testing.T) {
	var calls atomic.Int32
	started, stopped := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("t") {
		case "caps":
			io.WriteString(w, `<caps><searching><search available="yes" supportedParams="q"/></searching>
				<categories><category id="3000"><subcat id="3030"/></category></categories></caps>`)
		case "search":
			calls.Add(1)
			if q.Get("q") == "slow" {
				close(started)
				<-r.Context().Done()
				close(stopped)
				return
			}
			io.WriteString(w, `<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
				<item><title>Ветер</title><link>https://indexer.invalid/file?apikey=fixture-secret</link>
				<torznab:attr name="category" value="3030"/><torznab:attr name="seeders" value="5"/>
				<torznab:attr name="author" value="Лев"/><torznab:attr name="format" value="FLAC"/>
				<torznab:attr name="downloadvolumefactor" value="0"/></item>
				<item><title>Апрель</title><link>https://indexer.invalid/2</link>
				<torznab:attr name="category" value="3030"/><torznab:attr name="seeders" value="0"/>
				<torznab:attr name="downloadvolumefactor" value="1"/></item></channel></rss>`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer upstream.Close()
	cfg := config.Defaults()
	cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
	cfg.Scan, cfg.TorrentPort = false, 0
	cfg.Database = filepath.Join(t.TempDir(), "catalog.db")
	app, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	request := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetBasicAuth(cfg.Username, cfg.Password)
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: HTTP %d, expected %d and no-store", method, path, rec.Code, status)
		}
		for _, private := range []string{"fixture-secret", "indexer.invalid", "cursor", "offerRef"} {
			if strings.Contains(rec.Body.String(), private) {
				t.Fatal("private data returned to browser")
			}
		}
		return rec
	}
	const endpoint = "/api/v1/discovery/searches"
	request("POST", endpoint, `{"scope":"music","author":"invalid"}`, 400)
	request("POST", endpoint, `{"scope":"all","text":"winter","url":"other"}`, 400)
	request("GET", endpoint+"/missing", "", 404)
	request("GET", endpoint+"/missing?offset=-1", "", 400)
	request("GET", endpoint+"/missing?limit=51", "", 400)
	request("PUT", "/api/v1/settings/discovery", `{"version":0,"filters":{"minSeeders":2},"connections":[{"provider":"prowlarr","name":"Books","url":"`+upstream.URL+`/7/api","timeoutSeconds":30,"apiKey":"fixture-secret","indexers":[{"id":"7","categories":[3000]}]}]}`, 200)
	start := func(title string) string {
		t.Helper()
		rec := request("POST", endpoint, `{"scope":"audiobook","bookTitle":"`+title+`"}`, 202)
		var view struct{ SearchID, Scope, State string }
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.SearchID == "" || view.State != "running" ||
			view.Scope != "audiobook" || rec.Header().Get("Location") != endpoint+"/"+view.SearchID || rec.Header().Get("Retry-After") != "1" {
			t.Fatal("missing async search handle")
		}
		return rec.Header().Get("Location")
	}
	slow := start("slow")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream request did not start")
	}
	path := start("Ветер")
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := request("GET", path+"?limit=1", "", 200)
		if rec.Header().Get("Retry-After") == "" {
			var view struct {
				State   string
				Total   int
				Sources []services.SearchSource
				Results []struct{ ID, Title, ContentKind string }
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.State != "completed" || view.Total != 1 ||
				len(view.Sources) != 1 || view.Sources[0].Count != 2 || view.Sources[0].IndexerID != "7" ||
				len(view.Results) != 1 || view.Results[0].ID == "" || view.Results[0].Title != "Ветер" || view.Results[0].ContentKind != "audiobook" {
				t.Fatalf("unexpected results: %+v", view)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("independent search blocked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	filtered := request("GET", path+"?contentKind=audiobook&collectionKind=book&author=ЛЕВ&format=ogg&format=flac&minSeeders=5&freeleechOnly=true", "", 200).Body.String()
	for _, want := range []string{`"total":1`, `"format":"flac"`, `"seeders":5`, `"freeleech":true`} {
		if !strings.Contains(filtered, want) {
			t.Errorf("missing %s in %s", want, filtered)
		}
	}
	first := request("GET", path+"?defaults=false&sort=title&order=asc&limit=1", "", 200).Body.String()
	for _, want := range []string{`"total":2`, `"title":"Апрель"`, `"seeders":0`, `"freeleech":false`} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %s in %s", want, first)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("changing filters triggered an indexer search")
	}
	request("DELETE", slow, "", 204)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("search cancellation did not reach provider")
	}
	if !strings.Contains(request("GET", slow, "", 200).Body.String(), `"state":"cancelled"`) {
		t.Fatal("cancelled search still running")
	}
}
