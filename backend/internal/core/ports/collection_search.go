package ports

import (
	"context"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

var ErrUnsupportedSearch = errors.New("indexer does not support this search")

// CollectionSearcher searches one configured source without registering media.
// Pass an empty cursor for the first page. Subsequent cursors are opaque and
// valid only for the same source and query.
type CollectionSearcher interface {
	SearchCollections(ctx context.Context, query domain.CollectionSearchQuery, cursor string, limit int) (CollectionSearchPage, error)
}

type CollectionSearchPage struct {
	// A provider may reuse a session-local collection ID across indexers or
	// pages when it has verified that the offers represent the same content.
	Collections []domain.DiscoveredCollection
	NextCursor  string // Empty when the source has no further results.
}

// IndexerSearchProvider owns the private offer data for one search. A caller
// can discard it together with the results without global cache eviction.
type IndexerSearchProvider interface {
	ForIndexer(connection DiscoveryConnection, key string, managed bool, indexer IndexerStatus) CollectionSearcher
}

// SearchError carries only a safe failure category, never an upstream URL.
type SearchError struct {
	State DiscoveryState
}

func (e SearchError) Error() string { return "indexer search: " + string(e.State) }

// TorrentOfferStats contains only display and filtering fields. A missing
// measurement is distinct from zero seeders or a known non-freeleech offer.
type TorrentOfferStats struct {
	Format    string
	Seeders   *int64
	Freeleech *bool
}

// TorrentStatsReader is an optional capability of a session's provider.
// Looking up a result must not trigger network access.
type TorrentStatsReader interface {
	TorrentStats(domain.OfferRef) TorrentOfferStats
}
