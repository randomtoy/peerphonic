package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

var ErrPreviewUnconfirmed = errors.New("confirm the reviewed offer before importing")

type DiscoveryImporters struct {
	Files ports.SourceImporter
	URIs  ports.SourceURIImporter
}

type DiscoveryImport struct {
	SourceID string                   `json:"sourceId,omitempty"`
	JobID    string                   `json:"jobId,omitempty"`
	State    domain.SourceImportState `json:"state"`
	Tracks   int                      `json:"tracks"`
	Warnings int                      `json:"warnings,omitempty"`
}

func (m *SearchSessions) ImportPreview(ctx context.Context, actor domain.User, searchID, resultID, offerID, previewID string) (MetadataReceipt, error) {
	return m.metadata(ctx, actor, searchID, resultID, offerID, metadataRequest{action: importPreview, previewID: previewID})
}

// The session gate covers validation and handoff. No new indexer response
// or client-supplied payload can replace the bytes reviewed by this user.
func (m *SearchSessions) importSelection(ctx context.Context, s *searchSession, resultID, offerID, previewID string) (MetadataReceipt, error) {
	// A lost response can be retried even after the caller previews another
	// offer. The session gate serializes concurrent submissions of one ID.
	if previous, ok := s.imports[previewID]; ok {
		if previous.ResultID != resultID || previous.OfferID != offerID {
			return MetadataReceipt{}, ErrStalePreview
		}
		result := *previous.Import
		previous.Import = &result
		return previous, nil
	}
	sel := s.prepared
	if sel.id != offerID || previewID == "" || sel.previewID != previewID {
		return MetadataReceipt{}, ErrStalePreview
	}
	if !sel.confirmed {
		return MetadataReceipt{}, ErrPreviewUnconfirmed
	}
	if err := ctx.Err(); err != nil {
		return MetadataReceipt{}, err
	}
	receipt := MetadataReceipt{
		ResultID: resultID, OfferID: offerID, PreviewID: previewID, Confirmed: true,
		ContentKind: sel.contentKind, Kind: "torrent",
	}
	if sel.data.MagnetURI != "" {
		receipt.Kind = "magnet"
	}
	if len(sel.data.Torrent) > 0 && sha256.Sum256(sel.data.Torrent) != sel.digest {
		s.prepared = preparedOffer{}
		return MetadataReceipt{}, ErrPreviewChanged
	}
	if m.resultKind(s, resultID) != sel.listedKind {
		return MetadataReceipt{}, ErrStalePreview
	}
	switch {
	case len(sel.data.Torrent) > 0:
		if m.importers.Files == nil {
			return MetadataReceipt{}, ports.ErrUnsupportedSearch
		}
		result, err := m.importers.Files.Import(ctx, bytes.NewReader(sel.data.Torrent), sel.contentKind)
		if err != nil {
			return MetadataReceipt{}, err
		}
		state := domain.SourceImportStateReady
		if result.JobID != "" {
			state = domain.SourceImportStateScanning
		}
		receipt.Import = &DiscoveryImport{SourceID: result.SourceID, JobID: result.JobID, Tracks: result.Tracks, Warnings: result.Warnings, State: state}
	case sel.data.MagnetURI != "":
		if m.importers.URIs == nil {
			return MetadataReceipt{}, ports.ErrUnsupportedSearch
		}
		job, err := m.importers.URIs.ImportURI(ctx, sel.data.MagnetURI, &ports.SourceReview{ContentKind: sel.contentKind, Digest: sel.digest})
		if err != nil {
			return MetadataReceipt{}, err
		}
		receipt.Import = &DiscoveryImport{SourceID: job.SourceID, JobID: job.ID, Tracks: job.Tracks, Warnings: job.Warnings, State: job.State}
	default:
		return MetadataReceipt{}, ErrStalePreview
	}
	if s.imports == nil {
		s.imports = make(map[string]MetadataReceipt)
	}
	s.imports[previewID] = receipt
	s.prepared = preparedOffer{}
	result := *receipt.Import
	receipt.Import = &result
	return receipt, nil
}
