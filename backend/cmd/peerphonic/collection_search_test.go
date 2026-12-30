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
