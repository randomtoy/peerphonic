package torznab

import (
	"context"
	"encoding/xml"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const parallelChecks = 4

var (
	jackettRoute  = regexp.MustCompile(`(?i)^(.*/api/v2\.0/indexers/)([^/]+)(/results/torznab(?:/api)?)/?$`)
	prowlarrRoute = regexp.MustCompile(`^(.*/)([0-9]+)(/api)/?$`)
	prowlarrAPI   = regexp.MustCompile(`^(.*/api/v1/indexer/)([0-9]+)(/newznab)/?$`)
	indexerID     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	numericID     = regexp.MustCompile(`^[0-9]+$`)
)

type route struct {
	endpoint string
	id       string
	prefix   string
	suffix   string
}

func endpointRoute(conn ports.DiscoveryConnection, managed bool) route {
	endpoint := conn.URL
	if managed {
		endpoint = strings.TrimRight(endpoint, "/") + "/api/v2.0/indexers/all/results/torznab/api"
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return route{}
	}
	parts := jackettRoute.FindStringSubmatch(u.EscapedPath())
	if conn.Provider == "prowlarr" {
		parts = prowlarrRoute.FindStringSubmatch(u.EscapedPath())
		if parts == nil {
			parts = prowlarrAPI.FindStringSubmatch(u.EscapedPath())
		}
	}
	if parts == nil {
		return route{endpoint: endpoint, id: "default"}
	}
	return route{endpoint: endpoint, id: parts[2], prefix: u.Scheme + "://" + u.Host + parts[1], suffix: parts[3]}
}

func (r route) forIndexer(id string, conn ports.DiscoveryConnection) string {
	if !indexerID.MatchString(id) || r.endpoint == "" {
		return ""
	}
	if id == r.id || (r.prefix == "" && len(conn.Indexers) == 1) {
		return r.endpoint
	}
	if r.prefix == "" || (conn.Provider == "prowlarr" && !numericID.MatchString(id)) {
		return ""
	}
	return r.prefix + id + r.suffix
}

func configuredIndexers(data []byte, key string) ([]ports.IndexerSelection, bool) {
	var list struct {
		XMLName xml.Name `xml:"indexers"`
		Items   []struct {
			ID         string `xml:"id,attr"`
			Configured bool   `xml:"configured,attr"`
		} `xml:"indexer"`
	}
	if xml.Unmarshal(data, &list) != nil || len(list.Items) > 256 {
		return nil, false
	}
	var selected []ports.IndexerSelection
	seen := map[string]bool{}
	for _, item := range list.Items {
		if item.Configured && indexerID.MatchString(item.ID) && !strings.Contains(item.ID, key) && !seen[item.ID] {
			selected = append(selected, ports.IndexerSelection{ID: item.ID})
			seen[item.ID] = true
		}
	}
	return selected, true
}

func (c *Client) Check(ctx context.Context, conn ports.DiscoveryConnection, key string, options ports.DiscoveryProbeOptions) ports.DiscoveryStatus {
	managed := options.Managed
	status := ports.DiscoveryStatus{ConnectionID: conn.ID, Server: ports.DiscoveryUnknown, Authorization: ports.DiscoveryUnknown, Indexers: []ports.IndexerStatus{}}
	timeout := time.Duration(conn.TimeoutSeconds) * time.Second
	r := endpointRoute(conn, managed)
	selected := conn.Indexers
	if managed || (conn.Provider == "jackett" && r.id == "all" && len(selected) == 0) {
		listCtx, cancel := context.WithTimeout(ctx, timeout)
		result := c.torznab(listCtx, r.endpoint, key, "indexers")
		cancel()
		found, ok := configuredIndexers(result.data, key)
		switch {
		case ok:
			status.Server, status.Authorization = ports.DiscoveryAvailable, ports.DiscoveryAvailable
			if len(selected) == 0 {
				selected = found
			}
		case result.state == ports.DiscoveryDenied:
			status.Server, status.Authorization = ports.DiscoveryAvailable, ports.DiscoveryDenied
			return status
		case managed || result.state == ports.DiscoveryRateLimited || !result.reached:
			status.Server = result.state
			if status.Server == ports.DiscoveryAvailable {
				status.Server = ports.DiscoveryInvalidResponse
			}
			return status
		default:
			// A Torznab-only proxy may expose caps without Jackett's indexer list.
			selected = []ports.IndexerSelection{{ID: r.id}}
		}
	} else if len(selected) == 0 {
		selected = []ports.IndexerSelection{{ID: r.id}}
	}
	status.Indexers = make([]ports.IndexerStatus, len(selected))
	reached := make([]bool, len(selected))
	if options.OnSelection != nil {
		options.OnSelection(selected)
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(parallelChecks, len(selected)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1) - 1)
				if i >= len(selected) {
					return
				}
				id := selected[i].ID
				item, cached := options.Cached[id]
				probeCtx, cancel := context.WithTimeout(ctx, timeout)
				reached[i] = cached
				if !cached {
					item, reached[i] = c.checkIndexer(probeCtx, conn, r, id, key)
				}
				if options.OnIndexer != nil {
					options.OnIndexer(i, item)
				}
				if !cached && managed && item.Capabilities != nil && id != "all" && c.testTracker != nil {
					item.Tracker = c.testTracker(probeCtx, id)
				}
				cancel()
				status.Indexers[i] = item
			}
		})
	}
	wg.Wait()
	for i, item := range status.Indexers {
		if reached[i] {
			status.Server = ports.DiscoveryAvailable
		} else if status.Server == ports.DiscoveryUnknown {
			status.Server = item.State
		}
		if item.State == ports.DiscoveryDenied && status.Authorization == ports.DiscoveryUnknown {
			status.Authorization = ports.DiscoveryDenied
		}
	}
	return status
}

func (c *Client) checkIndexer(ctx context.Context, conn ports.DiscoveryConnection, r route, id, key string) (ports.IndexerStatus, bool) {
	item := ports.IndexerStatus{ID: id, Tracker: ports.DiscoveryUnknown, State: ports.DiscoveryInvalidResponse}
	endpoint := r.forIndexer(id, conn)
	if endpoint == "" {
		return item, false
	}
	result := c.torznab(ctx, endpoint, key, "caps")
	item.State = result.state
	if result.state == ports.DiscoveryAvailable {
		item.Capabilities = parseCapabilities(result.data)
		if item.Capabilities == nil {
			item.State = ports.DiscoveryInvalidResponse
		}
	}
	return item, result.reached
}
