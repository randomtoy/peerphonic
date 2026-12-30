package services

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const peerMetadataTimeout = 45 * time.Second

var ErrPreviewSelection = errors.New("preview this magnet before contacting peers")

type metadataAction int

const (
	prepareOnly metadataAction = iota
	previewOffer
	previewWithPeers
	confirmPreview
	importPreview
)

type metadataRequest struct {
	action      metadataAction
	previewID   string
	contentKind domain.ContentKind
}

// Keep at most one selected payload per session. Raw bytes and magnet
// addresses are private inputs to subsequent preview and import operations.
type preparedOffer struct {
	id          string
	data        ports.OfferMetadata
	previewID   string
	digest      [sha256.Size]byte
	listedKind  domain.ContentKind // separate from the user's choice for an unknown result
	contentKind domain.ContentKind
	confirmed   bool
}

type MetadataReceipt struct {
	Import      *DiscoveryImport      `json:"import,omitempty"`
	PreviewID   string                `json:"previewId,omitempty"`
	ContentKind domain.ContentKind    `json:"contentKind,omitempty"`
	Confirmed   bool                  `json:"confirmed,omitempty"`
	ResultID    string                `json:"resultId"`
	OfferID     string                `json:"offerId"`
	Kind        string                `json:"kind"`
	SizeBytes   int                   `json:"sizeBytes,omitempty"`
	NeedsPeers  bool                  `json:"needsPeers,omitempty"`
	Preview     *ports.TorrentPreview `json:"preview,omitempty"`
}

// PrepareMetadata selects by public IDs only. The caller cannot supply a
// location, credentials, a provider handle or a position in a sorted page.
func (m *SearchSessions) PrepareMetadata(ctx context.Context, actor domain.User, searchID, resultID, offerID string) (MetadataReceipt, error) {
	return m.metadata(ctx, actor, searchID, resultID, offerID, metadataRequest{action: prepareOnly})
}

func (m *SearchSessions) Preview(ctx context.Context, actor domain.User, searchID, resultID, offerID string, fetchPeers bool) (MetadataReceipt, error) {
	action := previewOffer
	if fetchPeers {
		action = previewWithPeers
	}
	return m.metadata(ctx, actor, searchID, resultID, offerID, metadataRequest{action: action})
}

func (m *SearchSessions) metadata(ctx context.Context, actor domain.User, searchID, resultID, offerID string, request metadataRequest) (MetadataReceipt, error) {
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
	if request.action == importPreview {
		// Check the settings before handing off to the importer. Once it
		// commits a file, an unrelated settings change cannot undo that.
		return m.importSelection(ctx, s, resultID, offer.ID, request.previewID)
	}
	kind := m.resultKind(s, resultID)
	selected := s.prepared
	if request.action == confirmPreview && selected.listedKind != kind {
		return MetadataReceipt{}, ErrStalePreview
	}
	receipt, err := m.processSelection(ctx, s.search, current, resultID, offer, kind, request, &selected)
	if err != nil {
		if errors.Is(err, ErrPreviewChanged) {
			// A new preview must resolve the offer again.
			s.prepared = preparedOffer{}
		}
		return MetadataReceipt{}, err
	}
	// Do not publish metadata if the request expired or the selected
	// connection changed while waiting on the indexer or peers.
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
	if (receipt.Preview != nil || receipt.Confirmed) && m.resultKind(s, resultID) != kind {
		return MetadataReceipt{}, ErrStalePreview
	}
	s.prepared = selected
	receipt.SizeBytes = len(selected.data.Torrent)
	return receipt, nil
}

// Later pages can change the classification while metadata I/O is in flight.
func (m *SearchSessions) resultKind(s *searchSession, resultID string) domain.ContentKind {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cmp.Or(s.results[s.positions[resultID]].ContentKind, domain.ContentUnknown)
}

func (m *SearchSessions) processSelection(
	ctx context.Context, search *CollectionSearch, current ports.DiscoverySettingsRecord,
	resultID string, offer domain.SourceOffer, kind domain.ContentKind, request metadataRequest, selected *preparedOffer,
) (MetadataReceipt, error) {
	if request.action == previewWithPeers && (selected.id != offer.ID || selected.data.MagnetURI == "") {
		return MetadataReceipt{}, ErrPreviewSelection
	}
	receipt := MetadataReceipt{ResultID: resultID, OfferID: offer.ID, Kind: "torrent"}
	if request.action == confirmPreview {
		err := m.confirm(ctx, search, current, offer, request, selected)
		if err != nil {
			return MetadataReceipt{}, err
		}
		receipt.Confirmed = selected.confirmed
	} else if selected.id != offer.ID {
		data, err := m.loadOffer(ctx, search, current, offer.Ref)
		if err != nil {
			return MetadataReceipt{}, err
		}
		*selected = preparedOffer{id: offer.ID, data: data}
	}
	if selected.data.MagnetURI != "" {
		receipt.Kind = "magnet"
	}
	if request.action == previewOffer || request.action == previewWithPeers {
		summary, err := m.preview(ctx, &selected.data, request.action == previewWithPeers)
		if err != nil {
			return MetadataReceipt{}, err
		}
		receipt.Preview = summary
		receipt.NeedsPeers = summary == nil
		if receipt.Preview != nil {
			selected.previewID = rand.Text()
			selected.digest = sha256.Sum256(selected.data.Torrent)
			selected.listedKind = kind
			selected.contentKind = kind
			selected.confirmed = false
		}
	}
	if receipt.Preview != nil || receipt.Confirmed {
		receipt.PreviewID = selected.previewID
		receipt.ContentKind = selected.contentKind
	}
	return receipt, nil
}

// A nil summary without error is a magnet awaiting explicit consent.
func (m *SearchSessions) preview(ctx context.Context, data *ports.OfferMetadata, fetchPeers bool) (*ports.TorrentPreview, error) {
	if m.previewer == nil {
		return nil, ports.ErrUnsupportedSearch
	}
	if data.MagnetURI != "" && len(data.Torrent) == 0 {
		if !fetchPeers {
			return nil, nil
		}
		payload, err := m.peerMetadata(ctx, data.MagnetURI)
		if err != nil {
			return nil, err
		}
		data.Torrent = payload
	}
	summary, err := m.previewer.PreviewTorrent(data.Torrent)
	if err != nil {
		return nil, err
	}
	markPreviewMatches(ctx, m.catalog, &summary)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &summary, nil
}

func (m *SearchSessions) peerMetadata(ctx context.Context, uri string) ([]byte, error) {
	wait, cancel := context.WithTimeout(ctx, peerMetadataTimeout)
	defer cancel()
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	case <-wait.Done():
		return nil, wait.Err()
	}
	data, err := m.previewer.FetchMagnetMetadata(wait, uri)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if wait.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) {
		return nil, ports.ErrPeersUnavailable
	}
	return data, err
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

func (m *SearchSessions) loadOffer(ctx context.Context, search *CollectionSearch, current ports.DiscoverySettingsRecord, ref domain.OfferRef) (ports.OfferMetadata, error) {
	resolver, ok := search.provider.(ports.OfferMetadataResolver)
	if !ok {
		return ports.OfferMetadata{}, ports.ErrUnsupportedSearch
	}
	conn, key, err := search.settings.resolve(current, ref.ConnectionID)
	if err != nil {
		return ports.OfferMetadata{}, err
	}
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	case <-ctx.Done():
		return ports.OfferMetadata{}, ctx.Err()
	}
	return resolver.ResolveMetadata(ctx, ref, conn, key, conn.ID == ManagedJackettID)
}
