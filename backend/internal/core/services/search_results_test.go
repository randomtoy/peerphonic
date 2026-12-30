package services

import (
	"testing"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type resultStats struct {
	ports.IndexerSearchProvider
	offers map[string]ports.TorrentOfferStats
}

func (r resultStats) TorrentStats(ref domain.OfferRef) ports.TorrentOfferStats {
	return r.offers[ref.Key]
}

func TestSearchFiltersSelectOffersBeforePaging(t *testing.T) {
	zero, ten, free := int64(0), int64(10), true
	stats := resultStats{offers: map[string]ports.TorrentOfferStats{
		"a": {Format: "flac", Seeders: &zero, Freeleech: &free},
		"b": {Format: "mp3", Seeders: &ten},
	}}
	search := &CollectionSearch{provider: stats}
	list := []domain.DiscoveredCollection{
		{ID: "unknown", CollectionMetadata: domain.CollectionMetadata{Title: "Зима", ContentKind: domain.ContentUnknown, CollectionKind: domain.CollectionUnknown}, Offers: []domain.SourceOffer{{}}},
		{ID: "book", CollectionMetadata: domain.CollectionMetadata{Title: "Зима", Author: "Иванов", Series: "Времена года", Year: 2000, ContentKind: domain.ContentAudiobook, CollectionKind: domain.CollectionBookSeries}, Offers: []domain.SourceOffer{
			{Ref: domain.OfferRef{ConnectionID: "home", IndexerID: "7", Key: "a"}, SizeBytes: &ten},
			{Ref: domain.OfferRef{ConnectionID: "other", IndexerID: "7", Key: "b"}},
		}},
	}
	for _, tc := range []struct {
		name      string
		filter    *SearchFilters
		total     int
		id, offer string
	}{
		{"saved defaults", nil, 1, "book", "b"},
		{"clear defaults", &SearchFilters{}, 2, "unknown", ""},
		{"unknown content", &SearchFilters{ContentKind: domain.ContentUnknown}, 1, "unknown", ""},
		{"independent content", &SearchFilters{ContentKind: domain.ContentMusic, DiscoveryFilters: ports.DiscoveryFilters{CollectionKind: domain.CollectionBookSeries}}, 0, "", ""},
		{"same offer", &SearchFilters{DiscoveryFilters: ports.DiscoveryFilters{FreeleechOnly: true, MinSeeders: 1}}, 0, "", ""},
		{"both ids", &SearchFilters{ConnectionID: "other", IndexerID: "7"}, 1, "book", "b"},
		{"unknowns excluded", &SearchFilters{DiscoveryFilters: ports.DiscoveryFilters{ToYear: 1999}}, 0, "", ""},
		{"size upper bound", &SearchFilters{DiscoveryFilters: ports.DiscoveryFilters{MaxSizeBytes: 9}}, 0, "", ""},
		{"case and boundaries", &SearchFilters{Author: " ИВАН ", Series: "ГОДА", ContentKind: domain.ContentAudiobook, DiscoveryFilters: ports.DiscoveryFilters{
			CollectionKind: domain.CollectionBookSeries, FromYear: 2000, ToYear: 2000, MinSizeBytes: 10, MaxSizeBytes: 10, Formats: []string{"ogg", "FLAC"}, FreeleechOnly: true,
		}}, 1, "book", "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := SearchSnapshot{Results: list, Defaults: ports.DiscoveryFilters{MinSeeders: 1}}
			v.selectPage(search, SearchOptions{Limit: 1, Sort: "title", Filters: tc.filter})
			if v.Total != tc.total || len(v.Results) != min(1, tc.total) {
				t.Fatalf("unexpected page: %+v", v)
			}
			if tc.total > 0 && (v.Results[0].ID != tc.id || len(v.Results[0].Offers) != 1 || v.Results[0].Offers[0].Ref.Key != tc.offer) {
				t.Fatalf("unexpected offers: %+v", v.Results)
			}
			if len(list[1].Offers) != 2 || list[1].Offers[0].Ref.Key != "a" {
				t.Fatal("session offers changed")
			}
		})
	}
}

func TestSearchSortOrdersAndStablePages(t *testing.T) {
	zero, high := int64(0), int64(100)
	old, newer := time.Unix(100, 0), time.Unix(200, 0)
	search := &CollectionSearch{query: domain.CollectionSearchQuery{Text: "зИма"}, provider: resultStats{offers: map[string]ports.TorrentOfferStats{
		"a": {Seeders: &zero}, "b": {Seeders: &high}, "c": {Seeders: &high},
	}}}
	item := func(id, title string, year int, size *int64, date *time.Time) domain.DiscoveredCollection {
		return domain.DiscoveredCollection{ID: id, CollectionMetadata: domain.CollectionMetadata{Title: title, Year: year}, Offers: []domain.SourceOffer{{Ref: domain.OfferRef{Key: id}, SizeBytes: size, PublishedAt: date}}}
	}
	list := []domain.DiscoveredCollection{
		item("u", "", 0, nil, nil), item("a", "Зима", 2020, &high, &old), item("b", "зима", 1990, &zero, &newer), item("c", "Альбом Зима", 2020, &high, &old),
	}
	for _, tc := range []struct{ sort, order, want string }{
		{"", "", "bacu"}, {"relevance", "desc", "bacu"}, {"title", "", "cabu"}, {"title", "desc", "abcu"},
		{"size", "asc", "bacu"}, {"size", "desc", "acbu"}, {"year", "asc", "bacu"}, {"year", "", "acbu"},
		{"publishedAt", "asc", "acbu"}, {"publishedAt", "desc", "bacu"}, {"seeders", "asc", "abcu"}, {"seeders", "", "bcau"},
	} {
		t.Run(tc.sort+"_"+tc.order, func(t *testing.T) {
			var got []byte
			for offset := 0; offset <= len(list); offset += 2 {
				v := SearchSnapshot{Results: list}
				v.selectPage(search, SearchOptions{Limit: 2, Offset: offset, Sort: tc.sort, Order: tc.order})
				for _, item := range v.Results {
					got = append(got, item.ID...)
				}
			}
			if string(got) != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}
