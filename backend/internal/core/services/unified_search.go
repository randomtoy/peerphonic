package services

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type searchCatalog interface {
	Search(context.Context, ports.CatalogSearch) (ports.CatalogSearchResult, error)
}

type CachePolicy string

const (
	CacheDisabled CachePolicy = "disabled"
	CacheSession  CachePolicy = "session"
	CacheShared   CachePolicy = "shared"
)

// SearchCapabilities describe an external offer at search time. Opening media
// must recheck access and enforce the selected source's storage policy.
type SearchCapabilities struct {
	CanStream       bool
	CanDownload     bool
	CanAddToLibrary bool
	CachePolicy     CachePolicy
}

type SearchHit struct {
	Track domain.Track
	// A catalog hit has no selected provider. Playback resolves it later.
	External *ExternalOffer
}

type ExternalOffer struct {
	Provider string
	SearchCapabilities
}

type ClientSearchResult struct {
	Artists []domain.Artist
	Albums  []domain.Album
	Songs   []SearchHit
}

// ClientSearchProvider binds an optional searcher to its client access rules.
// A zero timeout keeps the adapter's own deadlines and the request context.
type ClientSearchProvider struct {
	Searcher     ports.SourceSearcher
	Permission   domain.Permission
	Timeout      time.Duration
	AcceptQuery  func(string) bool // Optional provider-specific limits on trimmed text.
	Capabilities func(domain.User, domain.TrackSource) SearchCapabilities
}

func SoulseekClientSearch(searcher ports.SourceSearcher) ClientSearchProvider {
	return ClientSearchProvider{
		Searcher:   searcher,
		Permission: domain.PermissionSoulseekClient,
		AcceptQuery: func(text string) bool {
			n := utf8.RuneCountInString(text)
			return n >= 3 && n <= 200
		},
		Capabilities: func(user domain.User, _ domain.TrackSource) SearchCapabilities {
			return SearchCapabilities{
				CanStream: true, CanDownload: true, CachePolicy: CacheShared,
				CanAddToLibrary: user.HasPermission(domain.PermissionSoulseekAdd),
			}
		},
	}
}

type UnifiedSearchService struct {
	catalog   searchCatalog
	providers []ClientSearchProvider
}

func NewUnifiedSearchService(catalog searchCatalog, providers ...ClientSearchProvider) *UnifiedSearchService {
	return &UnifiedSearchService{catalog: catalog, providers: slices.Clone(providers)}
}

// CanSearch rechecks access to a temporary result by its provider name.
func (s *UnifiedSearchService) CanSearch(user domain.User, name string) bool {
	for _, provider := range s.providers {
		if provider.Searcher.Name() == name {
			return user.HasPermission(provider.Permission)
		}
	}
	return false
}

// Search applies offsets only to the catalog. External matches fill the free
// song slots on this page and never replace catalog artists, albums or tracks.
func (s *UnifiedSearchService) Search(
	ctx context.Context, user domain.User, query ports.CatalogSearch,
) (ClientSearchResult, error) {
	page, err := s.catalog.Search(ctx, query)
	if err != nil {
		return ClientSearchResult{}, fmt.Errorf("search catalog: %w", err)
	}
	result := ClientSearchResult{Artists: page.Artists, Albums: page.Albums}
	for _, track := range page.Songs {
		result.Songs = append(result.Songs, SearchHit{Track: track})
	}
	remaining := query.SongCount - len(page.Songs)
	text := strings.TrimSpace(query.Text)
	if remaining <= 0 || len(s.providers) == 0 || text == "" {
		return result, nil
	}

	// Overfetch to leave room for duplicates and unavailable offers.
	request := domain.SearchQuery{Text: text, Limit: min(remaining, 50) * 4}
	batches := s.searchProviders(ctx, user, request)
	if err := ctx.Err(); err != nil {
		return ClientSearchResult{}, err
	}

	// Merge in registration order, regardless of which request finished first.
	seen := make(map[string]bool, len(page.Songs))
	for _, track := range page.Songs {
		seen[trackSearchIdentity(track)] = true
	}
	for i, sources := range batches {
		provider := s.providers[i]
		for _, source := range sources {
			if source.Track.ID == "" || source.Availability.RequiresApproval {
				continue
			}
			key := trackSearchIdentity(source.Track)
			if seen[key] {
				continue
			}
			actions := provider.Capabilities(user, source)
			if !actions.CanStream {
				continue
			}
			seen[key] = true
			result.Songs = append(result.Songs, SearchHit{
				Track:    source.Track,
				External: &ExternalOffer{Provider: provider.Searcher.Name(), SearchCapabilities: actions},
			})
			if len(result.Songs) == query.SongCount {
				return result, nil
			}
		}
	}
	return result, nil
}

func (s *UnifiedSearchService) searchProviders(
	ctx context.Context, user domain.User, request domain.SearchQuery,
) [][]domain.TrackSource {
	batches := make([][]domain.TrackSource, len(s.providers))
	var wg sync.WaitGroup
	for i, provider := range s.providers {
		if !user.HasPermission(provider.Permission) || (provider.AcceptQuery != nil && !provider.AcceptQuery(request.Text)) {
			continue
		}
		wg.Go(func() {
			searchCtx := ctx
			if provider.Timeout > 0 {
				var cancel context.CancelFunc
				searchCtx, cancel = context.WithTimeout(ctx, provider.Timeout)
				defer cancel()
			}
			sources, err := provider.Searcher.Search(searchCtx, request)
			if err == nil && searchCtx.Err() == nil {
				batches[i] = sources
			}
		})
	}
	wg.Wait()
	return batches
}

func trackSearchIdentity(track domain.Track) string {
	return strings.ToLower(strings.Join([]string{
		strings.TrimSpace(track.Artist), strings.TrimSpace(track.Album), strings.TrimSpace(track.Title),
	}, "\x00"))
}
