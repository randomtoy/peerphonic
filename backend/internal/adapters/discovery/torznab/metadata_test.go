package torznab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestTrustedDownloadRoutes(t *testing.T) {
	const host = "https://proxy.invalid:8443"
	jackett := ports.DiscoveryConnection{Provider: "jackett", URL: host + "/jackett/api/v2.0/indexers/all/results/torznab/api"}
	sidecar := ports.DiscoveryConnection{Provider: "jackett", URL: "http://jackett:9117/"}
	prowlarr := ports.DiscoveryConnection{Provider: "prowlarr", URL: host + "/p/api/v1/indexer/7/newznab"}
	for _, tc := range []struct {
		conn     ports.DiscoveryConnection
		id, link string
		managed  bool
	}{
		{jackett, "tracker", host + "/jackett/dl/tracker?path=abc%2Fdef&jackett_apikey=key", false},
		{jackett, "tracker", host + "/jackett/dl/tracker/?jackett_apikey=key&path=abc&file=album", false},
		{sidecar, "tracker", "http://jackett:9117/dl/tracker/?path=def", true},
		{sidecar, "tracker", "http://jackett:9117/dl/tracker?path=def", true},
		{prowlarr, "7", host + "/p/7/download?apikey=key&link=abc", false},
		{prowlarr, "7", host + "/p/api/v1/indexer/7/download?link=abc", false},
	} {
		if !trustedDownload(tc.link, tc.conn, tc.managed, tc.id, "key") {
			t.Errorf("rejected %s", tc.link)
		}
	}
	for _, suffix := range []string{"tracker//", "tracker/../tracker/", "tracker%2F", "other/", "tracker/?jackett_apikey=other"} {
		if trustedDownload(host+"/jackett/dl/"+suffix, jackett, false, "tracker", "key") {
			t.Errorf("accepted Jackett route %q", suffix)
		}
	}
	for _, link := range []string{
		"http://proxy.invalid:8443/p/7/download", "https://proxy.invalid/p/7/download", "https://user@proxy.invalid:8443/p/7/download",
		"https://other.invalid/p/7/download", "file:///p/7/download", "/p/7/download", "//proxy.invalid:8443/p/7/download",
		host + "/7/download", host + "/p/8/download", host + "/p/7/download#fragment", host + "/p/7/download?apikey=old",
		host + "/p/7/download?apikey=key&apikey=other", host + "/p/7/download?link=%xx", host + "/p/7/../7/download",
		host + "/p/7%2Fdownload", host + "/p/7/download/anything", host + "/p/7/admin",
	} {
		if trustedDownload(link, prowlarr, false, "7", "key") {
			t.Errorf("accepted %s", link)
		}
	}
}

func TestResolveMetadataRejectsUnsafeResponses(t *testing.T) {
	const hash = "abcdef0123456789abcdef0123456789abcdef01"
	const magnet = "magnet:?xt=urn:btih:" + hash
	const payload = "d4:infod6:lengthi1e4:name6:a.flac12:piece lengthi1e6:pieces20:01234567890123456789ee"
	meta, err := metainfo.Load(strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	var followed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/7/download" || r.URL.Query().Get("apikey") != "private-key" {
			followed.Store(true)
			w.WriteHeader(403)
			return
		}
		switch r.URL.Query().Get("link") {
		case "redirect":
			http.Redirect(w, r, "/untrusted?apikey=private-key", 302)
		case "magnet":
			w.Header().Set("Location", magnet)
			w.WriteHeader(http.StatusMovedPermanently)
		case "invalid":
			io.WriteString(w, "<html>private-key</html>")
		case "large":
			w.Header().Set("Content-Length", strconv.Itoa(ports.MaxTorrentMetadataBytes+1))
		case "chunked":
			w.(http.Flusher).Flush()
			chunk := make([]byte, 64<<10)
			for i := 0; i <= ports.MaxTorrentMetadataBytes; i += len(chunk) {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		case "slow":
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "denied":
			http.Error(w, "private-key", 403)
		case "limited":
			http.Error(w, "private-key", 429)
		default:
			io.WriteString(w, payload)
		}
	}))
	defer server.Close()
	conn := ports.DiscoveryConnection{ID: "home", Provider: "prowlarr", URL: server.URL + "/7/api", TimeoutSeconds: 1}
	ref := domain.OfferRef{Provider: "torznab", ConnectionID: "home", IndexerID: "7", Method: "torrent", Key: "opaque"}
	for _, tc := range []struct {
		link, expected string
		want           error
	}{
		{"valid", meta.HashInfoBytes().HexString(), nil}, {"magnet", hash, nil}, {"magnet", meta.HashInfoBytes().HexString(), ports.ErrMetadataMismatch},
		{"valid", hash, ports.ErrMetadataMismatch}, {"invalid", "", ports.ErrInvalidMetadata},
		{"redirect", "", ports.ErrUnsafeMetadataLocation}, {"large", "", ports.ErrMetadataTooLarge}, {"chunked", "", ports.ErrMetadataTooLarge},
		{"slow", "", ports.SearchError{State: ports.DiscoveryTimeout}}, {"denied", "", ports.SearchError{State: ports.DiscoveryDenied}},
		{"limited", "", ports.SearchError{State: ports.DiscoveryRateLimited}},
	} {
		t.Run(tc.link, func(t *testing.T) {
			search := New().NewSearch()
			search.offers[ref.Key] = OfferDetails{torrentURL: server.URL + "/7/download?apikey=private-key&link=" + tc.link, infoHash: tc.expected}
			got, err := search.ResolveMetadata(t.Context(), ref, conn, "private-key", false)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err != nil {
				if strings.Contains(err.Error(), "private-key") || len(got.Torrent) > 0 || got.MagnetURI != "" {
					t.Fatal("exposed private data")
				}
				return
			}
			if tc.link == "magnet" && got.MagnetURI != magnet || tc.link == "valid" && !bytes.Equal(got.Torrent, []byte(payload)) {
				t.Fatal("wrong payload")
			}
			if data, err := json.Marshal(got); err != nil || string(data) != "{}" {
				t.Fatal("serialized private metadata")
			}
		})
	}
	search := New().NewSearch()
	search.offers[ref.Key] = OfferDetails{torrentURL: server.URL + "/untrusted"}
	if _, err := search.ResolveMetadata(t.Context(), ref, conn, "private-key", false); !errors.Is(err, ports.ErrUnsafeMetadataLocation) {
		t.Fatal("untrusted target allowed")
	}
	if followed.Load() {
		t.Fatal("contacted untrusted path")
	}
	ref.Method = "magnet"
	search.offers[ref.Key] = OfferDetails{magnet: magnet}
	if got, err := search.ResolveMetadata(t.Context(), ref, conn, "private-key", false); err != nil || got.MagnetURI != magnet {
		t.Fatal("lost direct magnet")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	cancel()
	if _, err := search.ResolveMetadata(ctx, ref, conn, "private-key", false); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}
