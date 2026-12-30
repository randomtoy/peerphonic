package torznab

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestSearchParameters(t *testing.T) {
	caps := parseCapabilities([]byte(`<caps><limits max="25"/><searching>
		<search available="yes" supportedParams="q"/>
		<music-search available="yes" supportedParams="q,artist,album"/>
		<book-search available="yes" supportedParams="author,title,q"/>
	</searching><categories><category id="2000"/><category id="3000"><subcat id="3030"/><subcat id="3040"/></category></categories></caps>`))
	for _, tc := range []struct {
		name  string
		query domain.CollectionSearchQuery
		want  url.Values
	}{
		{"album", domain.CollectionSearchQuery{Scope: domain.SearchMusic, Artist: "  А & Б + В ", Album: "Лето"},
			url.Values{"t": {"music"}, "artist": {"А & Б + В"}, "album": {"Лето"}, "cat": {"3000,3040"}}},
		{"discography", domain.CollectionSearchQuery{Scope: domain.SearchMusic, Artist: "Оркестр", Discography: true},
			url.Values{"t": {"music"}, "artist": {"Оркестр"}, "q": {"дискография"}, "cat": {"3000,3040"}}},
		{"audiobook", domain.CollectionSearchQuery{Scope: domain.SearchAudiobooks, Author: "Автор", BookTitle: "Книга", Series: "Цикл I"},
			url.Values{"t": {"book"}, "author": {"Автор"}, "title": {"Книга"}, "q": {"Цикл I"}, "cat": {"3030"}}},
		{"all", domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: "Зима"},
			url.Values{"t": {"search"}, "q": {"Зима"}, "cat": {"3000,3030,3040"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := searchParameters(tc.query, *caps, nil, "75", 200)
			tc.want.Set("offset", "75")
			tc.want.Set("limit", "25")
			if err != nil || got.Encode() != tc.want.Encode() {
				t.Fatalf("got %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestSearchFallsBackWithoutDroppingFields(t *testing.T) {
	caps := ports.IndexerCapabilities{Text: true, Music: true, Artist: true, Categories: []int{3000, 3030, 3040}}
	for _, tc := range []struct {
		q    domain.CollectionSearchQuery
		want string
	}{
		{domain.CollectionSearchQuery{Scope: domain.SearchMusic, Artist: "Group", Album: "Record", Discography: true}, "Group Record discography"},
		{domain.CollectionSearchQuery{Scope: domain.SearchAudiobooks, Author: "Автор", BookTitle: "Название", Series: "Серия"}, "Автор Название Серия"},
	} {
		got, err := searchParameters(tc.q, caps, []int{3000, 9999}, "", 200)
		if err != nil || got.Get("t") != "search" || got.Get("q") != tc.want || got.Get("limit") != "100" || strings.Contains(got.Get("cat"), "9999") {
			t.Fatalf("fallback: %v, %v", got, err)
		}
	}
}

func TestRejectInvalidSearchBeforeRequest(t *testing.T) {
	caps := ports.IndexerCapabilities{Text: true, Categories: []int{3030}}
	for _, q := range []domain.CollectionSearchQuery{
		{Scope: domain.SearchAllCollections, Text: "   "},
		{Scope: domain.SearchMusic, Author: "Автор"},
		{Scope: domain.SearchAudiobooks, Album: "Альбом"},
		{Scope: "invalid", Text: "Лето"},
		{Scope: domain.SearchAllCollections, Text: strings.Repeat("ё", 513)},
		{Scope: domain.SearchMusic, Text: "A\x00B"},
	} {
		if _, err := searchParameters(q, caps, nil, "", 5); !errors.Is(err, domain.ErrInvalidCollectionQuery) {
			t.Fatalf("invalid query: %v", err)
		}
	}
	q := domain.CollectionSearchQuery{Scope: domain.SearchMusic, Text: "Test"}
	if _, err := searchParameters(q, caps, nil, "-1", 5); !errors.Is(err, errInvalidPage) {
		t.Fatal("accepted negative offset")
	}
	if _, err := searchParameters(q, caps, []int{3030}, "", 5); !errors.Is(err, ports.ErrUnsupportedSearch) {
		t.Fatal("broadened incompatible category")
	}
}
