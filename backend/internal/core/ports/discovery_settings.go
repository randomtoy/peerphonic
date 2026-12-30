package ports

import (
	"context"
	"errors"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

var ErrDiscoverySettingsConflict = errors.New("discovery settings have changed")

// Indexer IDs are local to a connection. An empty selection uses the
// connection's defaults. Smaller priorities are searched first.
type IndexerSelection struct {
	ID         string `json:"id"`
	Priority   int    `json:"priority"`
	Categories []int  `json:"categories,omitempty"`
}

type DiscoveryConnection struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Provider       string             `json:"provider"`
	URL            string             `json:"url"`
	TimeoutSeconds int                `json:"timeoutSeconds"`
	Disabled       bool               `json:"disabled,omitempty"`
	Indexers       []IndexerSelection `json:"indexers,omitempty"`
}

type DiscoveryFilters struct {
	Scope          domain.CollectionSearchScope `json:"scope,omitempty"`
	CollectionKind domain.CollectionKind        `json:"collectionKind,omitempty"`
	Formats        []string                     `json:"formats,omitempty"`
	MinSizeBytes   int64                        `json:"minSizeBytes,omitempty"`
	MaxSizeBytes   int64                        `json:"maxSizeBytes,omitempty"`
	FromYear       int                          `json:"fromYear,omitempty"`
	ToYear         int                          `json:"toYear,omitempty"`
	MinSeeders     int                          `json:"minSeeders,omitempty"`
	FreeleechOnly  bool                         `json:"freeleechOnly,omitempty"`
}

// DiscoverySettingsRecord is an atomic snapshot. Only external connections
// have persisted credentials. The managed server is configured at deployment.
type DiscoverySettingsRecord struct {
	Version         int64                 `json:"-"`
	Connections     []DiscoveryConnection `json:"connections"`
	EncryptedKeys   map[string][]byte     `json:"encryptedKeys"`
	JackettIndexers []IndexerSelection    `json:"jackettIndexers,omitempty"`
	Filters         DiscoveryFilters      `json:"filters"`
}

type DiscoverySettingsStore interface {
	DiscoverySettings(ctx context.Context) (DiscoverySettingsRecord, error)
	// SaveDiscoverySettings replaces the matching version and increments it.
	SaveDiscoverySettings(ctx context.Context, settings DiscoverySettingsRecord) error
}

type DiscoveryKeyCodec interface {
	SealAPIKey(connectionID, endpoint, key string) ([]byte, error)
	OpenAPIKey(connectionID, endpoint string, encrypted []byte) (string, error)
}
