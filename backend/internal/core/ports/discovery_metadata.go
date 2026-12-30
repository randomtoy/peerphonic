package ports

import (
	"context"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

const MaxTorrentMetadataBytes = 16 << 20

var (
	ErrUnsafeMetadataPath     = errors.New("unsafe torrent file path")
	ErrNoAudioFiles           = errors.New("torrent contains no supported audio files")
	ErrPeersUnavailable       = errors.New("peers did not provide metadata")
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

// TorrentPreview describes a selection without exposing provider references.
type TorrentPreview struct {
	Tracks     int   `json:"tracks"`
	Files      int   `json:"files"`
	TotalBytes int64 `json:"totalBytes"`
}

type TorrentPreviewer interface {
	FetchMagnetMetadata(context.Context, string) ([]byte, error)
	PreviewTorrent([]byte) (TorrentPreview, error)
}
