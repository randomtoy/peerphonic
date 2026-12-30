package torznab

import (
	"slices"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

const jackettCaps = `<?xml version="1.0" encoding="UTF-8"?>
<caps><server title="Jackett"/><searching>
<search available="yes" supportedParams="q"/>
<music-search available="no" supportedParams="artist,album"/>
<audio-search available="yes" supportedParams="q, artist, ALBUM"/>
<book-search available="no" supportedParams="q"/>
</searching><categories><category id="3000"><subcat id="3030"/><subcat id="3030"/></category></categories></caps>`

const prowlarrCaps = `<caps><searching>
<search available="yes" supportedParams="q"/>
<music-search available="yes" supportedParams="q,artist"/>
<book-search available="yes" supportedParams="q,author,title"/>
</searching><categories><category id="3030"/></categories></caps>`

func TestCapabilitySearchModes(t *testing.T) {
	album := domain.CollectionSearchQuery{Scope: domain.SearchMusic, Artist: "Алиса", Album: "Альбом"}
	book := domain.CollectionSearchQuery{Scope: domain.SearchAudiobooks, Author: "Автор", BookTitle: "Название"}
	for _, tc := range []struct {
		xml   string
		query domain.CollectionSearchQuery
		want  string
	}{
		{jackettCaps, album, "music"},
		{prowlarrCaps, album, "search"},
		{prowlarrCaps, domain.CollectionSearchQuery{Scope: domain.SearchMusic, Artist: "Артист"}, "music"},
		{jackettCaps, book, "search"},
		{prowlarrCaps, book, "book"},
		{prowlarrCaps, domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: "Роман"}, "search"},
		{`<caps><searching><music-search available="no" supportedParams="artist,album"/></searching></caps>`, album, ""},
	} {
		c := parseCapabilities([]byte(tc.xml))
		if c == nil || SearchMode(*c, tc.query) != tc.want {
			t.Errorf("capabilities %+v, query %+v: want %q", c, tc.query, tc.want)
		}
	}
	c := parseCapabilities([]byte(jackettCaps))
	if c == nil || !slices.Equal(c.Categories, []int{3000, 3030}) {
		t.Fatalf("categories: %+v", c)
	}
	for _, data := range []string{"<html/>", "<caps/>", "<caps><searching>"} {
		if parseCapabilities([]byte(data)) != nil {
			t.Fatalf("accepted %q", data)
		}
	}
}

func TestSearchCategoriesDoNotBroadenExplicitFilters(t *testing.T) {
	c := parseCapabilities([]byte(jackettCaps))
	if got, ok := SearchCategories(*c, []int{3030, 9000}); !ok || !slices.Equal(got, []int{3030}) {
		t.Fatalf("selected categories: %v, %v", got, ok)
	}
	if _, ok := SearchCategories(*c, []int{9000}); ok {
		t.Fatal("unsupported category allowed an unfiltered search")
	}
	c.Categories = nil
	if got, ok := SearchCategories(*c, []int{3030}); !ok || !slices.Equal(got, []int{3030}) {
		t.Fatal("lost explicit categories when capabilities were incomplete")
	}
}
