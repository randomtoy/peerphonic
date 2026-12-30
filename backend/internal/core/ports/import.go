package ports

import (
	"context"
	"errors"
	"io"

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

type SourceURIImporter interface {
	ImportURI(ctx context.Context, uri string, review *SourceReview) (domain.SourceImport, error)
	SourceImports(ctx context.Context) ([]domain.SourceImport, error)
}
