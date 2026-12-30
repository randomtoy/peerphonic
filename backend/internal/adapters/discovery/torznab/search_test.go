package torznab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestSearchKeepsPrivateOffersWithinTheirSession(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		p := r.URL.Query()
		if r.URL.Path != "/proxy/api/v2.0/indexers/source/results/torznab/api" || p.Get("apikey") != "private-key" ||
			p.Get("t") != "music" || p.Get("artist") != "Зима & Весна" || p.Get("cat") != "3000" || p.Get("offset") != "0" || p.Get("limit") != "100" {
			t.Error("wrong indexer or query")
		}
		fmt.Fprint(w, sampleRSS)
	}))
	defer server.Close()
	client := New()
	conn := ports.DiscoveryConnection{ID: "home", Provider: "jackett", URL: server.URL + "/proxy", TimeoutSeconds: 3, Indexers: []ports.IndexerSelection{{ID: "source", Categories: []int{3000}}}}
	search := client.NewSearch()
	src := search.ForIndexer(conn, "private-key", true, ports.IndexerStatus{ID: "source", Capabilities: parseCapabilities([]byte(jackettCaps))})
	got, err := src.SearchCollections(t.Context(), domain.CollectionSearchQuery{Scope: domain.SearchMusic, Artist: "Зима & Весна"}, "", 100)
	if err != nil || len(got.Collections) != 1 {
		t.Fatalf("search: %d results, %v", len(got.Collections), err)
	}
	ref := got.Collections[0].Offers[0].Ref
	if ref.Provider != "torznab" || ref.ConnectionID != "home" || ref.IndexerID != "source" {
		t.Fatal("lost offer origin")
	}
	if details, ok := search.Details(ref); !ok || details.torrentURL == "" {
		t.Fatal("offer not retained")
	}
	if _, ok := client.NewSearch().Details(ref); ok {
		t.Fatal("another session can see the offer")
	}
	if requests.Load() != 1 {
		t.Fatal("followed a result URL or automatically loaded another page")
	}
}

func TestRateLimitOnlyBlocksAffectedEndpoint(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/1/api" {
			w.Header().Set("Retry-After", "30")
			http.Error(w, "private-key", 429)
			return
		}
		fmt.Fprint(w, `<rss><channel/></rss>`)
	}))
	defer server.Close()
	client := New()
	for _, id := range []string{"1", "1", "2"} {
		conn := ports.DiscoveryConnection{ID: "a", Provider: "prowlarr", URL: server.URL + "/1/api", TimeoutSeconds: 2}
		src := client.NewSearch().ForIndexer(conn, "private-key", false, ports.IndexerStatus{ID: id, Capabilities: &ports.IndexerCapabilities{Text: true}})
		_, err := src.SearchCollections(t.Context(), domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: "тест"}, "", 100)
		if id == "1" && !errors.Is(err, ports.SearchError{State: ports.DiscoveryRateLimited}) {
			t.Fatalf("rate limit: %v", err)
		}
		if id == "2" && err != nil {
			t.Fatalf("unrelated endpoint blocked: %v", err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected request count %d", calls.Load())
	}
}

func TestSearchErrorsAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("q") {
		case "auth":
			fmt.Fprint(w, `<error code="100" description="private-key"/>`)
		case "html":
			fmt.Fprint(w, `<html>private-key</html>`)
		case "slow":
			<-r.Context().Done()
		case "redirect":
			http.Redirect(w, r, "/private-key", 302)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	conn := ports.DiscoveryConnection{ID: "one", URL: server.URL, Provider: "jackett", TimeoutSeconds: 2}
	src := New().NewSearch().ForIndexer(conn, "private-key", false, ports.IndexerStatus{ID: "default", Capabilities: &ports.IndexerCapabilities{Text: true}})
	for text, want := range map[string]error{
		"auth":     ports.SearchError{State: ports.DiscoveryDenied},
		"html":     ports.SearchError{State: ports.DiscoveryInvalidResponse},
		"slow":     context.DeadlineExceeded,
		"redirect": ports.SearchError{State: ports.DiscoveryUnavailable},
		" ":        domain.ErrInvalidCollectionQuery,
	} {
		t.Run(text, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if text == "slow" {
				ctx, cancel = context.WithTimeout(ctx, 40*time.Millisecond)
				defer cancel()
			}
			_, err := src.SearchCollections(ctx, domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: text}, "", 10)
			if !errors.Is(err, want) || strings.Contains(err.Error(), "private-key") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
