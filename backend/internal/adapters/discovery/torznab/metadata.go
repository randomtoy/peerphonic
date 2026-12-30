package torznab

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

var _ ports.OfferMetadataResolver = (*Search)(nil)

// Download links may already contain a signed payload or API key. Accept
// only the configured proxy's download routes, including its base path.
// Keep the original query intact and never forward it to another origin.
func trustedDownload(raw string, conn ports.DiscoveryConnection, managed bool, id, key string) bool {
	if !domain.ValidDiscoveryURL(conn.URL) || !indexerID.MatchString(id) || strings.ContainsAny(raw, "#\\") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.Path != u.EscapedPath() {
		return false
	}
	base, _ := url.Parse(conn.URL)
	if u.Scheme != base.Scheme || u.Host != base.Host {
		return false
	}
	// Jackett emits /dl/{indexer}/ as well as /dl/{indexer}. Validate
	// the route without rewriting the signed URL sent to the server.
	route := u.Path
	if conn.Provider == "jackett" {
		route = strings.TrimSuffix(route, "/")
	}
	if path.Clean(route) != route {
		return false
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for name, values := range params {
		if strings.EqualFold(name, "apikey") || strings.EqualFold(name, "jackett_apikey") {
			if len(values) != 1 || values[0] != key {
				return false
			}
		}
	}
	switch conn.Provider {
	case "jackett":
		prefix := strings.TrimRight(base.Path, "/")
		if !managed {
			parts := jackettRoute.FindStringSubmatch(base.Path)
			if parts == nil {
				return false
			}
			prefix = parts[1][:len(parts[1])-len("/api/v2.0/indexers/")]
		}
		return route == prefix+"/dl/"+id
	case "prowlarr":
		if !numericID.MatchString(id) {
			return false
		}
		var prefix string
		if parts := prowlarrRoute.FindStringSubmatch(base.Path); parts != nil {
			prefix = parts[1]
		} else if parts := prowlarrAPI.FindStringSubmatch(base.Path); parts != nil {
			prefix = strings.TrimSuffix(parts[1], "api/v1/indexer/")
		} else {
			return false
		}
		return u.Path == prefix+id+"/download" || u.Path == prefix+"api/v1/indexer/"+id+"/download"
	}
	return false
}

func (s *Search) ResolveMetadata(ctx context.Context, ref domain.OfferRef, conn ports.DiscoveryConnection, key string, managed bool) (ports.OfferMetadata, error) {
	var empty ports.OfferMetadata
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	detail, ok := s.Details(ref)
	if !ok || ref.ConnectionID != conn.ID || ref.Provider != "torznab" {
		return empty, ports.ErrNotFound
	}
	if detail.hashConflict {
		return empty, ports.ErrMetadataMismatch
	}
	if ref.Method == "magnet" {
		return magnetMetadata(detail.magnet, detail.infoHash)
	}
	if ref.Method != "torrent" || !trustedDownload(detail.torrentURL, conn, managed, ref.IndexerID, key) {
		return empty, ports.ErrUnsafeMetadataLocation
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(conn.TimeoutSeconds)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, detail.torrentURL, nil)
	if err != nil {
		return empty, ports.ErrUnsafeMetadataLocation
	}
	// The shared client refuses redirects. A magnet Location can be
	// recorded without following it or requesting anything from peers.
	resp, err := s.client.http.Do(req)
	if err != nil {
		return empty, metadataTransportError(ctx)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		location := resp.Header.Get("Location")
		if strings.HasPrefix(location, "magnet:?") {
			return magnetMetadata(location, detail.infoHash)
		}
		return empty, ports.ErrUnsafeMetadataLocation
	case http.StatusUnauthorized, http.StatusForbidden:
		return empty, ports.SearchError{State: ports.DiscoveryDenied}
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return empty, ports.SearchError{State: ports.DiscoveryTimeout}
	case http.StatusTooManyRequests:
		return empty, ports.SearchError{State: ports.DiscoveryRateLimited}
	case http.StatusOK:
	default:
		return empty, ports.SearchError{State: ports.DiscoveryUnavailable}
	}
	if resp.ContentLength > ports.MaxTorrentMetadataBytes {
		return empty, ports.ErrMetadataTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, ports.MaxTorrentMetadataBytes+1))
	if err != nil {
		return empty, metadataTransportError(ctx)
	}
	if len(data) > ports.MaxTorrentMetadataBytes {
		return empty, ports.ErrMetadataTooLarge
	}

	meta, err := metainfo.Load(bytes.NewReader(data))
	if err != nil || len(meta.InfoBytes) == 0 {
		return empty, ports.ErrInvalidMetadata
	}
	if detail.infoHash != "" && meta.HashInfoBytes().HexString() != detail.infoHash {
		return empty, ports.ErrMetadataMismatch
	}
	if info, err := meta.UnmarshalInfo(); err != nil || info.BestName() == "" {
		return empty, ports.ErrInvalidMetadata
	}
	if ctx.Err() != nil {
		return empty, metadataTransportError(ctx)
	}
	return ports.OfferMetadata{Torrent: data}, nil
}

func metadataTransportError(ctx context.Context) error {
	if ctx.Err() == context.Canceled {
		return context.Canceled
	}
	return ports.SearchError{State: transportState(ctx.Err())}
}

func magnetMetadata(raw, expected string) (ports.OfferMetadata, error) {
	if len(raw) > 64<<10 {
		return ports.OfferMetadata{}, ports.ErrMetadataTooLarge
	}
	magnet, err := metainfo.ParseMagnetUri(raw)
	if err != nil {
		return ports.OfferMetadata{}, ports.ErrInvalidMetadata
	}
	if expected != "" && magnet.InfoHash.HexString() != expected {
		return ports.OfferMetadata{}, ports.ErrMetadataMismatch
	}
	return ports.OfferMetadata{MagnetURI: raw}, nil
}
