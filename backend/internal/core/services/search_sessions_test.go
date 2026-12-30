package services

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type sessionSettings struct{ ports.DiscoverySettingsRecord }

func (s sessionSettings) DiscoverySettings(context.Context) (ports.DiscoverySettingsRecord, error) {
	return s.DiscoverySettingsRecord, nil
}
func (s sessionSettings) SaveDiscoverySettings(context.Context, ports.DiscoverySettingsRecord) error {
	panic("search wrote settings")
}

type searchFunc func(context.Context, domain.CollectionSearchQuery, string, int) (ports.CollectionSearchPage, error)

func (f searchFunc) SearchCollections(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
	return f(ctx, q, cursor, limit)
}

type fakeIndexers func(string) searchFunc

func (f fakeIndexers) ForIndexer(_ ports.DiscoveryConnection, _ string, _ bool, i ports.IndexerStatus) ports.CollectionSearcher {
	return f(i.ID)
}

func sessionsForTest(t *testing.T, ids []string, provider fakeIndexers) (*SearchSessions, domain.User) {
	t.Helper()
	return sessionsWithProvider(t, ids, provider)
}

func sessionsWithProvider(t *testing.T, ids []string, provider ports.IndexerSearchProvider) (*SearchSessions, domain.User) {
	t.Helper()
	checks := NewDiscoveryChecks(t.Context(), probeFunc(func(ctx context.Context, c ports.DiscoveryConnection, key string, managed bool) ports.DiscoveryStatus {
		status := unknownStatus(c.ID)
		status.Server = ports.DiscoveryAvailable
		for _, id := range ids {
			status.Indexers = append(status.Indexers, ports.IndexerStatus{ID: id, State: ports.DiscoveryAvailable, Capabilities: &ports.IndexerCapabilities{Text: true}})
		}
		return status
	}))
	t.Cleanup(checks.Close)
	settings := NewDiscoverySettingsService(sessionSettings{}, nil, &ManagedJackett{Key: func() (string, error) { return "key", nil }}, checks)
	m := NewSearchSessions(t.Context(), func(actor domain.User, q domain.CollectionSearchQuery) (*CollectionSearch, error) {
		return NewCollectionSearch(settings, provider, actor, q)
	}, nil, nil, DiscoveryImporters{})
	t.Cleanup(m.Close)
	return m, domain.User{Username: "owner", Permissions: []domain.Permission{domain.PermissionSourcesManage}}
}

func TestSessionPublishesPartialPagesAndSurvivesStartRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := make(chan struct{})
		var calls atomic.Int32
		m, owner := sessionsForTest(t, []string{"slow", "fast", "offline"}, func(id string) searchFunc {
			return func(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
				calls.Add(1)
				if cursor != "" || limit != 100 {
					t.Error("wrong initial page")
				}
				switch id {
				case "slow":
					select {
					case <-slow:
					case <-ctx.Done():
						return ports.CollectionSearchPage{}, ctx.Err()
					}
				case "offline":
					return ports.CollectionSearchPage{}, ports.SearchError{State: ports.DiscoveryRateLimited}
				}
				return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{{ID: id, Offers: []domain.SourceOffer{{}}}}, NextCursor: "private"}, nil
			}
		})
		ctx, cancel := context.WithCancel(t.Context())
		start, err := m.Start(ctx, owner, domain.CollectionSearchQuery{Scope: domain.SearchMusic, Text: "winter"})
		cancel()
		if err != nil || start.ID == "" || start.State != SearchRunning || start.Scope != domain.SearchMusic {
			t.Fatalf("start: %+v %v", start, err)
		}
		synctest.Wait()
		got, err := m.Poll(owner, start.ID, SearchOptions{Limit: 50})
		if err != nil || got.State != SearchRunning || got.Total != 1 || got.Results[0].ID != "fast" || len(got.Sources) != 3 ||
			got.Sources[2].Failure != "rate_limited" || !got.Sources[1].HasMore {
			t.Fatalf("partial results: %+v %v", got, err)
		}
		close(slow)
		synctest.Wait()
		last, err := m.Poll(owner, start.ID, SearchOptions{Offset: 1, Limit: 1})
		if err != nil || last.State != SearchCompleted || last.Total != 2 || len(last.Results) != 1 || last.Results[0].ID != "slow" || calls.Load() != 3 {
			t.Fatalf("completed page: %+v %v", last, err)
		}
		if got.Sources[0].State != SearchRunning {
			t.Fatal("poll returned mutable status")
		}
	})
}

func TestSessionsArePrivateIndependentAndExpire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, actor := sessionsForTest(t, []string{"a"}, func(id string) searchFunc {
			return func(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
				return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{{ID: string(q.Scope), Offers: []domain.SourceOffer{{}}}}}, nil
			}
		})
		q := domain.CollectionSearchQuery{Text: "Зима", Scope: domain.SearchMusic}
		if _, err := m.Start(t.Context(), domain.User{Username: "guest"}, q); !errors.Is(err, ports.ErrForbidden) {
			t.Fatal("unprivileged start")
		}
		first, err := m.Start(t.Context(), actor, q)
		if err != nil {
			t.Fatal(err)
		}
		q.Scope = domain.SearchAudiobooks
		second, err := m.Start(t.Context(), actor, q)
		if err != nil || first.ID == second.ID {
			t.Fatalf("separate searches: %v", err)
		}
		synctest.Wait()
		other := domain.User{Username: "other", Role: domain.UserRoleAdmin}
		if _, err := m.Poll(other, first.ID, SearchOptions{Limit: 50}); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("foreign poll")
		}
		if _, err := m.Cancel(other, first.ID); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("foreign cancel")
		}
		for _, start := range []SearchSnapshot{first, second} {
			got, err := m.Poll(actor, start.ID, SearchOptions{Limit: 50})
			if err != nil || len(got.Results) != 1 || got.Results[0].ID != string(start.Scope) {
				t.Fatalf("mixed results: %+v", got)
			}
		}
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if _, err := m.Poll(actor, second.ID, SearchOptions{Limit: 50}); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("expired poll")
		}
		if _, err := m.Cancel(actor, first.ID); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("expired cancel")
		}
		if len(m.sessions) != 0 {
			t.Fatal("expired provider data retained")
		}
	})
}

func TestSessionCancelStopsActiveAndQueuedSearches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls, stopped atomic.Int32
		var ids []string
		for i := range 10 {
			ids = append(ids, strconv.Itoa(i))
		}
		m, actor := sessionsForTest(t, ids, func(id string) searchFunc {
			return func(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
				calls.Add(1)
				<-ctx.Done()
				stopped.Add(1)
				return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{{ID: "late"}}}, nil
			}
		})
		start, err := m.Start(t.Context(), actor, domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: "winter"})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatalf("%d concurrent searches", calls.Load())
		}
		if _, err := m.Cancel(actor, start.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		got, err := m.Poll(actor, start.ID, SearchOptions{Limit: 50})
		if err != nil || got.State != SearchCancelled || got.Total != 0 || stopped.Load() != 4 || calls.Load() != 4 {
			t.Fatalf("cancel: %+v %v", got, err)
		}
		for _, source := range got.Sources {
			if source.State != SearchCancelled {
				t.Fatal("unfinished source after cancel")
			}
		}
	})
}

func TestLoadMoreOncePerBatchWithStableSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		item := func(id, title string) domain.DiscoveredCollection {
			return domain.DiscoveredCollection{ID: id, CollectionMetadata: domain.CollectionMetadata{Title: title, ContentKind: domain.ContentAudiobook}, Offers: []domain.SourceOffer{{Title: title}}}
		}
		q := domain.CollectionSearchQuery{Scope: domain.SearchAudiobooks, Author: "Автор"}
		m, actor := sessionsForTest(t, []string{"books", "end"}, func(id string) searchFunc {
			return func(ctx context.Context, query domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
				calls.Add(1)
				if query != q || limit != 100 {
					t.Error("changed original search")
				}
				if id == "end" {
					return ports.CollectionSearchPage{}, nil
				}
				switch cursor {
				case "":
					return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{item("selected", "Winter")}, NextCursor: "second"}, nil
				case "second":
					<-release
					return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{item("selected", "Winter alternate"), item("new", "Autumn")}, NextCursor: "last"}, nil
				case "last":
					return ports.CollectionSearchPage{}, nil
				default:
					t.Error("unexpected cursor")
					return ports.CollectionSearchPage{}, nil
				}
			}
		})
		start, err := m.Start(t.Context(), actor, q)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		options := SearchOptions{Sort: "title", Limit: 1, AnchorID: "selected", Filters: &SearchFilters{ContentKind: domain.ContentAudiobook}}
		first, err := m.Poll(actor, start.ID, options)
		if err != nil || first.Batch != 1 || first.Offset != 0 || first.Total != 1 || calls.Load() != 2 {
			t.Fatalf("initial page: %+v %v", first, err)
		}
		if _, err = m.LoadMore(domain.User{Username: "other", Role: domain.UserRoleAdmin}, start.ID, 1); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("foreign continuation")
		}
		second, err := m.LoadMore(actor, start.ID, first.Batch)
		if err != nil || second.Batch != 2 || second.State != SearchRunning || second.ExpiresAt != first.ExpiresAt {
			t.Fatalf("continuation: %+v %v", second, err)
		}
		synctest.Wait()
		for _, batch := range []uint64{1, 2} {
			if _, err = m.LoadMore(actor, start.ID, batch); !errors.Is(err, ErrSearchBatchConflict) {
				t.Fatal("overlapping continuation")
			}
		}
		partial, err := m.Poll(actor, start.ID, options)
		if err != nil || partial.Total != 1 || partial.Results[0].ID != "selected" || partial.State != SearchRunning {
			t.Fatal("lost previous page while waiting")
		}
		close(release)
		synctest.Wait()
		if _, err = m.LoadMore(actor, start.ID, 1); !errors.Is(err, ErrSearchBatchConflict) {
			t.Fatal("late duplicate advanced another page")
		}
		got, err := m.Poll(actor, start.ID, options)
		if err != nil || got.Total != 2 || got.Offset != 1 || got.Results[0].ID != "selected" || len(got.Results[0].Offers) != 2 || got.Sources[0].Count != 3 || calls.Load() != 3 {
			t.Fatalf("updated page: %+v %v", got, err)
		}
		if len(first.Results[0].Offers) != 1 {
			t.Fatal("old snapshot changed")
		}
		if _, err = m.LoadMore(actor, start.ID, 2); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if _, err = m.LoadMore(actor, start.ID, 3); !errors.Is(err, ErrSearchBatchConflict) || calls.Load() != 4 {
			t.Fatal("requested an exhausted source")
		}
		time.Sleep(30 * time.Minute)
		if _, err = m.LoadMore(actor, start.ID, 3); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("expired continuation")
		}
	})
}

func TestLoadMoreRetriesTransientFailureAndHonorsCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		m, actor := sessionsForTest(t, []string{"source"}, func(string) searchFunc {
			return func(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
				count := calls.Add(1)
				if count == 1 {
					return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{{ID: "first", Offers: []domain.SourceOffer{{}}}}, NextCursor: "page2"}, nil
				}
				if cursor != "page2" {
					t.Error("lost cursor")
				}
				if count == 2 {
					return ports.CollectionSearchPage{}, context.DeadlineExceeded
				}
				<-ctx.Done()
				return ports.CollectionSearchPage{}, ctx.Err()
			}
		})
		start, err := m.Start(t.Context(), actor, domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: "Winter"})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if _, err = m.LoadMore(actor, start.ID, 1); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		failed, err := m.Poll(actor, start.ID, SearchOptions{Limit: 50})
		if err != nil || failed.Total != 1 || !failed.Sources[0].HasMore || failed.Sources[0].Failure != "timeout" || calls.Load() != 2 {
			t.Fatalf("failed page: %+v", failed)
		}
		if _, err = m.LoadMore(actor, start.ID, 2); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if _, err = m.Cancel(actor, start.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if _, err = m.LoadMore(actor, start.ID, 3); !errors.Is(err, ErrSearchBatchConflict) {
			t.Fatal("resumed cancelled session")
		}
		last, err := m.Poll(actor, start.ID, SearchOptions{Limit: 50})
		if err != nil || last.State != SearchCancelled || last.Total != 1 || last.Sources[0].HasMore || calls.Load() != 3 {
			t.Fatalf("cancel: %+v", last)
		}
	})
}

type emptySelectionProbe struct{ finish chan struct{} }

func (p emptySelectionProbe) Check(ctx context.Context, c ports.DiscoveryConnection, _ string, options ports.DiscoveryProbeOptions) ports.DiscoveryStatus {
	options.OnSelection(nil)
	select {
	case <-p.finish:
	case <-ctx.Done():
	}
	status := unknownStatus(c.ID)
	status.Server, status.Authorization = ports.DiscoveryAvailable, ports.DiscoveryAvailable
	return status
}

func TestEmptySelectionWaitsForFinalStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		probe := emptySelectionProbe{finish: make(chan struct{})}
		checks := NewDiscoveryChecks(t.Context(), probe)
		t.Cleanup(checks.Close)
		settings := NewDiscoverySettingsService(sessionSettings{}, nil, &ManagedJackett{Key: func() (string, error) { return "key", nil }}, checks)
		m := NewSearchSessions(t.Context(), func(actor domain.User, q domain.CollectionSearchQuery) (*CollectionSearch, error) {
			return NewCollectionSearch(settings, nil, actor, q)
		}, nil, nil, DiscoveryImporters{})
		t.Cleanup(m.Close)
		actor := domain.User{Username: "manager", Role: domain.UserRoleAdmin}
		start, err := m.Start(t.Context(), actor, domain.CollectionSearchQuery{Text: "Winter", Scope: domain.SearchMusic})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		close(probe.finish)
		synctest.Wait()
		result, err := m.Poll(actor, start.ID, SearchOptions{Limit: 10})
		if err != nil || result.State != SearchCompleted || result.Total != 0 {
			t.Fatalf("expected a successful empty search: %+v, %v", result, err)
		}
	})
}
