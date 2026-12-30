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
	PossibleMatches    int            `json:"possibleMatches"`
	MatchesUnavailable bool           `json:"matchesUnavailable,omitempty"`
	Tracks             int            `json:"tracks"`
	Files              int            `json:"files"`
	TotalBytes         int64          `json:"totalBytes"`
	Albums             []PreviewAlbum `json:"albums"`
	SkippedFiles       []PreviewFile  `json:"skippedFiles,omitempty"`
}

// Album and disc totals include audio only. Non-audio files are listed once
// for the entire selection, even when shared between multiple discs.
type PreviewAlbum struct {
	Artist    string        `json:"artist"`
	Title     string        `json:"title"`
	SizeBytes int64         `json:"sizeBytes"`
	Discs     []PreviewDisc `json:"discs"`
}

type PreviewDisc struct {
	Number    int            `json:"number"`
	SizeBytes int64          `json:"sizeBytes"`
	Tracks    []PreviewTrack `json:"tracks"`
}

type PreviewTrack struct {
	PossibleMatch bool   `json:"possibleMatch,omitempty"`
	Number        int    `json:"number"`
	Title         string `json:"title"`
	Format        string `json:"format"`
	SizeBytes     int64  `json:"sizeBytes"`
}

type PreviewFile struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	Reason    string `json:"reason"`
}

type TorrentPreviewer interface {
	FetchMagnetMetadata(context.Context, string) ([]byte, error)
	PreviewTorrent([]byte) (TorrentPreview, error)
}
