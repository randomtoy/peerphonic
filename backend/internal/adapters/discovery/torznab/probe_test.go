package torznab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/adapters/discovery/jackett"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestManagedJackettSeparatesServerAuthorizationAndTracker(t *testing.T) {
	const key = "test+key&value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/UI/Login" {
			http.SetCookie(w, &http.Cookie{Name: "Jackett", Value: "private"})
			w.WriteHeader(302)
			return
		}
		if r.Method == http.MethodPost {
			if cookie, err := r.Cookie("Jackett"); err != nil || cookie.Value != "private" {
				t.Error("missing sidecar session")
			}
			if r.URL.RawQuery != "" {
				t.Error("Torznab key on admin request")
			}
			switch r.URL.Path {
			case "/api/v2.0/indexers/ok/test":
				w.WriteHeader(204)
			case "/api/v2.0/indexers/down/test":
				http.Error(w, key, 500)
			default:
				t.Error("unexpected test request")
			}
			return
		}
		if r.URL.Query().Get("apikey") != key {
			fmt.Fprint(w, `<error code="100" description="Invalid API Key"/>`)
			return
		}
		switch r.URL.Query().Get("t") {
		case "indexers":
			if r.URL.Query().Get("configured") != "true" || r.URL.Path != "/api/v2.0/indexers/all/results/torznab/api" {
				t.Error("wrong indexer list request")
			}
			fmt.Fprint(w, `<indexers><indexer configured="true" id="ok"/><indexer configured="true" id="down"/><indexer configured="false" id="disabled"/><indexer configured="true" id="../unsafe"/></indexers>`)
		case "caps":
			fmt.Fprint(w, jackettCaps)
		default:
			t.Error("unexpected Torznab request")
		}
	}))
	defer srv.Close()
	conn := ports.DiscoveryConnection{ID: "managed", Provider: "jackett", URL: srv.URL, TimeoutSeconds: 2}
	client := NewWithTrackerTest(jackett.New(srv.URL).Test)
	got := client.Check(context.Background(), conn, key, ports.DiscoveryProbeOptions{Managed: true})
	if got.Server != ports.DiscoveryAvailable || got.Authorization != ports.DiscoveryAvailable || len(got.Indexers) != 2 ||
		got.Indexers[0].Tracker != ports.DiscoveryAvailable || got.Indexers[1].Tracker != ports.DiscoveryUnavailable ||
		got.Indexers[1].Capabilities == nil {
		t.Fatalf("managed status: %+v", got)
	}
	got = client.Check(context.Background(), conn, "wrong", ports.DiscoveryProbeOptions{Managed: true})
	if got.Server != ports.DiscoveryAvailable || got.Authorization != ports.DiscoveryDenied {
		t.Fatalf("XML error: %+v", got)
	}
}

func TestProwlarrIndexerStatusesAreIndependent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") != "caps" || r.URL.Query().Get("apikey") != "secret" {
			t.Error("unexpected request")
		}
		switch r.URL.Path {
		case "/proxy/1/api":
			fmt.Fprint(w, prowlarrCaps)
		case "/proxy/2/api":
			http.Error(w, "secret", 429)
		case "/proxy/3/api":
			http.Error(w, "disabled", 410)
		case "/proxy/4/api":
			fmt.Fprint(w, `<error code="429" description="secret"/>`)
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer srv.Close()
	conn := ports.DiscoveryConnection{ID: "external", Provider: "prowlarr", URL: srv.URL + "/proxy/1/api", TimeoutSeconds: 2,
		Indexers: []ports.IndexerSelection{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "../5"}}}
	got := NewWithTrackerTest(func(context.Context, string) ports.DiscoveryState {
		t.Error("external server used private tracker test")
		return ports.DiscoveryUnknown
	}).Check(context.Background(), conn, "secret", ports.DiscoveryProbeOptions{Managed: false})
	if got.Server != ports.DiscoveryAvailable || got.Authorization != ports.DiscoveryUnknown || len(got.Indexers) != 5 {
		t.Fatalf("status: %+v", got)
	}
	for i, want := range []ports.DiscoveryState{ports.DiscoveryAvailable, ports.DiscoveryRateLimited, ports.DiscoveryDisabled, ports.DiscoveryRateLimited, ports.DiscoveryInvalidResponse} {
		if got.Indexers[i].State != want || got.Indexers[i].Tracker != ports.DiscoveryUnknown {
			t.Fatalf("indexer %d: %+v", i, got.Indexers[i])
		}
	}
	if data, _ := json.Marshal(got); strings.Contains(string(data), "secret") {
		t.Fatal("upstream error leaked")
	}
}

func TestExternalJackettChecksAreBounded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/j/api/v2.0/indexers/music/results/torznab":
			fmt.Fprint(w, jackettCaps)
		case "/j/api/v2.0/indexers/denied/results/torznab":
			http.Error(w, "no", 403)
		case "/j/api/v2.0/indexers/large/results/torznab":
			fmt.Fprint(w, jackettCaps+strings.Repeat(" ", maxResponse))
		case "/j/api/v2.0/indexers/redirect/results/torznab":
			http.Redirect(w, r, "/other", 302)
		case "/j/api/v2.0/indexers/slow/results/torznab":
			<-r.Context().Done()
		default:
			t.Error("unexpected redirect or admin call")
		}
	}))
	defer srv.Close()
	conn := ports.DiscoveryConnection{ID: "external", Provider: "jackett", URL: srv.URL + "/j/api/v2.0/indexers/all/results/torznab", TimeoutSeconds: 3}
	for _, tc := range []struct {
		id    string
		state ports.DiscoveryState
	}{
		{"music", ports.DiscoveryAvailable}, {"denied", ports.DiscoveryDenied}, {"large", ports.DiscoveryInvalidResponse}, {"redirect", ports.DiscoveryUnavailable}, {"slow", ports.DiscoveryTimeout},
	} {
		t.Run(tc.id, func(t *testing.T) {
			conn.Indexers = []ports.IndexerSelection{{ID: tc.id}}
			ctx := context.Background()
			if tc.id == "slow" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
				defer cancel()
			}
			got := New().Check(ctx, conn, "private", ports.DiscoveryProbeOptions{Managed: false})
			if len(got.Indexers) != 1 || got.Indexers[0].State != tc.state || got.Indexers[0].Tracker != ports.DiscoveryUnknown {
				t.Fatalf("status: %+v", got)
			}
			if tc.id == "music" && got.Authorization != ports.DiscoveryUnknown {
				t.Fatal("caps confirmed a key")
			}
			if tc.id == "denied" && got.Authorization != ports.DiscoveryDenied {
				t.Fatal("lost access denial")
			}
		})
	}
}
