package domain

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type ContentKind string

const (
	ContentUnknown   ContentKind = "unknown"
	ContentMusic     ContentKind = "music"
	ContentAudiobook ContentKind = "audiobook"
)

type CollectionKind string

const (
	CollectionUnknown          CollectionKind = "unknown"
	CollectionAlbum            CollectionKind = "album"
	CollectionSingle           CollectionKind = "single"
	CollectionCompilation      CollectionKind = "compilation"
	CollectionDiscography      CollectionKind = "discography"
	CollectionBook             CollectionKind = "book"
	CollectionBookSeries       CollectionKind = "book_series"
	CollectionAuthorCollection CollectionKind = "author_collection"
)

// CollectionMetadata contains provisional hints from search, before any tracks
// or canonical releases have been identified.
type CollectionMetadata struct {
	Title          string
	ContentKind    ContentKind
	CollectionKind CollectionKind
	Artist         string
	Album          string
	Author         string
	Series         string
	Year           int
}

// OfferRef identifies a retrieval option within one configured indexer.
// Method is provider-defined. Key is an opaque handle to adapter-owned data.
type OfferRef struct {
	Provider     string
	ConnectionID string
	IndexerID    string
	Method       string
	Key          string `json:"-"`
}

func (ref OfferRef) complete() bool {
	for _, value := range []string{ref.Provider, ref.ConnectionID, ref.IndexerID, ref.Method, ref.Key} {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

type SourceOffer struct {
	// ID is assigned when this offer is published in a search session.
	ID          string
	Ref         OfferRef
	IndexerName string
	Title       string
	SizeBytes   *int64
	PublishedAt *time.Time
}

// DiscoveredCollection belongs to a search session. Its ID is temporary and
// carries no catalog identity, even when titles and sources match.
type DiscoveredCollection struct {
	ID string
	CollectionMetadata
	Offers []SourceOffer
}

func NewDiscoveredCollection(metadata CollectionMetadata, offers ...SourceOffer) (DiscoveredCollection, error) {
	if metadata.ContentKind == "" {
		metadata.ContentKind = ContentUnknown
	}
	if metadata.CollectionKind == "" {
		metadata.CollectionKind = CollectionUnknown
	}
	if !metadata.CollectionKind.CompatibleWith(metadata.ContentKind) {
		return DiscoveredCollection{}, fmt.Errorf("invalid discovery classification: %q, %q", metadata.ContentKind, metadata.CollectionKind)
	}
	if len(offers) == 0 {
		return DiscoveredCollection{}, errors.New("discovered collection requires a source offer")
	}
	for i, offer := range offers {
		if !offer.Ref.complete() {
			return DiscoveredCollection{}, fmt.Errorf("source offer %d: incomplete retrieval reference", i)
		}
	}
	return DiscoveredCollection{
		ID:                 rand.Text(),
		CollectionMetadata: metadata,
		Offers:             slices.Clone(offers),
	}, nil
}

func (kind CollectionKind) CompatibleWith(content ContentKind) bool {
	switch kind {
	case CollectionUnknown:
		return content == ContentUnknown || content == ContentMusic || content == ContentAudiobook
	case CollectionAlbum, CollectionSingle, CollectionCompilation, CollectionDiscography:
		return content == ContentUnknown || content == ContentMusic
	case CollectionBook, CollectionBookSeries, CollectionAuthorCollection:
		return content == ContentUnknown || content == ContentAudiobook
	default:
		return false
	}
}
