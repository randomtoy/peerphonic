package jackett

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func sidecar(t *testing.T, handle http.HandlerFunc) *Admin {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.Query().Has("apikey") {
			t.Error("unexpected credentials")
		}
		if r.URL.Path == "/private/UI/Login" && r.URL.Query().Get("cookiesChecked") == "1" && r.Method == "GET" {
			if len(r.Cookies()) != 0 {
				t.Error("previous cookie retained")
			}
			http.SetCookie(w, &http.Cookie{Name: "Jackett", Value: "session"})
			http.SetCookie(w, &http.Cookie{Name: "another", Value: "ignore"})
			http.Redirect(w, r, "Dashboard", 302)
			return
		}
		if r.Header.Get("Cookie") != "Jackett=session" {
			t.Error("wrong session")
		}
		handle(w, r)
	}))
	t.Cleanup(server.Close)
	return New(server.URL + "/private/")
}

const fields = `[{"id":"username","type":"inputstring","value":"old"},{"id":"password","type":"inputstring","value":"private"},{"id":"captchatext","type":"inputstring"},{"id":"captchaimage","type":"displayimage","value":%s},{"id":"info","value":"private"}]`

func TestRuTrackerProtocol(t *testing.T) {
	a := sidecar(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /private/api/v2.0/indexers?configured=true":
			fmt.Fprint(w, `[{"id":"rutracker","configured":true,"last_error":"private"}]`)
		case "GET /private/api/v2.0/indexers/rutracker/config":
			fmt.Fprintf(w, fields, `"data:image/jpeg;base64,iVBORw0KGgo="`)
		case "POST /private/api/v2.0/indexers/rutracker/config":
			var values []map[string]string
			if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&values) != nil || len(values) != 3 {
				t.Error("invalid configuration")
				return
			}
			want := map[string]string{"username": "Пользователь", "password": " pass+& ", "captchatext": "42"}
			for _, item := range values {
				if len(item) != 2 || item["value"] != want[item["id"]] {
					t.Error("unexpected value")
				}
				delete(want, item["id"])
			}
			if len(want) != 0 {
				t.Error("missing field")
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected request")
		}
	})
	if configured, err := a.Configured(t.Context()); err != nil || !configured {
		t.Fatalf("status: %v %v", configured, err)
	}
	if image, err := a.Prepare(t.Context()); err != nil || image != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("image: %q, %v", image, err)
	}
	if err := a.Configure(t.Context(), "Пользователь", " pass+& ", "42"); err != nil {
		t.Fatal(err)
	}
}

func TestSetupOnlyReturnsRecognizedChallenges(t *testing.T) {
	for _, test := range []struct {
		name, body string
		valid      bool
	}{
		{"no challenge", fmt.Sprintf(fields, "null"), true},
		{"unknown form", `[{"id":"cookie","value":"private"}]`, false},
		{"remote", fmt.Sprintf(fields, `"https://private/"`), false},
		{"html", fmt.Sprintf(fields, `"data:image/jpeg;base64,PGh0bWw+"`), false},
		{"oversize", strings.Repeat(" ", maxResponse) + fmt.Sprintf(fields, "null"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := sidecar(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, test.body) })
			image, err := a.Prepare(t.Context())
			if image != "" || (err == nil) != test.valid {
				t.Fatalf("unexpected setup result: %v", err)
			}
		})
	}
}

func TestAdminFailuresAreBoundedAndSanitized(t *testing.T) {
	for _, test := range []struct {
		status int
		want   error
	}{
		{200, ports.ErrSidecarResponse}, {307, ports.ErrSidecarResponse}, {401, ports.ErrSidecarDenied},
		{429, ports.ErrSidecarLimited}, {500, ports.ErrTrackerRejected}, {503, ports.ErrSidecarUnavailable},
	} {
		a := sidecar(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/private"+config {
				t.Error("followed redirect")
			}
			w.Header().Set("Location", "/private/elsewhere")
			w.WriteHeader(test.status)
			fmt.Fprint(w, `{"result":"error","error":"private","config":[{"id":"password","value":"private"}]}`)
		})
		if err := a.Configure(t.Context(), "test", "private", ""); err != test.want {
			t.Errorf("%d: %v", test.status, err)
		}
	}
	a := sidecar(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := a.Prepare(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	if a.Test(t.Context(), "../outside") != ports.DiscoveryInvalidResponse {
		t.Fatal("accepted unsafe ID")
	}
}

func TestNoAdminSessionNeverSubmitsCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/UI/Login" {
			t.Error("unexpected request without session")
		}
		fmt.Fprint(w, "private login page")
	}))
	defer server.Close()
	if err := New(server.URL).Configure(t.Context(), "test", "pass", ""); err != ports.ErrSidecarDenied {
		t.Fatalf("login: %v", err)
	}
}

func TestConfigureCannotReuseAnotherAccountsPassword(t *testing.T) {
	a := sidecar(t, func(http.ResponseWriter, *http.Request) {
		t.Error("attempted to reuse a saved password")
	})
	if err := a.Configure(t.Context(), "new-account", "|||%%PREVJACKPASSWD%%|||", ""); !errors.Is(err, ports.ErrTrackerRejected) {
		t.Fatalf("unexpected result: %v", err)
	}
}

func TestSetupChallengeFailures(t *testing.T) {
	for _, test := range []struct {
		name, body         string
		prepare, configure error
	}{
		{"missing handler", `{"result":"error","error":"private: Challenge detected but FlareSolverr is not configured"}`, ports.ErrTrackerChallengeRequired, ports.ErrTrackerChallengeRequired},
		{"failed handler", `{"result":"error","error":"Error connecting to FlareSolverr: private","config":[{"value":"private"}]}`, ports.ErrTrackerChallengeFailed, ports.ErrTrackerChallengeFailed},
		{"unrelated fields", `{"result":"error","error":"private","config":[{"value":"FlareSolverr"}],"stacktrace":"FlareSolverr"}`, ports.ErrSidecarUnavailable, ports.ErrTrackerRejected},
		{"unexpected response", `<html>FlareSolverr</html>`, ports.ErrSidecarUnavailable, ports.ErrSidecarUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := sidecar(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, test.body)
			})
			if _, err := a.Prepare(t.Context()); err != test.prepare {
				t.Errorf("prepare: %v", err)
			}
			if err := a.Configure(t.Context(), "test", "private", ""); err != test.configure {
				t.Errorf("configure: %v", err)
			}
		})
	}
}

// Simulate a slow browser check before Jackett can return the login form.
type delayedFormTransport struct{}

func (delayedFormTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/UI/Login" {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Set-Cookie": {"Jackett=session"}}, Body: http.NoBody}, nil
	}
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(75 * time.Second):
		body := fmt.Sprintf(fields, `"data:image/jpeg;base64,/9j/4AAQSkZJRg=="`)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func TestPrepareHonorsManagedTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New("http://jackett.test")
		a.http.Transport = delayedFormTransport{}
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
		defer cancel()
		if image, err := a.Prepare(ctx); err != nil || image == "" {
			t.Fatalf("expected a challenge after 75 seconds, got %v", err)
		}
		short, stop := context.WithTimeout(t.Context(), 15*time.Second)
		defer stop()
		if _, err := a.Prepare(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected the shorter caller deadline, got %v", err)
		}
	})
}
