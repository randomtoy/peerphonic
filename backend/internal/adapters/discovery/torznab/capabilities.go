package torznab

import (
	"encoding/xml"
	"slices"
	"strconv"
	"strings"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type searchMode struct {
	Available string `xml:"available,attr"`
	Params    string `xml:"supportedParams,attr"`
}

func (m searchMode) enabled() bool {
	return strings.EqualFold(m.Available, "yes") || strings.EqualFold(m.Available, "true") || m.Available == "1"
}

func (m searchMode) supports(name string) bool {
	if m.enabled() {
		for param := range strings.SplitSeq(m.Params, ",") {
			if strings.EqualFold(strings.TrimSpace(param), name) {
				return true
			}
		}
	}
	return false
}

type capabilitiesXML struct {
	XMLName xml.Name `xml:"caps"`
	Limits  struct {
		Max string `xml:"max,attr"`
	} `xml:"limits"`
	Searching *struct {
		Text  searchMode `xml:"search"`
		Music searchMode `xml:"music-search"`
		Audio searchMode `xml:"audio-search"`
		Book  searchMode `xml:"book-search"`
	} `xml:"searching"`
	Categories []struct {
		ID            int `xml:"id,attr"`
		Subcategories []struct {
			ID int `xml:"id,attr"`
		} `xml:"subcat"`
	} `xml:"categories>category"`
}

func parseCapabilities(data []byte) *ports.IndexerCapabilities {
	var doc capabilitiesXML
	if xml.Unmarshal(data, &doc) != nil || doc.Searching == nil {
		return nil
	}
	m := doc.Searching.Music
	if !m.enabled() {
		m = doc.Searching.Audio
	}
	b := doc.Searching.Book
	caps := &ports.IndexerCapabilities{
		Text: doc.Searching.Text.enabled(), Music: m.enabled(), MusicQuery: m.supports("q"),
		Artist: m.supports("artist"), Album: m.supports("album"),
		Book: b.enabled(), BookQuery: b.supports("q"), Author: b.supports("author"), Title: b.supports("title"),
		Categories: []int{},
	}
	if limit, err := strconv.Atoi(doc.Limits.Max); err == nil && limit > 0 {
		caps.MaxResults = limit
	}
	for _, cat := range doc.Categories {
		if cat.ID > 0 {
			caps.Categories = append(caps.Categories, cat.ID)
		}
		for _, sub := range cat.Subcategories {
			if sub.ID > 0 {
				caps.Categories = append(caps.Categories, sub.ID)
			}
		}
	}
	slices.Sort(caps.Categories)
	caps.Categories = slices.Compact(caps.Categories)
	return caps
}

// SearchMode chooses a supported Torznab operation without dropping query
// fields. An empty result means there is no compatible search mode.
func SearchMode(c ports.IndexerCapabilities, q domain.CollectionSearchQuery) string {
	switch q.Scope {
	case domain.SearchMusic:
		if c.Music && (q.Artist == "" || c.Artist) && (q.Album == "" || c.Album) &&
			((q.Text == "" && !q.Discography) || c.MusicQuery) {
			return "music"
		}
	case domain.SearchAudiobooks:
		if c.Book && (q.Author == "" || c.Author) && (q.BookTitle == "" || c.Title) &&
			((q.Text == "" && q.Series == "") || c.BookQuery) {
			return "book"
		}
	}
	if c.Text {
		return "search"
	}
	return ""
}

// SearchCategories keeps an explicit selection within the advertised set.
// A false result means the indexer must be skipped, never searched unfiltered.
func SearchCategories(c ports.IndexerCapabilities, selected []int) ([]int, bool) {
	if len(selected) == 0 || len(c.Categories) == 0 {
		return selected, true
	}
	var categories []int
	for _, id := range selected {
		if slices.Contains(c.Categories, id) {
			categories = append(categories, id)
		}
	}
	return categories, len(categories) != 0
}
