package services

import (
	"context"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// CollectionSearch binds one query and its provider-owned offers to an actor.
// The caller chooses when to request each indexer and its next page.
type CollectionSearch struct {
	settings *DiscoverySettingsService
	provider ports.IndexerSearchProvider
	actor    domain.User
	query    domain.CollectionSearchQuery
}

func NewCollectionSearch(settings *DiscoverySettingsService, provider ports.IndexerSearchProvider,
	actor domain.User, query domain.CollectionSearchQuery) (*CollectionSearch, error) {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return nil, ports.ErrForbidden
	}
	query, err := query.Normalize()
	if err != nil {
		return nil, err
	}
	return &CollectionSearch{settings: settings, provider: provider, actor: actor, query: query}, nil
}

func (s *CollectionSearch) SearchIndexer(ctx context.Context, version int64, connectionID, indexerID, cursor string, limit int) (ports.CollectionSearchPage, error) {
	var empty ports.CollectionSearchPage
	snapshot, err := s.settings.checkConnection(ctx, s.actor, connectionID, false, &version, indexerID)
	if err != nil {
		return empty, err
	}
	indexer, err := searchableIndexer(snapshot, indexerID)
	if err != nil {
		return empty, err
	}
	record, err := s.settings.store.DiscoverySettings(ctx)
	if err != nil {
		return empty, err
	}
	if record.Version != version {
		return empty, ports.ErrDiscoverySettingsConflict
	}
	conn, key, err := s.settings.resolve(record, connectionID)
	if err != nil {
		return empty, err
	}
	checks := s.settings.checks
	// A settings update between probing and loading credentials must never
	// pair a new endpoint with an old selection of indexers.
	if !checks.current(snapshot) {
		return empty, ports.ErrDiscoverySettingsConflict
	}
	source := s.provider.ForIndexer(conn, key, connectionID == ManagedJackettID, indexer)
	page, err := source.SearchCollections(ctx, s.query, cursor, limit)
	if err != nil {
		var failure ports.SearchError
		if errors.As(err, &failure) {
			checks.ObserveSearch(snapshot, indexerID, failure.State)
		}
		return empty, err
	}
	if !checks.current(snapshot) {
		return empty, ports.ErrDiscoverySettingsConflict
	}
	checks.ObserveSearch(snapshot, indexerID, ports.DiscoveryAvailable)
	return page, nil
}

func (m *DiscoveryChecks) current(snapshot ports.DiscoveryStatus) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := m.entries[snapshot.ConnectionID]
	return entry != nil && entry.status.CheckedAt == snapshot.CheckedAt
}

func searchableIndexer(snapshot ports.DiscoveryStatus, id string) (ports.IndexerStatus, error) {
	for _, indexer := range snapshot.Indexers {
		if indexer.ID != id {
			continue
		}
		if indexer.State != ports.DiscoveryAvailable {
			return ports.IndexerStatus{}, ports.SearchError{State: indexer.State}
		}
		if indexer.Capabilities == nil {
			return ports.IndexerStatus{}, ports.ErrUnsupportedSearch
		}
		return indexer, nil
	}
	if snapshot.Authorization == ports.DiscoveryDenied || snapshot.Authorization == ports.DiscoveryUnavailable {
		return ports.IndexerStatus{}, ports.SearchError{State: snapshot.Authorization}
	}
	if snapshot.Server != ports.DiscoveryAvailable {
		return ports.IndexerStatus{}, ports.SearchError{State: snapshot.Server}
	}
	return ports.IndexerStatus{}, ports.ErrNotFound
}
