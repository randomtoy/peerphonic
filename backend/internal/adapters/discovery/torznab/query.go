package torznab

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const (
	audio     = 3000
	audiobook = 3030
	pageLimit = 100
)

var errInvalidPage = errors.New("invalid discovery page")

func searchParameters(q domain.CollectionSearchQuery, caps ports.IndexerCapabilities, selected []int, cursor string, limit int) (url.Values, error) {
	q, err := q.Normalize()
	if err != nil {
		return nil, err
	}
	offset, err := parseOffset(cursor)
	if err != nil || limit <= 0 {
		return nil, errInvalidPage
	}
	limit = min(limit, pageLimit)
	if caps.MaxResults > 0 {
		limit = min(limit, caps.MaxResults)
	}
	mode := SearchMode(caps, q)
	cats, ok := categoriesForScope(caps, selected, q.Scope)
	if !ok || mode == "" {
		return nil, ports.ErrUnsupportedSearch
	}
	p := url.Values{"t": {mode}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	var text []string
	add := func(parts ...string) {
		for _, part := range parts {
			if part != "" {
				text = append(text, part)
			}
		}
	}
	add(q.Text)
	switch mode {
	case "music":
		if q.Artist != "" {
			p.Set("artist", q.Artist)
		}
		if q.Album != "" {
			p.Set("album", q.Album)
		}
	case "book":
		if q.Author != "" {
			p.Set("author", q.Author)
		}
		if q.BookTitle != "" {
			p.Set("title", q.BookTitle)
		}
		add(q.Series)
	case "search":
		add(q.Artist, q.Album, q.Author, q.BookTitle, q.Series)
	}
	if q.Discography {
		term := "discography"
		if strings.ContainsFunc(strings.Join([]string{q.Artist, q.Album, q.Text}, " "), func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) {
			term = "дискография"
		}
		add(term)
	}
	if len(text) > 0 {
		p.Set("q", strings.Join(text, " "))
	}
	if len(cats) > 0 {
		ids := make([]string, len(cats))
		for i, id := range cats {
			ids[i] = strconv.Itoa(id)
		}
		p.Set("cat", strings.Join(ids, ","))
	}
	return p, nil
}

func parseOffset(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(cursor, 10, 31)
	if err != nil {
		return 0, errInvalidPage
	}
	return int(n), nil
}

// Category 3000 covers all audio. Narrow it to 3030 when the indexer
// advertises audiobooks separately. Never silently widen a configured list.
func categoriesForScope(caps ports.IndexerCapabilities, selected []int, scope domain.CollectionSearchScope) ([]int, bool) {
	cats, ok := SearchCategories(caps, selected)
	if !ok {
		return nil, false
	}
	if len(cats) == 0 {
		// Even "all" is an audio search. Prefer the advertised audio
		// categories over unrelated sections of a mixed indexer.
		for _, id := range caps.Categories {
			if id >= audio && id < 4000 {
				cats = append(cats, id)
			}
		}
		if len(cats) == 0 {
			return nil, true
		}
	}
	var out []int
	for _, id := range cats {
		switch scope {
		case domain.SearchMusic:
			if id == audiobook {
				continue
			}
		case domain.SearchAudiobooks:
			if id == audio && slices.Contains(caps.Categories, audiobook) {
				id = audiobook
			}
			if id > audio && id < 4000 && id != audiobook {
				continue
			}
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, len(out) > 0
}
