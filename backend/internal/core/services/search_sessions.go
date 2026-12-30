package services

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const (
	searchLifetime    = 30 * time.Minute
	searchBatchSize   = 100
	searchParallelism = 4
)

var ErrSearchBatchConflict = errors.New("no next batch available for this search state")

type SearchState string

const (
	SearchPending   SearchState = "pending"
	SearchRunning   SearchState = "running"
	SearchCompleted SearchState = "completed"
	SearchFailed    SearchState = "failed"
	SearchCancelled SearchState = "cancelled"
	SearchSkipped   SearchState = "skipped"
)

type SearchSource struct {
	ConnectionID   string      `json:"connectionId"`
	ConnectionName string      `json:"connectionName"`
	IndexerID      string      `json:"indexerId,omitempty"`
	State          SearchState `json:"state"`
	Failure        string      `json:"failure,omitempty"`
	Count          int         `json:"count"`
	HasMore        bool        `json:"hasMore"`
}

type SearchSnapshot struct {
	Batch     uint64
	Offset    int
	Defaults  ports.DiscoveryFilters
	Stats     map[domain.OfferRef]ports.TorrentOfferStats
	ID        string
	Scope     domain.CollectionSearchScope
	State     SearchState
	ExpiresAt time.Time
	Sources   []SearchSource
	Results   []domain.DiscoveredCollection
	Total     int
}

type sessionSource struct {
	SearchSource
	cursor string
}

type searchSession struct {
	settingsVersion int64
	metadataGate    chan struct{}
	prepared        preparedOffer
	imports         map[string]MetadataReceipt
	batch           uint64
	defaults        ports.DiscoveryFilters
	id              string
	search          *CollectionSearch
	state           SearchState
	expiresAt       time.Time
	timer           *time.Timer
	cancel          context.CancelFunc
	sources         []*sessionSource
	results         []domain.DiscoveredCollection
	positions       map[string]int
}

// SearchSessions owns the provider data and all background work. The original
// HTTP request may finish as soon as the session has been registered.
type SearchSessions struct {
	ctx       context.Context
	cancel    context.CancelFunc
	create    func(domain.User, domain.CollectionSearchQuery) (*CollectionSearch, error)
	previewer ports.TorrentPreviewer
	catalog   PreviewCatalog
	importers DiscoveryImporters
	slots     chan struct{}
	mu        sync.Mutex
	sessions  map[string]*searchSession
	wg        sync.WaitGroup
}

func NewSearchSessions(
	parent context.Context,
	create func(domain.User, domain.CollectionSearchQuery) (*CollectionSearch, error),
	previewer ports.TorrentPreviewer, catalog PreviewCatalog, importers DiscoveryImporters,
) *SearchSessions {
	ctx, cancel := context.WithCancel(parent)
	return &SearchSessions{
		ctx: ctx, cancel: cancel, create: create, previewer: previewer, catalog: catalog, importers: importers,
		slots: make(chan struct{}, searchParallelism), sessions: make(map[string]*searchSession),
	}
}

func (m *SearchSessions) Close() {
	m.mu.Lock()
	m.cancel()
	for id, session := range m.sessions {
		session.timer.Stop()
		session.cancel()
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *SearchSessions) Start(ctx context.Context, actor domain.User, query domain.CollectionSearchQuery) (SearchSnapshot, error) {
	if actor.Username == "" || !actor.HasPermission(domain.PermissionSourcesManage) {
		return SearchSnapshot{}, ports.ErrForbidden
	}
	search, err := m.create(actor, query)
	if err != nil {
		return SearchSnapshot{}, err
	}
	settings, err := search.settings.Settings(ctx, actor)
	if err != nil {
		return SearchSnapshot{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ctx.Err(); err != nil {
		return SearchSnapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return SearchSnapshot{}, err
	}
	s := &searchSession{id: rand.Text(), search: search, expiresAt: time.Now().UTC().Add(searchLifetime)}
	s.sources = initialSources(settings)
	s.defaults = settings.Filters
	s.settingsVersion = settings.Version
	s.metadataGate = make(chan struct{}, 1)
	s.positions = make(map[string]int)
	m.sessions[s.id] = s
	s.timer = time.AfterFunc(searchLifetime, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		s.cancel()
		delete(m.sessions, s.id)
	})
	m.startBatch(s, slices.Clone(s.sources))
	return s.snapshot(), nil
}

// LoadMore consumes a specific batch number once. The check and transition
// are atomic even if an earlier request completed before its retry arrived.
func (m *SearchSessions) LoadMore(actor domain.User, id string, batch uint64) (SearchSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.owned(actor, id)
	if err != nil {
		return SearchSnapshot{}, err
	}
	if batch != s.batch || (s.state != SearchCompleted && s.state != SearchFailed) || m.ctx.Err() != nil {
		return SearchSnapshot{}, ErrSearchBatchConflict
	}
	var pending []*sessionSource
	for _, source := range s.sources {
		if source.HasMore {
			source.State, source.Failure, source.HasMore = SearchPending, "", false
			pending = append(pending, source)
		}
	}
	if len(pending) == 0 {
		return SearchSnapshot{}, ErrSearchBatchConflict
	}
	m.startBatch(s, pending)
	return s.snapshot(), nil
}

// Called with m.mu held. Each batch owns its own cancellation function.
func (m *SearchSessions) startBatch(s *searchSession, pending []*sessionSource) {
	work, cancel := context.WithCancel(m.ctx)
	s.cancel = cancel
	s.batch++
	if len(pending) == 0 {
		s.state = SearchCompleted
		cancel()
		return
	}
	s.state = SearchRunning
	m.wg.Go(func() {
		defer cancel()
		m.run(work, s, pending)
	})
}

func initialSources(settings DiscoverySettings) []*sessionSource {
	var sources []*sessionSource
	add := func(id, name string, selected []ports.IndexerSelection) {
		// An empty selection uses the indexers advertised by the connection.
		if len(selected) == 0 {
			selected = []ports.IndexerSelection{{}}
		}
		ordered := slices.Clone(selected)
		slices.SortStableFunc(ordered, func(a, b ports.IndexerSelection) int { return a.Priority - b.Priority })
		for _, indexer := range ordered {
			sources = append(sources, &sessionSource{SearchSource: SearchSource{ConnectionID: id, ConnectionName: name, IndexerID: indexer.ID, State: SearchPending}})
		}
	}
	if settings.JackettEnabled {
		add(ManagedJackettID, "Jackett", settings.JackettIndexers)
	}
	for _, c := range settings.Connections {
		if !c.Disabled {
			add(c.ID, c.Name, c.Indexers)
		}
	}
	return sources
}

// Poll only reads the current batch. Paging never contacts an indexer.
func (m *SearchSessions) Poll(actor domain.User, id string, options SearchOptions) (SearchSnapshot, error) {
	if !options.valid() {
		return SearchSnapshot{}, ErrInvalidSearchOptions
	}
	m.mu.Lock()
	s, err := m.owned(actor, id)
	if err != nil {
		m.mu.Unlock()
		return SearchSnapshot{}, err
	}
	view := s.snapshot()
	// Later pages can update a collection. Capture its current metadata and
	// the immutable prefix of its offers before releasing the lock.
	view.Results = slices.Clone(s.results)
	m.mu.Unlock()
	view.selectPage(s.search, options)
	return view, nil
}

func (m *SearchSessions) Cancel(actor domain.User, id string) (SearchSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.owned(actor, id)
	if err != nil {
		return SearchSnapshot{}, err
	}
	if s.state == SearchRunning {
		s.state = SearchCancelled
		s.cancel()
		for _, source := range s.sources {
			source.HasMore = false
			if source.State == SearchPending || source.State == SearchRunning {
				source.State = SearchCancelled
			}
		}
	}
	return s.snapshot(), nil
}

func (m *SearchSessions) owned(actor domain.User, id string) (*searchSession, error) {
	if !actor.HasPermission(domain.PermissionSourcesManage) {
		return nil, ports.ErrForbidden
	}
	s := m.sessions[id]
	if s == nil || s.search.actor.Username != actor.Username || !time.Now().Before(s.expiresAt) {
		return nil, ports.ErrNotFound
	}
	return s, nil
}

func (s *searchSession) snapshot() SearchSnapshot {
	view := SearchSnapshot{Batch: s.batch, ID: s.id, Scope: s.search.query.Scope, State: s.state, ExpiresAt: s.expiresAt, Total: len(s.results),
		Defaults: s.defaults, Sources: make([]SearchSource, len(s.sources))}
	for i, source := range s.sources {
		view.Sources[i] = source.SearchSource
	}
	return view
}

type searchOutcome struct {
	source     *sessionSource
	page       ports.CollectionSearchPage
	discovered []ports.IndexerStatus
	err        error
}

// Expand a connection's default selection as soon as its indexers are known.
// No worker waits for slower connections before publishing its results.
func (m *SearchSessions) run(ctx context.Context, s *searchSession, pending []*sessionSource) {
	done := make(chan searchOutcome, searchParallelism)
	active := 0
	var workers sync.WaitGroup
	defer workers.Wait()
	for len(pending) > 0 || active > 0 {
		var slot chan struct{}
		if len(pending) > 0 && active < searchParallelism {
			slot = m.slots
		}
		select {
		case <-ctx.Done():
			return
		case slot <- struct{}{}:
			source := pending[0]
			pending = pending[1:]
			m.mu.Lock()
			if ctx.Err() != nil {
				m.mu.Unlock()
				<-slot
				return
			}
			source.State = SearchRunning
			m.mu.Unlock()
			active++
			workers.Go(func() {
				defer func() { <-m.slots }()
				done <- s.fetch(ctx, source)
			})
		case outcome := <-done:
			active--
			m.mu.Lock()
			if ctx.Err() == nil {
				pending = append(pending, s.publish(outcome)...)
			}
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.state == SearchRunning {
		s.state = SearchFailed
		for _, source := range s.sources {
			if source.State == SearchCompleted || source.State == SearchSkipped {
				s.state = SearchCompleted
				break
			}
		}
	}
}

func (s *searchSession) fetch(ctx context.Context, source *sessionSource) searchOutcome {
	result := searchOutcome{source: source}
	if source.IndexerID != "" {
		result.page, result.err = s.search.SearchIndexer(ctx, s.settingsVersion, source.ConnectionID, source.IndexerID, source.cursor, searchBatchSize)
		return result
	}
	status, err := s.search.settings.checkConnection(ctx, s.search.actor, source.ConnectionID, false, &s.settingsVersion, "")
	if err != nil {
		result.err = err
		return result
	}
	result.discovered = status.Indexers
	if len(status.Indexers) == 0 {
		if status.Authorization == ports.DiscoveryDenied || status.Authorization == ports.DiscoveryUnavailable {
			result.err = ports.SearchError{State: status.Authorization}
		} else if status.Server != ports.DiscoveryAvailable {
			result.err = ports.SearchError{State: status.Server}
		}
	}
	return result
}

func (s *searchSession) publish(result searchOutcome) []*sessionSource {
	source := result.source
	if result.err != nil {
		source.State, source.Failure = searchFailure(result.err)
		// A transient failure can be retried only by an explicit new request.
		switch source.Failure {
		case "timeout", "rate_limited", "unavailable":
			source.HasMore = source.cursor != ""
		}
		return nil
	}
	if len(result.discovered) > 0 {
		var jobs []*sessionSource
		for _, item := range result.discovered {
			job := &sessionSource{SearchSource: SearchSource{ConnectionID: source.ConnectionID, ConnectionName: source.ConnectionName, IndexerID: item.ID, State: SearchPending}}
			jobs = append(jobs, job)
		}
		i := slices.Index(s.sources, source)
		s.sources = slices.Replace(s.sources, i, i+1, jobs...)
		return jobs
	}
	for _, item := range result.page.Collections {
		s.addCollection(item)
	}
	source.State = SearchCompleted
	source.Count += len(result.page.Collections)
	source.cursor = result.page.NextCursor
	source.HasMore = source.cursor != ""
	return nil
}

// Only the provider can establish identity. Keep the first title and ID
// stable as more offers arrive. Conflicting classifications stay unknown.
func (s *searchSession) addCollection(item domain.DiscoveredCollection) {
	item.Offers = slices.Clone(item.Offers)
	for i := range item.Offers {
		item.Offers[i].ID = rand.Text()
	}
	position, found := s.positions[item.ID]
	if !found {
		s.positions[item.ID] = len(s.results)
		s.results = append(s.results, item)
		return
	}
	current := &s.results[position]
	current.Offers = append(current.Offers, item.Offers...)
	if current.ContentKind != item.ContentKind {
		current.ContentKind = domain.ContentUnknown
		current.CollectionKind = domain.CollectionUnknown
	} else if current.CollectionKind != item.CollectionKind {
		current.CollectionKind = domain.CollectionUnknown
	}
	current.Artist = cmp.Or(current.Artist, item.Artist)
	current.Album = cmp.Or(current.Album, item.Album)
	current.Author = cmp.Or(current.Author, item.Author)
	current.Series = cmp.Or(current.Series, item.Series)
	current.Year = cmp.Or(current.Year, item.Year)
}

func searchFailure(err error) (SearchState, string) {
	var failure ports.SearchError
	switch {
	case errors.Is(err, ports.ErrUnsupportedSearch):
		return SearchSkipped, "unsupported"
	case errors.Is(err, ports.ErrDiscoverySettingsConflict), errors.Is(err, ports.ErrNotFound):
		return SearchFailed, "settings_changed"
	case errors.Is(err, context.DeadlineExceeded):
		return SearchFailed, "timeout"
	case errors.As(err, &failure):
		return SearchFailed, string(failure.State)
	default:
		return SearchFailed, "unavailable"
	}
}
