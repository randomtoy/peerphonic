package domain

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidCollectionQuery = errors.New("invalid collection search query")

// Normalize trims user input without changing spelling or case. Reject empty
// searches so a missing field cannot accidentally request the latest feed.
func (q CollectionSearchQuery) Normalize() (CollectionSearchQuery, error) {
	length := 0
	for _, field := range []*string{&q.Text, &q.Artist, &q.Album, &q.Author, &q.BookTitle, &q.Series} {
		*field = strings.TrimSpace(*field)
		if !utf8.ValidString(*field) || strings.IndexFunc(*field, unicode.IsControl) >= 0 {
			return CollectionSearchQuery{}, ErrInvalidCollectionQuery
		}
		length += utf8.RuneCountInString(*field)
	}
	if length == 0 || length > 512 {
		return CollectionSearchQuery{}, ErrInvalidCollectionQuery
	}
	music := q.Artist != "" || q.Album != "" || q.Discography
	books := q.Author != "" || q.BookTitle != "" || q.Series != ""
	switch q.Scope {
	case SearchMusic:
		if books {
			return CollectionSearchQuery{}, ErrInvalidCollectionQuery
		}
	case SearchAudiobooks:
		if music {
			return CollectionSearchQuery{}, ErrInvalidCollectionQuery
		}
	case SearchAllCollections:
		// All supplied hints are combined into a single text query.
	default:
		return CollectionSearchQuery{}, ErrInvalidCollectionQuery
	}
	return q, nil
}
