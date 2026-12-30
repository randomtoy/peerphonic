package services

import (
	"context"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// Keep at most one selected payload per session. Raw bytes and magnet
// addresses are private inputs to subsequent preview and import operations.
type preparedOffer struct {
	id   string
	data ports.OfferMetadata
}

type MetadataReceipt struct {
	ResultID  string `json:"resultId"`
	OfferID   string `json:"offerId"`
	Kind      string `json:"kind"`
	SizeBytes int    `json:"sizeBytes,omitempty"`
}

// PrepareMetadata selects by public IDs only. The caller cannot supply a
// location, credentials, a provider handle or a position in a sorted page.
func (m *SearchSessions) PrepareMetadata(ctx context.Context, actor domain.User, searchID, resultID, offerID string) (MetadataReceipt, error) {
	m.mu.Lock()
	s, err := m.owned(actor, searchID)
	if err != nil {
		m.mu.Unlock()
		return MetadataReceipt{}, err
	}
	offer, ok := s.findOffer(resultID, offerID)
	if !ok {
		m.mu.Unlock()
		return MetadataReceipt{}, ports.ErrNotFound
	}
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()

	// The batch may already be finished. The request, session expiry and
	// application shutdown independently bound this operation.
	ctx, cancel := context.WithDeadline(ctx, s.expiresAt)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	select {
	case s.metadataGate <- struct{}{}:
		defer func() { <-s.metadataGate }()
	case <-ctx.Done():
		return MetadataReceipt{}, ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		return MetadataReceipt{}, err
	}
	settings := s.search.settings
	current, err := settings.store.DiscoverySettings(ctx)
	if err != nil {
		return MetadataReceipt{}, err
	}
	if current.Version != s.settingsVersion {
		return MetadataReceipt{}, ports.ErrDiscoverySettingsConflict
	}
	if s.prepared.id != offer.ID {
		resolver, ok := s.search.provider.(ports.OfferMetadataResolver)
		if !ok {
			return MetadataReceipt{}, ports.ErrUnsupportedSearch
		}
		conn, key, err := settings.resolve(current, offer.Ref.ConnectionID)
		if err != nil {
			return MetadataReceipt{}, err
		}
		data, err := m.resolveMetadata(ctx, resolver, offer.Ref, conn, key)
		if err != nil {
			return MetadataReceipt{}, err
		}
		// A settings change while the request was in flight invalidates the
		// old download address, even if the connection ID was reused.
		latest, err := settings.Settings(ctx, actor)
		if err != nil {
			return MetadataReceipt{}, err
		}
		if latest.Version != s.settingsVersion {
			return MetadataReceipt{}, ports.ErrDiscoverySettingsConflict
		}
		if err := ctx.Err(); err != nil {
			return MetadataReceipt{}, err
		}
		s.prepared = preparedOffer{id: offer.ID, data: data}
	}
	receipt := MetadataReceipt{ResultID: resultID, OfferID: offer.ID, Kind: "torrent", SizeBytes: len(s.prepared.data.Torrent)}
	if s.prepared.data.MagnetURI != "" {
		receipt.Kind = "magnet"
	}
	return receipt, nil
}

func (s *searchSession) findOffer(resultID, offerID string) (domain.SourceOffer, bool) {
	if index, ok := s.positions[resultID]; ok {
		for _, offer := range s.results[index].Offers {
			if offer.ID == offerID {
				return offer, true
			}
		}
	}
	return domain.SourceOffer{}, false
}

func (m *SearchSessions) resolveMetadata(ctx context.Context, resolver ports.OfferMetadataResolver, ref domain.OfferRef, conn ports.DiscoveryConnection, key string) (ports.OfferMetadata, error) {
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	case <-ctx.Done():
		return ports.OfferMetadata{}, ctx.Err()
	}
	return resolver.ResolveMetadata(ctx, ref, conn, key, conn.ID == ManagedJackettID)
}
