package ports

import (
	"context"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

// CollectionSearcher searches one configured source without registering media.
// Pass an empty cursor for the first page. Subsequent cursors are opaque and
// valid only for the same source and query.
type CollectionSearcher interface {
	SearchCollections(ctx context.Context, query domain.CollectionSearchQuery, cursor string, limit int) (CollectionSearchPage, error)
}

type CollectionSearchPage struct {
	Collections []domain.DiscoveredCollection
	NextCursor  string // Empty when the source has no further results.
}
