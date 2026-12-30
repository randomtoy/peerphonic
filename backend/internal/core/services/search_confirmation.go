package services

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

var (
	ErrStalePreview       = errors.New("preview is missing or superseded")
	ErrPreviewChanged     = errors.New("reviewed metadata changed")
	ErrPreviewContentKind = errors.New("invalid or missing preview content type")
)

// ConfirmPreview validates the latest completed preview in the caller's
// session. Nothing is imported or persisted by this operation.
func (m *SearchSessions) ConfirmPreview(ctx context.Context, actor domain.User, searchID, resultID, offerID, previewID string, kind domain.ContentKind) (MetadataReceipt, error) {
	return m.metadata(ctx, actor, searchID, resultID, offerID, metadataRequest{
		action: confirmPreview, previewID: previewID, contentKind: kind,
	})
}

// Called with the session's metadata gate held. Work on a copy until the
// settings version and request lifetime have been checked again.
func (m *SearchSessions) confirm(ctx context.Context, search *CollectionSearch, current ports.DiscoverySettingsRecord, offer domain.SourceOffer, request metadataRequest, selected *preparedOffer) error {
	if selected.id != offer.ID || request.previewID == "" || selected.previewID != request.previewID {
		return ErrStalePreview
	}
	kind := selected.contentKind
	if kind == domain.ContentUnknown {
		kind = request.contentKind
	}
	if (kind != domain.ContentMusic && kind != domain.ContentAudiobook) || (request.contentKind != "" && request.contentKind != kind) {
		return ErrPreviewContentKind
	}

	// Re-resolve the original offer, including proxy redirects. A magnet's
	// payload was already checked against its hash when fetched from peers.
	// Confirmation never starts a second peer exchange.
	fresh, err := m.loadOffer(ctx, search, current, offer.Ref)
	if err != nil {
		if errors.Is(err, ports.ErrMetadataMismatch) || errors.Is(err, ports.ErrInvalidMetadata) ||
			errors.Is(err, ports.ErrMetadataTooLarge) || errors.Is(err, ports.ErrUnsafeMetadataLocation) {
			return ErrPreviewChanged
		}
		return err
	}
	if fresh.MagnetURI != selected.data.MagnetURI || len(selected.data.Torrent) == 0 ||
		sha256.Sum256(selected.data.Torrent) != selected.digest {
		return ErrPreviewChanged
	}
	if fresh.MagnetURI == "" && sha256.Sum256(fresh.Torrent) != selected.digest {
		return ErrPreviewChanged
	}
	selected.contentKind = kind
	selected.confirmed = true
	return nil
}
