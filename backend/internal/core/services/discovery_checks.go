package services

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const (
	capabilityLifetime   = 6 * time.Hour
	capabilityRetryDelay = 30 * time.Second
)

type discoveryCheck struct {
	expires time.Time
	status  ports.DiscoveryStatus
	done    chan struct{}
	cancel  context.CancelFunc
}

type DiscoveryChecks struct {
	ctx     context.Context
	cancel  context.CancelFunc
	probe   ports.DiscoveryProbe
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]*discoveryCheck
	slots   chan struct{}
	wg      sync.WaitGroup
}

func NewDiscoveryChecks(parent context.Context, probe ports.DiscoveryProbe) *DiscoveryChecks {
	ctx, cancel := context.WithCancel(parent)
	return &DiscoveryChecks{
		ctx: ctx, cancel: cancel, probe: probe, now: time.Now,
		entries: make(map[string]*discoveryCheck), slots: make(chan struct{}, 4),
	}
}

func (m *DiscoveryChecks) Close() {
	m.mu.Lock()
	m.cancel()
	m.mu.Unlock()
	m.wg.Wait()
}

func unknownStatus(id string) ports.DiscoveryStatus {
	return ports.DiscoveryStatus{ConnectionID: id, Server: ports.DiscoveryUnknown, Authorization: ports.DiscoveryUnknown, Indexers: []ports.IndexerStatus{}}
}

// refreshChanged runs under the same lock as the settings commit. Detached
// checks can finish but can no longer publish results for an edited connection.
func (s *DiscoverySettingsService) refreshChanged(before, after ports.DiscoverySettingsRecord) {
	m := s.checks
	old := make(map[string]ports.DiscoveryConnection, len(before.Connections))
	for _, c := range before.Connections {
		old[c.ID] = c
	}
	for _, c := range after.Connections {
		if c.Disabled {
			continue // Cancel any previous check along with removed connections.
		}
		if m.entries[c.ID] == nil || !reflect.DeepEqual(old[c.ID], c) || !bytes.Equal(before.EncryptedKeys[c.ID], after.EncryptedKeys[c.ID]) {
			s.startCheck(after, c.ID, false)
		}
		delete(old, c.ID)
	}
	for id := range old {
		if entry := m.entries[id]; entry != nil {
			entry.cancel()
			delete(m.entries, id)
		}
	}
	if s.managed != nil && (m.entries[ManagedJackettID] == nil || !reflect.DeepEqual(before.JackettIndexers, after.JackettIndexers)) {
		s.startCheck(after, ManagedJackettID, false)
	}
}

// startCheck requires checks.mu. Each entry has one writer. Closing done
// publishes the result to all callers waiting for that connection.
func (s *DiscoverySettingsService) startCheck(record ports.DiscoverySettingsRecord, id string, retry bool) *discoveryCheck {
	m := s.checks
	ctx, cancel := context.WithCancel(m.ctx)
	entry := &discoveryCheck{done: make(chan struct{}), cancel: cancel, status: unknownStatus(id)}
	options := ports.DiscoveryProbeOptions{Managed: id == ManagedJackettID}
	if old := m.entries[id]; old != nil {
		old.cancel()
		if retry {
			options.Cached = make(map[string]ports.IndexerStatus)
			for _, item := range old.status.Indexers {
				if item.State == ports.DiscoveryAvailable {
					options.Cached[item.ID] = item
				}
			}
			if len(options.Cached) > 0 {
				entry.expires = old.expires // retries must not extend healthy entries
			}
		}
	}
	m.entries[id] = entry
	if ctx.Err() != nil {
		close(entry.done)
		return entry
	}
	m.wg.Go(func() {
		defer close(entry.done)
		defer cancel()
		select {
		case m.slots <- struct{}{}:
			defer func() { <-m.slots }()
		case <-ctx.Done():
			return
		}
		conn, key, err := s.resolve(record, id)
		if err != nil {
			entry.status.Authorization = ports.DiscoveryUnavailable
		} else {
			entry.status = m.probe.Check(ctx, conn, key, options)
		}
		now := m.now().UTC()
		entry.status.CheckedAt = &now
		if entry.expires.IsZero() {
			entry.expires = now.Add(capabilityLifetime)
		}
	})
	return entry
}

func (m *DiscoveryChecks) cached(id string) (ports.DiscoveryStatus, bool) {
	entry := m.entries[id]
	if entry != nil {
		if checking(entry) {
			pending := unknownStatus(id)
			pending.Checking = true
			return pending, false
		}
		if m.now().Before(entry.expires) {
			return entry.status, true
		}
	}
	return unknownStatus(id), false
}

// Statuses reads memory only after loading the saved selection. Viewing the
// status page never sends traffic to an indexer.
func (s *DiscoverySettingsService) Statuses(ctx context.Context, actor domain.User) ([]ports.DiscoveryStatus, error) {
	m := s.checks
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, err := s.Settings(ctx, actor)
	if err != nil {
		return nil, err
	}
	managed, _ := m.cached(ManagedJackettID)
	if !settings.JackettEnabled {
		managed.Server = ports.DiscoveryDisabled
	}
	out := []ports.DiscoveryStatus{managed}
	for _, c := range settings.Connections {
		status, _ := m.cached(c.ID)
		if c.Disabled {
			status.Server = ports.DiscoveryDisabled
		}
		out = append(out, status)
	}
	return out, nil
}

// CheckConnection refreshes on explicit request. Search callers can reuse a
// recent result. Concurrent callers share the same in-flight probe.
func (s *DiscoverySettingsService) CheckConnection(ctx context.Context, actor domain.User, id string, force bool) (ports.DiscoveryStatus, error) {
	return s.checkConnection(ctx, actor, id, force, nil)
}

func (s *DiscoverySettingsService) checkConnection(ctx context.Context, actor domain.User, id string, force bool, version *int64) (ports.DiscoveryStatus, error) {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return ports.DiscoveryStatus{}, ports.ErrForbidden
	}
	m := s.checks
	m.mu.Lock()
	record, err := s.store.DiscoverySettings(ctx)
	if err != nil {
		m.mu.Unlock()
		return ports.DiscoveryStatus{}, err
	}
	if version != nil && record.Version != *version {
		m.mu.Unlock()
		return ports.DiscoveryStatus{}, ports.ErrDiscoverySettingsConflict
	}
	known := id == ManagedJackettID && s.managed != nil
	for _, c := range record.Connections {
		if c.ID == id && !c.Disabled {
			known = true
			break
		}
	}
	if !known {
		m.mu.Unlock()
		return ports.DiscoveryStatus{}, ports.ErrNotFound
	}
	status, fresh := m.cached(id)
	retry := fresh && !force && status.Authorization != ports.DiscoveryDenied
	if retry && !needsCapabilityRetry(status, m.now()) {
		m.mu.Unlock()
		return status, nil
	}
	entry := m.entries[id]
	if !status.Checking {
		entry = s.startCheck(record, id, retry)
	}
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		return ports.DiscoveryStatus{}, ctx.Err()
	case <-entry.done:
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.entries[id] != entry {
			return ports.DiscoveryStatus{}, ports.ErrDiscoverySettingsConflict
		}
		return entry.status, nil
	}
}

func needsCapabilityRetry(status ports.DiscoveryStatus, now time.Time) bool {
	if now.Sub(*status.CheckedAt) < capabilityRetryDelay {
		return false
	}
	if status.Server != ports.DiscoveryAvailable {
		return true
	}
	for _, item := range status.Indexers {
		switch item.State {
		case ports.DiscoveryUnavailable, ports.DiscoveryTimeout, ports.DiscoveryRateLimited, ports.DiscoveryInvalidResponse:
			return true
		}
	}
	return false
}

func checking(entry *discoveryCheck) bool {
	select {
	case <-entry.done:
		return false
	default:
		return true
	}
}

// ObserveSearch applies a search outcome to the snapshot used for that request.
// Late responses from a previous check cannot change the current connection,
// and search traffic never extends the lifetime of capability metadata.
func (m *DiscoveryChecks) ObserveSearch(snapshot ports.DiscoveryStatus, indexerID string, outcome ports.DiscoveryState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, fresh := m.cached(snapshot.ConnectionID)
	if !fresh || current.CheckedAt != snapshot.CheckedAt {
		return
	}
	for i, item := range current.Indexers {
		if item.ID != indexerID {
			continue
		}
		switch outcome {
		case ports.DiscoveryAvailable:
			current.Server, current.Authorization = ports.DiscoveryAvailable, ports.DiscoveryAvailable
			item.Tracker = ports.DiscoveryAvailable
		case ports.DiscoveryDenied:
			current.Authorization = ports.DiscoveryDenied
		case ports.DiscoveryTimeout, ports.DiscoveryUnavailable, ports.DiscoveryRateLimited:
			item.Tracker = outcome
		default:
			return
		}
		current.Indexers = slices.Clone(current.Indexers)
		current.Indexers[i] = item
		m.entries[snapshot.ConnectionID].status = current
		return
	}
}
