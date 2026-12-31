package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type searchPageStub struct {
	page  ports.CatalogSearchResult
	query ports.CatalogSearch
	err   error
}

func (s *searchPageStub) Search(_ context.Context, q ports.CatalogSearch) (ports.CatalogSearchResult, error) {
	s.query = q
	return s.page, s.err
}

type clientSearcherStub struct {
	name   string
	search func(context.Context, domain.SearchQuery) ([]domain.TrackSource, error)
}

func (s clientSearcherStub) Name() string { return s.name }
func (s clientSearcherStub) Search(ctx context.Context, q domain.SearchQuery) ([]domain.TrackSource, error) {
	return s.search(ctx, q)
}

func TestUnifiedSearchCatalogFirst(t *testing.T) {
	t.Parallel()
	failure := errors.New("database unavailable")
	client := domain.User{Permissions: []domain.Permission{domain.PermissionSoulseekClient}}
	manager := domain.User{Permissions: []domain.Permission{domain.PermissionSourcesManage, domain.PermissionSoulseekSearch}}
	for _, tc := range []struct {
		name, text string
		user       domain.User
		count      int
		err        error
	}{
		{"empty query", "", client, 2, nil},
		{"short query", "  ёж ", client, 2, nil},
		{"long query", strings.Repeat("ё", 201), client, 2, nil},
		{"no songs requested", "song", client, 0, nil},
		{"full page", "song", client, 1, nil},
		{"dashboard permissions only", "song", manager, 2, nil},
		{"catalog error", "song", client, 2, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog := &searchPageStub{err: tc.err}
			catalog.page.Artists = []domain.Artist{{ID: "artist"}}
			catalog.page.Albums = []domain.Album{{ID: "album"}}
			if tc.count > 0 {
				catalog.page.Songs = []domain.Track{{ID: "catalog"}}
			}
			provider := discoveryProviderStub{search: func(domain.SearchQuery) ([]domain.TrackSource, error) {
				t.Error("unexpected external search")
				return nil, nil
			}}
			q := ports.CatalogSearch{Text: tc.text, ArtistOffset: 1, ArtistCount: 2, AlbumOffset: 3, AlbumCount: 4, SongOffset: 5, SongCount: tc.count}
			result, err := NewUnifiedSearchService(catalog, SoulseekClientSearch(provider)).Search(t.Context(), tc.user, q)
			if !errors.Is(err, tc.err) || catalog.query != q {
				t.Fatalf("catalog query = %+v, error = %v", catalog.query, err)
			}
			if tc.err != nil {
				return
			}
			if len(result.Artists) != 1 || result.Artists[0].ID != "artist" || len(result.Albums) != 1 || result.Albums[0].ID != "album" ||
				len(result.Songs) != len(catalog.page.Songs) {
				t.Fatalf("catalog page = %+v", result)
			}
			if tc.count > 0 && (result.Songs[0].External != nil || result.Songs[0].Track.ID != "catalog") {
				t.Fatalf("unexpected catalog hit: %+v", result.Songs[0])
			}
		})
	}
}

func TestUnifiedSearchMergesByPriorityAndFiltersOffers(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	catalog := &searchPageStub{page: ports.CatalogSearchResult{Songs: []domain.Track{{ID: "library", Title: "Original"}}}}
	offer := func(id, title string) domain.TrackSource {
		return domain.TrackSource{Track: domain.Track{ID: id, Title: title}}
	}
	secondStarted := make(chan struct{})
	first := SoulseekClientSearch(clientSearcherStub{"first", func(ctx context.Context, q domain.SearchQuery) ([]domain.TrackSource, error) {
		if q.Text != "ёжик" || q.Limit != 8 {
			t.Errorf("external query = %+v", q)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-secondStarted:
		}
		locked := offer("private", "Private")
		locked.Availability.RequiresApproval = true
		return []domain.TrackSource{offer("", "Missing ID"), locked, offer("duplicate", " original "), offer("peer", "Live")}, nil
	}})
	second := ClientSearchProvider{
		Permission: domain.PermissionSoulseekClient,
		Searcher: clientSearcherStub{"second", func(context.Context, domain.SearchQuery) ([]domain.TrackSource, error) {
			close(secondStarted)
			return []domain.TrackSource{offer("dup", "LIVE"), offer("limited", "Remix"), offer("online", "Remix"), offer("extra", "Extra")}, nil
		}},
		Capabilities: func(_ domain.User, source domain.TrackSource) SearchCapabilities {
			return SearchCapabilities{CanStream: source.Track.ID != "limited", CachePolicy: CacheSession}
		},
	}
	user := domain.User{Permissions: []domain.Permission{domain.PermissionSoulseekClient}}
	result, err := NewUnifiedSearchService(catalog, first, second).Search(ctx, user, ports.CatalogSearch{Text: " ёжик ", SongCount: 3})
	if err != nil || len(result.Songs) != 3 {
		t.Fatalf("result = %+v, error = %v", result, err)
	}
	for i, id := range []string{"library", "peer", "online"} {
		if result.Songs[i].Track.ID != id {
			t.Fatalf("unexpected order: %+v", result.Songs)
		}
	}
	if a := result.Songs[1].External; a == nil || a.Provider != "first" || !a.CanDownload || a.CanAddToLibrary || a.CachePolicy != CacheShared {
		t.Fatalf("peer actions = %+v", a)
	}
	if a := result.Songs[2].External; a == nil || a.Provider != "second" || !a.CanStream || a.CanDownload || a.CanAddToLibrary || a.CachePolicy != CacheSession {
		t.Fatalf("online actions = %+v", a)
	}
}

func TestUnifiedSearchIsolatesProviderFailures(t *testing.T) {
	t.Parallel()
	failed := SoulseekClientSearch(discoveryProviderStub{err: ports.ErrSourceUnavailable})
	slow := SoulseekClientSearch(clientSearcherStub{"slow", func(ctx context.Context, _ domain.SearchQuery) ([]domain.TrackSource, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	slow.Timeout = 10 * time.Millisecond
	healthy := SoulseekClientSearch(clientSearcherStub{"healthy", func(_ context.Context, q domain.SearchQuery) ([]domain.TrackSource, error) {
		if q.Limit != 200 {
			t.Errorf("limit = %d", q.Limit)
		}
		return []domain.TrackSource{{Track: domain.Track{ID: "available", Title: "Song"}}}, nil
	}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	service := NewUnifiedSearchService(&searchPageStub{}, failed, slow, healthy)
	result, err := service.Search(ctx, domain.User{Role: domain.UserRoleAdmin}, ports.CatalogSearch{Text: strings.Repeat("ё", 200), SongCount: 500})
	if err != nil || len(result.Songs) != 1 || result.Songs[0].Track.ID != "available" || !result.Songs[0].External.CanAddToLibrary {
		t.Fatalf("result = %+v, error = %v", result, err)
	}
}

func TestUnifiedSearchCancelsExternalRequests(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	provider := SoulseekClientSearch(clientSearcherStub{"cancel", func(searchCtx context.Context, _ domain.SearchQuery) ([]domain.TrackSource, error) {
		cancel()
		if !errors.Is(searchCtx.Err(), context.Canceled) {
			t.Error("provider lost request cancellation")
		}
		return nil, searchCtx.Err()
	}})
	service := NewUnifiedSearchService(&searchPageStub{}, provider)
	_, err := service.Search(ctx, domain.User{Role: domain.UserRoleAdmin}, ports.CatalogSearch{Text: "song", SongCount: 10})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestUnifiedSearchAppliesProviderSpecificAccessAndQueryLimits(t *testing.T) {
	t.Parallel()
	const otherPermission domain.Permission = "other.client-search"
	peer := SoulseekClientSearch(discoveryProviderStub{search: func(domain.SearchQuery) ([]domain.TrackSource, error) {
		t.Error("Soulseek received a short query")
		return nil, nil
	}})
	other := ClientSearchProvider{
		Permission: otherPermission,
		Searcher: clientSearcherStub{"other", func(context.Context, domain.SearchQuery) ([]domain.TrackSource, error) {
			return []domain.TrackSource{{Track: domain.Track{ID: "online", Title: "Go"}}}, nil
		}},
		Capabilities: func(domain.User, domain.TrackSource) SearchCapabilities {
			return SearchCapabilities{CanStream: true, CachePolicy: CacheDisabled}
		},
	}
	service := NewUnifiedSearchService(&searchPageStub{}, peer, other)
	query := ports.CatalogSearch{Text: "Go", SongCount: 2}
	user := domain.User{Permissions: []domain.Permission{domain.PermissionSoulseekClient}}
	if result, err := service.Search(t.Context(), user, query); err != nil || len(result.Songs) != 0 || service.CanSearch(user, "other") {
		t.Fatalf("unexpected access to second provider: %+v, %v", result, err)
	}
	user.Permissions = append(user.Permissions, otherPermission)
	result, err := service.Search(t.Context(), user, query)
	if err != nil || len(result.Songs) != 1 || result.Songs[0].Track.ID != "online" || !service.CanSearch(user, "other") {
		t.Fatalf("second provider missed short query: %+v, %v", result, err)
	}
}
