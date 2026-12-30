package torznab

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// Search is scoped to one owner and search lifetime. The shared HTTP client
// keeps no result metadata or download links.
type Search struct {
	client        *Client
	mu            sync.RWMutex
	offers        map[string]OfferDetails
	collectionIDs map[string]string
	seen          map[offerLocation]bool
}

type offerLocation struct {
	connection, indexer, hash, torrentURL, magnet string
}

func (c *Client) NewSearch() *Search {
	return &Search{
		client: c, offers: make(map[string]OfferDetails),
		collectionIDs: make(map[string]string), seen: make(map[offerLocation]bool),
	}
}

func (s *Search) Details(ref domain.OfferRef) (OfferDetails, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	details, ok := s.offers[ref.Key]
	return details, ok
}

func (s *Search) TorrentStats(ref domain.OfferRef) ports.TorrentOfferStats {
	details, _ := s.Details(ref)
	return details.TorrentOfferStats
}

type indexerSearch struct {
	search     *Search
	origin     domain.OfferRef
	endpoint   string
	key        string
	caps       *ports.IndexerCapabilities
	categories []int
	timeout    time.Duration
}

func (s *Search) ForIndexer(conn ports.DiscoveryConnection, key string, managed bool, indexer ports.IndexerStatus) ports.CollectionSearcher {
	source := &indexerSearch{
		search: s, origin: domain.OfferRef{Provider: "torznab", ConnectionID: conn.ID, IndexerID: indexer.ID},
		endpoint: endpointRoute(conn, managed).forIndexer(indexer.ID, conn),
		key:      key, caps: indexer.Capabilities, timeout: time.Duration(conn.TimeoutSeconds) * time.Second,
	}
	for _, selection := range conn.Indexers {
		if selection.ID == indexer.ID {
			source.categories = selection.Categories
			break
		}
	}
	return source
}

func (s *indexerSearch) SearchCollections(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
	var empty ports.CollectionSearchPage
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if s.endpoint == "" || s.caps == nil || s.key == "" {
		return empty, ports.ErrUnsupportedSearch
	}
	params, err := searchParameters(q, *s.caps, s.categories, cursor, limit)
	if err != nil {
		return empty, err
	}
	client := s.search.client
	if client.limited(s.endpoint) {
		return empty, ports.SearchError{State: ports.DiscoveryRateLimited}
	}
	params.Set("apikey", s.key)
	requestCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	resp := client.request(requestCtx, http.MethodGet, s.endpoint, params)
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if resp.state == ports.DiscoveryRateLimited {
		client.pause(s.endpoint, resp.retryAfter)
	}
	if resp.state != ports.DiscoveryAvailable {
		return empty, ports.SearchError{State: resp.state}
	}
	offset, _ := strconv.Atoi(params.Get("offset"))
	size, _ := strconv.Atoi(params.Get("limit"))
	page, err := parseFeed(requestCtx, resp.data, s.origin, s.key, q.Scope, offset, size)
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return empty, ports.SearchError{State: ports.DiscoveryTimeout}
		}
		return empty, ports.SearchError{State: ports.DiscoveryInvalidResponse}
	}
	s.search.remember(&page)
	return page.CollectionSearchPage, nil
}

// Assign equal identifiers only within this search. Neither the info hash
// nor the download location is a public collection identifier.
func (s *Search) remember(page *searchPage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := page.Collections[:0]
	for _, item := range page.Collections {
		ref := item.Offers[0].Ref
		detail := page.details[ref.Key]
		if hash := detail.infoHash; hash != "" {
			// Adjacent pages can overlap when a tracker updates its feed.
			location := offerLocation{ref.ConnectionID, ref.IndexerID, hash, detail.torrentURL, detail.magnet}
			if s.seen[location] {
				continue
			}
			s.seen[location] = true
			if id, found := s.collectionIDs[hash]; found {
				item.ID = id
			} else {
				s.collectionIDs[hash] = item.ID
			}
		}
		s.offers[ref.Key] = detail
		items = append(items, item)
	}
	page.Collections = items
}

func (c *Client) limited(endpoint string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.retryAfter[endpoint])
}

// A rate limit applies to the endpoint across sessions. Never sleep or
// automatically retry a search on behalf of the caller.
func (c *Client) pause(endpoint, header string) {
	now := time.Now()
	until := now.Add(time.Minute)
	if seconds, err := strconv.ParseUint(header, 10, 31); err == nil {
		until = now.Add(time.Duration(seconds) * time.Second)
	} else if t, err := http.ParseTime(header); err == nil && t.After(now) {
		until = t
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.retryAfter == nil {
		c.retryAfter = make(map[string]time.Time)
	}
	for k, t := range c.retryAfter {
		if !t.After(now) {
			delete(c.retryAfter, k)
		}
	}
	if until.After(c.retryAfter[endpoint]) {
		c.retryAfter[endpoint] = until
	}
}
