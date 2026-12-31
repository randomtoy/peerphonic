package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/config"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestManagedRuTrackerAPI(t *testing.T) {
	const endpoint = "/api/v1/settings/discovery/managed-jackett/rutracker"
	const prepare = endpoint + "/setup"
	const configPath = "/api/v2.0/indexers/rutracker/config"
	var saved, formTimeout atomic.Bool
	var calls, forms, attempts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "" || r.URL.Query().Has("apikey") {
			t.Error("forwarded auth")
		}
		if r.URL.Path == "/UI/Login" {
			http.SetCookie(w, &http.Cookie{Name: "Jackett", Value: "private-session"})
			w.WriteHeader(http.StatusFound)
			return
		}
		if r.Header.Get("Cookie") != "Jackett=private-session" {
			t.Error("wrong admin session")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2.0/indexers":
			if saved.Load() {
				fmt.Fprint(w, `[{"id":"rutracker","configured":true,"last_error":"private-login"}]`)
			} else {
				fmt.Fprint(w, "[]")
			}
		case "GET " + configPath:
			if formTimeout.Swap(false) {
				http.Error(w, "private-session", http.StatusGatewayTimeout)
				return
			}
			forms.Add(1)
			fmt.Fprint(w, `[{"id":"username","type":"inputstring","value":"private-login"},{"id":"password","type":"inputstring","value":"private-pass"},{"id":"captchaimage","type":"displayimage","value":"data:image/jpeg;base64,/9j/4AAQSkZJRg=="},{"id":"captchatext","type":"inputstring"}]`)
		case "POST " + configPath:
			var body []struct{ ID, Value string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 3 || body[0].Value != "private-login" || body[1].Value != "private-pass" || body[2].Value != "private-answer" {
				t.Error("unexpected credentials")
			}
			switch attempts.Add(1) {
			case 1:
				w.WriteHeader(500)
				fmt.Fprint(w, `{"result":"error","config":[{"id":"password","value":"private-pass"}],"error":"private-answer","stacktrace":"private-session"}`)
				return
			case 2:
				w.WriteHeader(500)
				fmt.Fprint(w, `{"result":"error","error":"private-login: Challenge detected but FlareSolverr is not configured","stacktrace":"private-session","config":[{"value":"private-pass"}]}`)
				return
			case 3:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"result":"error","error":"FlareSolverr failed: private-answer"}`)
				return
			}
			saved.Store(true)
			w.WriteHeader(204)
		default:
			t.Error("unexpected Jackett route")
		}
	}))
	defer upstream.Close()

	cfg := config.Defaults()
	cfg.MusicDir, cfg.CacheDir, cfg.TorrentDir = t.TempDir(), t.TempDir(), t.TempDir()
	root := t.TempDir()
	cfg.Database = filepath.Join(root, "catalog.db")
	cfg.TorrentPort, cfg.Scan = 0, false
	cfg.JackettEnabled, cfg.JackettURL, cfg.JackettAPIKey = true, upstream.URL, "private-key"
	var logs bytes.Buffer
	app, err := buildApplication(t.Context(), cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	sensitive := func(data string) {
		t.Helper()
		for _, secret := range []string{"private-key", "private-login", "private-pass", "private-session", "private-answer", upstream.URL} {
			if strings.Contains(data, secret) {
				t.Fatal("private sidecar data leaked")
			}
		}
	}
	request := func(method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetBasicAuth("admin", "admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.handler.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: status %d, want %d with no-store", method, path, rec.Code, want)
		}
		sensitive(rec.Body.String())
		sensitive(logs.String())
		if rec.Header().Get("Set-Cookie") != "" {
			t.Fatal("sidecar cookie returned")
		}
		return rec.Body.String()
	}
	request("POST", prepare, `{"url":"http://other"}`, 400)
	request("PUT", endpoint, `{"connectionId":"external"}`, 400)
	request("PUT", endpoint+"?indexer=other", `{}`, 400)
	if calls.Load() != 0 {
		t.Fatal("invalid request contacted Jackett")
	}
	setup := func() string {
		t.Helper()
		var form services.RuTrackerForm
		if err := json.Unmarshal([]byte(request("POST", prepare, "{}", 200)), &form); err != nil || form.SetupID == "" || form.ExpiresAt.IsZero() || !strings.HasPrefix(form.CaptchaImage, "data:image/jpeg;base64,") {
			t.Fatal("missing challenge")
		}
		return fmt.Sprintf(`{"setupId":%q,"username":"private-login","password":"private-pass","captchaText":"private-answer"}`, form.SetupID)
	}
	formTimeout.Store(true)
	if !strings.Contains(request("POST", prepare, "{}", 504), "login form timed out") {
		t.Fatal("missing form timeout advice")
	}
	body := setup()
	if !strings.Contains(request("GET", endpoint, "", 200), `"configured":false`) || forms.Load() != 1 {
		t.Fatal("status changed pending challenge")
	}
	request("PUT", endpoint, strings.Replace(body, "private-answer", "", 1), 400)
	request("PUT", endpoint, body, 422)
	request("PUT", endpoint, body, 409)
	for _, advice := range []string{"Enable FlareSolverr", "Check FlareSolverr health"} {
		body = setup()
		if !strings.Contains(request("PUT", endpoint, body, 503), advice) {
			t.Fatal("missing challenge advice")
		}
		request("PUT", endpoint, body, 409)
	}
	body = setup()
	request("PUT", endpoint, body, 200)
	request("PUT", endpoint, body, 409)
	if !strings.Contains(request("GET", endpoint, "", 200), `"configured":true`) || attempts.Load() != 4 {
		t.Fatal("wrong post-save state")
	}
	if !strings.Contains(request("GET", "/api/v1/settings/discovery", "", 200), `"version":1`) {
		t.Fatal("old settings version")
	}
	files, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		sensitive(string(data))
	}
}
