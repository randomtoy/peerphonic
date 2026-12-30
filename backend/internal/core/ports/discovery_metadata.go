package ports

import (
	"context"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

const MaxTorrentMetadataBytes = 16 << 20

var (
	ErrUnsafeMetadataLocation = errors.New("untrusted torrent metadata location")
	ErrMetadataTooLarge       = errors.New("torrent metadata exceeds size limit")
	ErrInvalidMetadata        = errors.New("invalid torrent metadata")
	ErrMetadataMismatch       = errors.New("torrent metadata does not match selected offer")
)

// OfferMetadata is server-only. A magnet requires a separate, explicit
// request before a peer connection can be opened.
type OfferMetadata struct {
	Torrent   []byte `json:"-"`
	MagnetURI string `json:"-"`
}

// OfferMetadataResolver retrieves only a previously discovered offer.
// Retrieval locations remain private to the session's provider.
type OfferMetadataResolver interface {
	ResolveMetadata(ctx context.Context, ref domain.OfferRef, conn DiscoveryConnection, key string, managed bool) (OfferMetadata, error)
}
