package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/config"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestDiscoverySettingsAPI(t *testing.T) {
	cfg := config.Defaults()
	cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
	cfg.Database = filepath.Join(t.TempDir(), "peerphonic.db")
	cfg.TorrentPort, cfg.Scan = 0, false
	var logs bytes.Buffer
	start := func() *application {
		app, err := buildApplication(context.Background(), cfg, slog.New(slog.NewTextHandler(&logs, nil)))
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := start()
	defer func() { app.Close() }()
	const endpoint = "/api/v1/settings/discovery"
	request := func(method, path, user, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if user != "" {
			req.SetBasicAuth(user, user)
		}
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
		}
		for _, secret := range []string{"sensitive-key", "encryptedKeys", "apiKey", "internal-jackett"} {
			if strings.Contains(rec.Body.String(), secret) || strings.Contains(logs.String(), secret) {
				t.Fatal("secret or private configuration in response or logs")
			}
		}
		return rec.Body.String()
	}
	request("GET", endpoint, "", "", http.StatusUnauthorized)
	request("POST", "/api/v1/users", "admin", `{"username":"listener","password":"listener","role":"user"}`, 201)
	request("GET", endpoint, "listener", "", 403)
	request("PUT", endpoint, "listener", `{}`, 403)
	request("GET", endpoint+"/check", "admin", "", 405)
	request("POST", endpoint, "admin", "", 405)
	request("GET", endpoint+"/status", "listener", "", 403)
	request("POST", endpoint+"/check", "listener", `{}`, 403)
	request("POST", endpoint+"/check", "admin", `{"url":"http://host","apiKey":"sensitive-key"}`, 400)
	request("POST", endpoint+"/check", "admin", `{"connectionId":"missing"}`, 404)
	if !strings.Contains(request("GET", endpoint+"/status", "admin", "", 200), `"server":"disabled"`) {
		t.Fatal("disabled sidecar not reported")
	}
	read := func() services.DiscoverySettings {
		var got services.DiscoverySettings
		if err := json.Unmarshal([]byte(request("GET", endpoint, "admin", "", 200)), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); got.JackettEnabled || len(got.Connections) != 0 || got.Version != 0 {
		t.Fatal("unexpected initial settings")
	}
	indexer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2.0/indexers/rutracker/results/torznab":
			_, _ = w.Write([]byte(`<caps><searching><search available="yes" supportedParams="q"/></searching></caps>`))
		case "/2/api":
			_, _ = w.Write([]byte(`<error code="100" description="sensitive-key"/>`))
		default:
			t.Error("unexpected indexer request")
		}
	}))
	defer indexer.Close()
	update := `{"version":0,"connections":[
		{"name":"External","provider":"jackett","url":"` + indexer.URL + `/api/v2.0/indexers/all/results/torznab","timeoutSeconds":15,
		 "apiKey":"sensitive-key","indexers":[{"id":"rutracker","priority":1,"categories":[3000]}]},
		{"name":"Books","provider":"prowlarr","url":"` + indexer.URL + `/2/api","timeoutSeconds":7,"apiKey":"sensitive-key-2"}
	],"filters":{"scope":"all","minSeeders":3}}`
	request("PUT", endpoint, "admin", strings.Replace(update, `/2/api"`, `/2/api?apikey=sensitive-key"`, 1), 400)
	request("PUT", endpoint, "admin", `{"connections":[],"rutrackerPassword":"sensitive-key"}`, 400)
	request("PUT", endpoint, "admin", update, 200)
	request("PUT", endpoint, "admin", update, 409)
	got := read()
	if got.Version != 1 || len(got.Connections) != 2 || got.Connections[0].ID == "" || got.Filters.MinSeeders != 3 ||
		len(got.Connections[0].Indexers) != 1 {
		t.Fatalf("unexpected settings after update: %+v", got)
	}
	check := func(id string) string {
		return request("POST", endpoint+"/check", "admin", `{"connectionId":"`+id+`"}`, 200)
	}
	if status := check(got.Connections[0].ID); !strings.Contains(status, `"text":true`) || !strings.Contains(status, `"authorization":"unknown"`) {
		t.Fatalf("unexpected caps result: %s", status)
	}
	if !strings.Contains(check(got.Connections[1].ID), `"authorization":"denied"`) {
		t.Fatal("missing authorization error")
	}
	if status := request("GET", endpoint+"/status", "admin", "", 200); !strings.Contains(status, `"authorization":"denied"`) || !strings.Contains(status, `"text":true`) {
		t.Fatal("missing cached results")
	}
	app.Close()
	cfg.JackettEnabled, cfg.JackettURL = true, "http://internal-jackett:9117"
	cfg.JackettAPIKeyFile = filepath.Join(t.TempDir(), "not-mounted")
	app = start()
	restored := read()
	if !restored.JackettEnabled || restored.Version != got.Version || len(restored.Connections) != 2 ||
		restored.Connections[0].ID != got.Connections[0].ID {
		t.Fatal("external settings changed on restart")
	}
	if status := request("GET", endpoint+"/status", "admin", "", 200); strings.Contains(status, "checkedAt") {
		t.Fatal("persisted status or checked at startup")
	}
	if !strings.Contains(check(services.ManagedJackettID), `"authorization":"unavailable"`) {
		t.Fatal("missing key not reported")
	}
	request("GET", "/api/v1/ready", "", "", 200)
	request("PUT", endpoint, "admin", `{"version":1,"connections":[]}`, 200)
	if len(read().Connections) != 0 {
		t.Fatal("connections not removed")
	}
}
