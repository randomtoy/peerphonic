package ports

import (
	"context"
	"time"
)

type DiscoveryState string

const (
	DiscoveryUnknown         DiscoveryState = "unknown"
	DiscoveryDisabled        DiscoveryState = "disabled"
	DiscoveryAvailable       DiscoveryState = "available"
	DiscoveryUnavailable     DiscoveryState = "unavailable"
	DiscoveryDenied          DiscoveryState = "denied"
	DiscoveryRateLimited     DiscoveryState = "rate_limited"
	DiscoveryTimeout         DiscoveryState = "timeout"
	DiscoveryInvalidResponse DiscoveryState = "invalid_response"
)

type DiscoveryStatus struct {
	ConnectionID  string          `json:"connectionId"`
	Server        DiscoveryState  `json:"server"`
	Authorization DiscoveryState  `json:"authorization"`
	Checking      bool            `json:"checking"`
	CheckedAt     *time.Time      `json:"checkedAt,omitempty"`
	Indexers      []IndexerStatus `json:"indexers"`
}

// A capability response describes the indexer API. It does not establish
// that the upstream tracker is reachable.
type IndexerStatus struct {
	ID           string               `json:"id"`
	State        DiscoveryState       `json:"state"`
	Tracker      DiscoveryState       `json:"tracker"`
	Capabilities *IndexerCapabilities `json:"capabilities,omitempty"`
}

type IndexerCapabilities struct {
	MaxResults int   `json:"maxResults,omitempty"`
	Text       bool  `json:"text"`
	Music      bool  `json:"music"`
	MusicQuery bool  `json:"musicQuery"`
	Artist     bool  `json:"artist"`
	Album      bool  `json:"album"`
	Book       bool  `json:"book"`
	BookQuery  bool  `json:"bookQuery"`
	Author     bool  `json:"author"`
	Title      bool  `json:"title"`
	Categories []int `json:"categories"`
}

type DiscoveryProbeOptions struct {
	Managed bool
	// Reuse successful capabilities when retrying a partial outage.
	Cached map[string]IndexerStatus
	// Publish the selection before reporting each capability result.
	// Individual results may arrive concurrently, in any order.
	OnSelection func([]IndexerSelection)
	OnIndexer   func(int, IndexerStatus)
}

// DiscoveryProbe reports sanitized outcomes, including partial failures.
// Managed connections may additionally use the private sidecar API.
type DiscoveryProbe interface {
	Check(ctx context.Context, connection DiscoveryConnection, key string, options DiscoveryProbeOptions) DiscoveryStatus
}
