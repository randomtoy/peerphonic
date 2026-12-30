package torznab

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strconv"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

var errInvalidFeed = errors.New("invalid Torznab feed")

type searchPage struct {
	ports.CollectionSearchPage
	details map[string]OfferDetails
}

// Decode one item at a time. Count raw items for pagination even if some lack
// a usable location or do not match the selected scope.
func parseFeed(ctx context.Context, data []byte, origin domain.OfferRef, key string, scope domain.CollectionSearchScope, offset, limit int) (searchPage, error) {
	decoder := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\uFEFF"))))
	page := searchPage{details: make(map[string]OfferDetails)}
	page.Collections = []domain.DiscoveredCollection{}
	var total *int64
	count, depth := 0, 0
	rss, channel := false, false
	for {
		if err := ctx.Err(); err != nil {
			return searchPage{}, err
		}
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return searchPage{}, errInvalidFeed
		}
		switch elem := token.(type) {
		case xml.StartElement:
			switch {
			case depth == 0:
				if rss || elem.Name.Local != "rss" {
					return searchPage{}, errInvalidFeed
				}
				rss = true
				depth++
			case depth == 1 && elem.Name.Local == "channel":
				if channel {
					return searchPage{}, errInvalidFeed
				}
				channel = true
				depth++
			case depth == 2 && elem.Name.Local == "response":
				var response struct {
					Total  string `xml:"total,attr"`
					Offset string `xml:"offset,attr"`
				}
				if decoder.DecodeElement(&response, &elem) != nil {
					return searchPage{}, errInvalidFeed
				}
				total = number(response.Total)
				if got := number(response.Offset); got != nil && *got != int64(offset) {
					return searchPage{}, errInvalidFeed
				}
			case depth == 2 && elem.Name.Local == "item" && count < limit:
				var item feedItem
				if decoder.DecodeElement(&item, &elem) != nil {
					return searchPage{}, errInvalidFeed
				}
				count++
				result, details, ok := item.collection(origin, key)
				if ok && scope.Includes(result.ContentKind) {
					page.Collections = append(page.Collections, result)
					page.details[result.Offers[0].Ref.Key] = details
				}
			default:
				if decoder.Skip() != nil {
					return searchPage{}, errInvalidFeed
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(elem)) != 0 {
				return searchPage{}, errInvalidFeed
			}
		}
	}
	if !channel || depth != 0 {
		return searchPage{}, errInvalidFeed
	}
	next := offset + count
	if count > 0 && ((total != nil && int64(next) < *total) || (total == nil && count == limit)) {
		page.NextCursor = strconv.Itoa(next)
	}
	return page, nil
}
