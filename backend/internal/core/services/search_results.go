package services

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

var ErrInvalidSearchOptions = errors.New("invalid search filters or sort order")

type SearchOptions struct {
	AnchorID      string
	Offset, Limit int
	Sort, Order   string
	Filters       *SearchFilters // nil uses the defaults captured when the session started
}

type SearchFilters struct {
	ports.DiscoveryFilters
	ContentKind             domain.ContentKind
	ConnectionID, IndexerID string
	Author, Series          string
}

func (o SearchOptions) valid() bool {
	switch o.Sort {
	case "", "relevance", "title", "size", "seeders", "publishedAt", "year":
	default:
		return false
	}
	if o.Order != "" && o.Order != "asc" && o.Order != "desc" {
		return false
	}
	if o.Offset < 0 || o.Limit < 1 || o.Limit > 50 {
		return false
	}
	f := o.Filters
	return f == nil || validDiscoveryFilters(f.DiscoveryFilters) &&
		(f.ContentKind == "" || domain.SearchAllCollections.Includes(f.ContentKind)) &&
		(f.IndexerID == "") == (f.ConnectionID == "")
}

func (f SearchFilters) includes(c domain.DiscoveredCollection) bool {
	return (f.ContentKind == "" || c.ContentKind == f.ContentKind) &&
		(f.CollectionKind == "" || c.CollectionKind == f.CollectionKind) &&
		(f.FromYear == 0 || c.Year >= f.FromYear) &&
		(f.ToYear == 0 || c.Year > 0 && c.Year <= f.ToYear) &&
		(f.Author == "" || strings.Contains(strings.ToLower(c.Author), f.Author)) &&
		(f.Series == "" || strings.Contains(strings.ToLower(c.Series), f.Series))
}

func (f SearchFilters) matches(offer domain.SourceOffer, stats ports.TorrentOfferStats) bool {
	if f.IndexerID != "" && (offer.Ref.IndexerID != f.IndexerID || offer.Ref.ConnectionID != f.ConnectionID) {
		return false
	}
	if f.MinSizeBytes > 0 || f.MaxSizeBytes > 0 {
		if offer.SizeBytes == nil || *offer.SizeBytes < f.MinSizeBytes || f.MaxSizeBytes > 0 && *offer.SizeBytes > f.MaxSizeBytes {
			return false
		}
	}
	if f.MinSeeders > 0 && (stats.Seeders == nil || *stats.Seeders < int64(f.MinSeeders)) {
		return false
	}
	if f.FreeleechOnly && (stats.Freeleech == nil || !*stats.Freeleech) {
		return false
	}
	return len(f.Formats) == 0 || slices.ContainsFunc(f.Formats, func(format string) bool {
		return strings.EqualFold(strings.TrimSpace(format), stats.Format)
	})
}

type rankedCollection struct {
	collection    domain.DiscoveredCollection
	title         string
	score         int
	seeders, size *int64
	published     *time.Time
}

func (v *SearchSnapshot) selectPage(search *CollectionSearch, options SearchOptions) {
	f := SearchFilters{DiscoveryFilters: v.Defaults}
	if options.Filters != nil {
		f = *options.Filters
	}
	f.Author = strings.ToLower(strings.TrimSpace(f.Author))
	f.Series = strings.ToLower(strings.TrimSpace(f.Series))
	reader, _ := search.provider.(ports.TorrentStatsReader)
	relevance := rankQuery(search.query)
	rows := make([]rankedCollection, 0, len(v.Results))
	for _, c := range v.Results {
		if !f.includes(c) {
			continue
		}
		row := rankedCollection{collection: c}
		row.collection.Offers = nil
		// All offer predicates must hold on the same offer. Never combine
		// freeleech from one indexer with the seeder count of another.
		for _, offer := range c.Offers {
			var stats ports.TorrentOfferStats
			if reader != nil {
				stats = reader.TorrentStats(offer.Ref)
			}
			if !f.matches(offer, stats) {
				continue
			}
			row.collection.Offers = append(row.collection.Offers, offer)
			if stats.Seeders != nil && (row.seeders == nil || *stats.Seeders > *row.seeders) {
				row.seeders = stats.Seeders
			}
			if offer.SizeBytes != nil && row.size == nil {
				row.size = offer.SizeBytes
			}
			if offer.PublishedAt != nil && (row.published == nil || offer.PublishedAt.After(*row.published)) {
				row.published = offer.PublishedAt
			}
		}
		if len(row.collection.Offers) == 0 {
			continue
		}
		switch options.Sort {
		case "title":
			row.title = strings.ToLower(c.Title)
		case "", "relevance":
			row.score = relevance(c)
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, options.compare)
	v.Total = len(rows)
	start := min(options.Offset, v.Total)
	if options.AnchorID != "" {
		for i := range rows {
			if rows[i].collection.ID == options.AnchorID {
				start = i / options.Limit * options.Limit
				break
			}
		}
	}
	v.Offset = start
	page := rows[start : start+min(options.Limit, v.Total-start)]
	v.Results = make([]domain.DiscoveredCollection, len(page))
	if reader != nil {
		v.Stats = make(map[domain.OfferRef]ports.TorrentOfferStats)
	}
	for i, row := range page {
		v.Results[i] = row.collection
		if reader != nil {
			for _, offer := range row.collection.Offers {
				v.Stats[offer.Ref] = reader.TorrentStats(offer.Ref)
			}
		}
	}
}

func (o SearchOptions) compare(a, b rankedCollection) int {
	desc := o.Order == "desc" || o.Order == "" && o.Sort != "title"
	switch o.Sort {
	case "title":
		return compareNonzero(a.title, b.title, desc)
	case "size":
		return compareOptional(a.size, b.size, desc, cmp.Compare[int64])
	case "seeders":
		return compareOptional(a.seeders, b.seeders, desc, cmp.Compare[int64])
	case "publishedAt":
		return compareOptional(a.published, b.published, desc, time.Time.Compare)
	case "year":
		x, y := a.collection.Year, b.collection.Year
		return compareNonzero(x, y, desc)
	default:
		if a.score == b.score {
			return compareOptional(a.seeders, b.seeders, true, cmp.Compare[int64])
		}
		if desc {
			return cmp.Compare(b.score, a.score)
		}
		return cmp.Compare(a.score, b.score)
	}
}

func compareNonzero[T cmp.Ordered](a, b T, desc bool) int {
	var zero T
	var x, y *T
	if a != zero {
		x = &a
	}
	if b != zero {
		y = &b
	}
	return compareOptional(x, y, desc, cmp.Compare[T])
}

func compareOptional[T any](a, b *T, desc bool, compare func(T, T) int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	case desc:
		return compare(*b, *a)
	default:
		return compare(*a, *b)
	}
}

// Exact title or metadata matches outrank a phrase, then individual words.
// Compare whole words so a short query does not match arbitrary substrings.
func rankQuery(q domain.CollectionSearchQuery) func(domain.DiscoveredCollection) int {
	words := func(text string) []string {
		return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r)
		})
	}
	terms := words(strings.Join([]string{q.Text, q.Artist, q.Album, q.Author, q.BookTitle, q.Series}, " "))
	phrase := strings.Join(terms, " ")
	return func(c domain.DiscoveredCollection) int {
		score := 0
		if q.Discography && c.CollectionKind == domain.CollectionDiscography {
			score++
		}
		if len(terms) == 0 {
			return score
		}
		var fields []string
		for _, field := range []string{c.Title, c.Artist, c.Album, c.Author, c.Series} {
			if field == "" {
				continue
			}
			value := strings.Join(words(field), " ")
			if value == phrase {
				return score + len(terms) + 2
			}
			fields = append(fields, value)
		}
		text := " " + strings.Join(fields, " ") + " "
		if strings.Contains(text, " "+phrase+" ") {
			return score + len(terms) + 1
		}
		for _, term := range terms {
			if strings.Contains(text, " "+term+" ") {
				score++
			}
		}
		return score
	}
}
