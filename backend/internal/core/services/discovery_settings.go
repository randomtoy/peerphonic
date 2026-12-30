package services

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const ManagedJackettID = "managed-jackett"

type ManagedJackett struct {
	Admin          ports.RuTrackerAdmin
	URL            string
	TimeoutSeconds int
	Key            func() (string, error)
}

type DiscoverySettingsService struct {
	store   ports.DiscoverySettingsStore
	codec   ports.DiscoveryKeyCodec
	managed *ManagedJackett
	checks  *DiscoveryChecks
	setup   trackerSetup
}

func NewDiscoverySettingsService(
	store ports.DiscoverySettingsStore, codec ports.DiscoveryKeyCodec, managed *ManagedJackett, checks *DiscoveryChecks,
) *DiscoverySettingsService {
	return &DiscoverySettingsService{store: store, codec: codec, managed: managed, checks: checks}
}

// DiscoverySettings is safe to return to a source manager. Neither encrypted
// keys nor the managed server's internal address are part of the response.
type DiscoverySettings struct {
	Version         int64                       `json:"version"`
	JackettEnabled  bool                        `json:"jackettEnabled"`
	JackettIndexers []ports.IndexerSelection    `json:"jackettIndexers"`
	Connections     []ports.DiscoveryConnection `json:"connections"`
	Filters         ports.DiscoveryFilters      `json:"filters"`
}

type DiscoverySettingsUpdate struct {
	Version         int64                       `json:"version"`
	JackettIndexers []ports.IndexerSelection    `json:"jackettIndexers"`
	Connections     []DiscoveryConnectionUpdate `json:"connections"`
	Filters         ports.DiscoveryFilters      `json:"filters"`
}

type DiscoveryConnectionUpdate struct {
	ports.DiscoveryConnection
	APIKey *string `json:"apiKey,omitempty"`
}

func (s *DiscoverySettingsService) view(record ports.DiscoverySettingsRecord) DiscoverySettings {
	return DiscoverySettings{
		Version: record.Version, JackettEnabled: s.managed != nil, JackettIndexers: record.JackettIndexers,
		Connections: record.Connections, Filters: record.Filters,
	}
}

func (s *DiscoverySettingsService) Settings(ctx context.Context, actor domain.User) (DiscoverySettings, error) {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return DiscoverySettings{}, ports.ErrForbidden
	}
	record, err := s.store.DiscoverySettings(ctx)
	if err != nil {
		return DiscoverySettings{}, err
	}
	return s.view(record), nil
}

func (s *DiscoverySettingsService) Update(ctx context.Context, actor domain.User, update DiscoverySettingsUpdate) (DiscoverySettings, error) {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return DiscoverySettings{}, ports.ErrForbidden
	}
	if update.Connections == nil || !validIndexers(update.JackettIndexers) || !validDiscoveryFilters(update.Filters) {
		return DiscoverySettings{}, fmt.Errorf("%w: check connections, indexers and filters", ErrInvalidSettings)
	}
	current, err := s.store.DiscoverySettings(ctx)
	if err != nil {
		return DiscoverySettings{}, err
	}
	if current.Version != update.Version {
		return DiscoverySettings{}, ports.ErrDiscoverySettingsConflict
	}
	previous := make(map[string]ports.DiscoveryConnection, len(current.Connections))
	for _, connection := range current.Connections {
		previous[connection.ID] = connection
	}
	next := ports.DiscoverySettingsRecord{
		Version: current.Version, JackettIndexers: update.JackettIndexers, Filters: update.Filters,
		Connections:   make([]ports.DiscoveryConnection, 0, len(update.Connections)),
		EncryptedKeys: make(map[string][]byte, len(update.Connections)),
	}
	for i, input := range update.Connections {
		c := input.DiscoveryConnection
		c.Name = strings.TrimSpace(c.Name)
		if c.Name == "" || (c.Provider != "jackett" && c.Provider != "prowlarr") ||
			!domain.ValidDiscoveryURL(c.URL) || c.TimeoutSeconds < 1 || c.TimeoutSeconds > 300 || !validIndexers(c.Indexers) {
			return DiscoverySettings{}, fmt.Errorf("%w: invalid connection %d", ErrInvalidSettings, i)
		}
		old, exists := previous[c.ID]
		if c.ID == "" {
			c.ID = rand.Text()
		} else if !exists {
			return DiscoverySettings{}, fmt.Errorf("%w: unknown or repeated connection ID", ErrInvalidSettings)
		}
		delete(previous, c.ID)
		if input.APIKey == nil {
			if !exists || old.URL != c.URL || old.Provider != c.Provider || len(current.EncryptedKeys[c.ID]) == 0 {
				return DiscoverySettings{}, fmt.Errorf("%w: API key required for connection %d", ErrInvalidSettings, i)
			}
			next.EncryptedKeys[c.ID] = current.EncryptedKeys[c.ID]
		} else {
			key := strings.TrimSpace(*input.APIKey)
			if key == "" || strings.ContainsAny(key, "\r\n") {
				return DiscoverySettings{}, fmt.Errorf("%w: invalid API key for connection %d", ErrInvalidSettings, i)
			}
			sealed, err := s.codec.SealAPIKey(c.ID, c.URL, key)
			if err != nil {
				return DiscoverySettings{}, fmt.Errorf("protect discovery credential: %w", err)
			}
			next.EncryptedKeys[c.ID] = sealed
		}
		next.Connections = append(next.Connections, c)
	}
	if s.checks != nil {
		s.checks.mu.Lock()
		defer s.checks.mu.Unlock()
	}
	if err := s.store.SaveDiscoverySettings(ctx, next); err != nil {
		return DiscoverySettings{}, err
	}
	next.Version++
	if s.checks != nil {
		s.refreshChanged(current, next)
	}
	return s.view(next), nil
}

// ResolveConnection reads the current settings for a server-side request.
// A caller can only select a saved ID, never a destination for an existing key.
func (s *DiscoverySettingsService) ResolveConnection(ctx context.Context, actor domain.User, id string) (ports.DiscoveryConnection, string, error) {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return ports.DiscoveryConnection{}, "", ports.ErrForbidden
	}
	record, err := s.store.DiscoverySettings(ctx)
	if err != nil {
		return ports.DiscoveryConnection{}, "", err
	}
	return s.resolve(record, id)
}

func (s *DiscoverySettingsService) resolve(record ports.DiscoverySettingsRecord, id string) (ports.DiscoveryConnection, string, error) {
	if id == ManagedJackettID && s.managed != nil {
		key, err := s.managed.Key()
		if err != nil {
			return ports.DiscoveryConnection{}, "", err
		}
		return ports.DiscoveryConnection{
			ID: id, Name: "Jackett", Provider: "jackett", URL: s.managed.URL,
			TimeoutSeconds: s.managed.TimeoutSeconds, Indexers: record.JackettIndexers,
		}, key, nil
	}
	for _, c := range record.Connections {
		if c.ID == id && !c.Disabled {
			key, err := s.codec.OpenAPIKey(id, c.URL, record.EncryptedKeys[id])
			if err != nil {
				return ports.DiscoveryConnection{}, "", fmt.Errorf("open discovery credential: %w", err)
			}
			return c, key, nil
		}
	}
	return ports.DiscoveryConnection{}, "", ports.ErrNotFound
}

func validIndexers(indexers []ports.IndexerSelection) bool {
	seen := make(map[string]bool, len(indexers))
	for _, indexer := range indexers {
		if indexer.ID == "" || strings.TrimSpace(indexer.ID) != indexer.ID || seen[indexer.ID] || indexer.Priority < 0 {
			return false
		}
		seen[indexer.ID] = true
		for _, category := range indexer.Categories {
			if category < 1 {
				return false
			}
		}
	}
	return true
}

func validDiscoveryFilters(f ports.DiscoveryFilters) bool {
	if f.Scope != "" && f.Scope != domain.SearchAllCollections && f.Scope != domain.SearchMusic && f.Scope != domain.SearchAudiobooks {
		return false
	}
	if f.CollectionKind != "" && !f.CollectionKind.CompatibleWith(domain.ContentUnknown) {
		return false
	}
	for _, format := range f.Formats {
		if strings.TrimSpace(format) == "" {
			return false
		}
	}
	return f.MinSeeders >= 0 && f.MinSizeBytes >= 0 && (f.MaxSizeBytes == 0 || f.MaxSizeBytes >= f.MinSizeBytes) &&
		f.FromYear >= 0 && (f.ToYear == 0 || f.ToYear >= f.FromYear)
}
