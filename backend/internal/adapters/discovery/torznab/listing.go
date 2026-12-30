package torznab

import (
	"crypto/rand"
	"encoding/hex"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// OfferDetails stays with the search that produced the opaque OfferRef.
// Retrieval addresses can contain credentials and never enter the catalog.
type OfferDetails struct {
	ports.TorrentOfferStats
	Peers        *int64
	infoHash     string
	hashConflict bool
	torrentURL   string
	magnet       string
}

type feedItem struct {
	Title      string   `xml:"title"`
	Link       string   `xml:"link"`
	Date       string   `xml:"pubDate"`
	Size       string   `xml:"size"`
	Categories []string `xml:"category"`
	Jackett    string   `xml:"jackettindexer"`
	Prowlarr   string   `xml:"prowlarrindexer"`
	Enclosure  struct {
		URL    string `xml:"url,attr"`
		Length string `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`
	Attributes []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `xml:"attr"`
}

func number(values ...string) *int64 {
	for _, value := range values {
		if n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && n >= 0 {
			return &n
		}
	}
	return nil
}

func publicationDate(raw string) *time.Time {
	t, err := mail.ParseDate(raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil
		}
	}
	t = t.UTC()
	return &t
}

func (d *OfferDetails) addLocation(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return
	}
	switch u.Scheme {
	case "http", "https":
		if d.torrentURL == "" && u.Hostname() != "" {
			d.torrentURL = raw
		}
	case "magnet":
		if magnet, err := metainfo.ParseMagnetUri(raw); err == nil && d.magnet == "" {
			d.magnet = raw
			d.infoHash = magnet.InfoHash.HexString()
		}
	}
}

func (item feedItem) collection(origin domain.OfferRef, key string) (domain.DiscoveredCollection, OfferDetails, bool) {
	var details OfferDetails
	var empty domain.DiscoveredCollection
	if strings.EqualFold(item.Enclosure.Type, "application/x-nzb") {
		return empty, details, false
	}
	attrs := make(map[string]string)
	for _, a := range item.Attributes {
		name := strings.ToLower(strings.TrimSpace(a.Name))
		value := strings.TrimSpace(a.Value)
		if name == "category" {
			item.Categories = append(item.Categories, value)
		} else {
			attrs[name] = value
		}
	}
	details.addLocation(item.Enclosure.URL)
	details.addLocation(item.Link)
	details.addLocation(attrs["magneturl"])
	switch {
	case details.torrentURL != "":
		origin.Method = "torrent"
	case details.magnet != "":
		origin.Method = "magnet"
	default:
		return empty, details, false
	}
	// The source may reflect the request or an error in a display field.
	display := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" || (key != "" && (strings.Contains(value, key) || strings.Contains(value, url.QueryEscape(key)))) {
			return ""
		}
		lower := strings.ToLower(value)
		if strings.Contains(lower, "magnet:") || strings.Contains(lower, "://") || strings.Contains(lower, "apikey=") {
			return ""
		}
		return value
	}
	title := display(item.Title)
	if title == "" {
		return empty, details, false
	}
	if hash := strings.ToLower(attrs["infohash"]); len(hash) == 40 {
		if _, err := hex.DecodeString(hash); err == nil {
			if details.infoHash != "" && details.infoHash != hash {
				// Conflicting identifiers cannot establish a safe match.
				details.hashConflict = true
				details.infoHash = ""
			} else {
				details.infoHash = hash
			}
		}
	}
	if details.infoHash == "0000000000000000000000000000000000000000" {
		details.infoHash = ""
	}
	details.Seeders = number(attrs["seeders"])
	details.Peers = number(attrs["peers"])
	if factor, err := strconv.ParseFloat(attrs["downloadvolumefactor"], 64); err == nil && factor >= 0 {
		free := factor == 0
		details.Freeleech = &free
	}
	details.Format = strings.ToLower(display(attrs["format"]))
	if details.Format == "" {
		details.Format = strings.ToLower(formatPattern.FindString(title))
	}
	name := display(item.Jackett)
	if name == "" {
		name = display(item.Prowlarr)
	}
	origin.Key = rand.Text()
	offer := domain.SourceOffer{Ref: origin, Title: title, IndexerName: name,
		SizeBytes: number(item.Size, attrs["size"], item.Enclosure.Length), PublishedAt: publicationDate(item.Date)}
	meta := domain.CollectionMetadata{Title: title, Artist: display(attrs["artist"]), Album: display(attrs["album"]),
		Author: display(attrs["author"]), Series: display(attrs["series"])}
	if year := number(attrs["year"]); year != nil && *year >= 1000 && *year <= 9999 {
		meta.Year = int(*year)
	}
	classify(&meta, item.Categories)
	collection, err := domain.NewDiscoveredCollection(meta, offer)
	return collection, details, err == nil
}

var (
	formatPattern = regexp.MustCompile(`(?i)\b(flac|mp3|aac|ogg|opus|alac|wav|ape|m4a|m4b)\b`)
	musicMarker   = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(discography|дискография|album|альбом|single|сингл|compilation|сборник)(?:$|[^\pL\pN])`)
	seriesMarker  = regexp.MustCompile(`(?i)(?:^|[^\pL])(цикл|серия|series)(?:$|[^\pL])`)
	bookMarker    = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(аудиокниг[аи]?|audiobooks?|читает|narrated by)(?:$|[^\pL\pN])`)
)

// Neither the requested scope nor a filename codec establishes content type.
func classify(meta *domain.CollectionMetadata, categories []string) {
	book := meta.Author != "" || meta.Series != "" || bookMarker.MatchString(meta.Title)
	audioCategory := false
	for _, category := range categories {
		switch strings.TrimSpace(category) {
		case "3030":
			book = true
		case "3000", "3010", "3040", "3050", "3060":
			audioCategory = true
		}
	}
	marker := musicMarker.FindStringSubmatch(meta.Title)
	// A collection of narrated books may also be called a compilation.
	compilation := len(marker) > 0 && (strings.EqualFold(marker[1], "сборник") || strings.EqualFold(marker[1], "compilation"))
	music := meta.Artist != "" || meta.Album != "" || (len(marker) > 0 && !(book && compilation))
	if audioCategory && !book && !music {
		// Common tracker listings only provide "Artist - Album" and a
		// category. Keep the display title intact until preview.
		left, right, ok := strings.Cut(meta.Title, " - ")
		music = ok && strings.TrimSpace(left) != "" && strings.TrimSpace(right) != ""
	}
	if music == book {
		return
	}
	if book {
		meta.ContentKind = domain.ContentAudiobook
		if seriesMarker.MatchString(meta.Title) {
			meta.CollectionKind = domain.CollectionBookSeries
		} else if compilation && meta.Author != "" {
			meta.CollectionKind = domain.CollectionAuthorCollection
		} else if !compilation && meta.Author != "" {
			meta.CollectionKind = domain.CollectionBook
		}
		return
	}
	meta.ContentKind = domain.ContentMusic
	if len(marker) > 0 {
		switch strings.ToLower(marker[1]) {
		case "дискография", "discography":
			meta.CollectionKind = domain.CollectionDiscography
		case "альбом", "album":
			meta.CollectionKind = domain.CollectionAlbum
		case "single", "сингл":
			meta.CollectionKind = domain.CollectionSingle
		case "compilation", "сборник":
			meta.CollectionKind = domain.CollectionCompilation
		}
	} else if meta.Album != "" {
		meta.CollectionKind = domain.CollectionAlbum
	}
}
