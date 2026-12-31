package ports

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

// ErrImportRegistration means metadata was saved but the catalog could not be verified.
var ErrImportRegistration = errors.New("could not verify imported sources in the catalog")

type SourceImportResult struct {
	// JobID is set when the metadata was accepted for a deferred scan.
	JobID    string
	SourceID string
	Name     string
	Tracks   int
	Warnings int
}

type SourceImporter interface {
	Import(ctx context.Context, source io.Reader, kind domain.ContentKind) (SourceImportResult, error)
}

// SourceReview binds deferred retrieval to already reviewed metadata.
// Manual URI imports have no review.
type SourceReview struct {
	ContentKind domain.ContentKind `json:"contentKind"`
	Digest      [32]byte           `json:"digest"`
}

var ErrImportChanged = errors.New("import changed, refresh its status")

type SourceURIImporter interface {
	ImportURI(ctx context.Context, uri string, review *SourceReview) (domain.SourceImport, error)
}

type SourceImportManager interface {
	SourceURIImporter
	RetrySourceImport(ctx context.Context, id string, updatedAt time.Time, from domain.SourceImportState) (domain.SourceImport, error)
	SourceImports(ctx context.Context) ([]domain.SourceImport, error)
}

const MaxTorrentMetadataBytes = 16 << 20

var (
	ErrUnsafeMetadataPath = errors.New("unsafe torrent file path")
	ErrNoAudioFiles       = errors.New("torrent contains no supported audio files")
	ErrMetadataTooLarge   = errors.New("torrent metadata exceeds size limit")
	ErrInvalidMetadata    = errors.New("invalid torrent metadata")
	ErrMetadataMismatch   = errors.New("torrent metadata does not match selected offer")
)
