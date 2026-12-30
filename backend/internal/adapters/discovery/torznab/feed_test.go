package torznab

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

const sampleRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss xmlns:t="http://torznab.com/schemas/2015/feed" xmlns:n="http://www.newznab.com/DTD/2010/feeds/attributes/">
<channel><title>Results</title><n:response offset="0" total="6"/>
<item><title><![CDATA[Зима & Весна - Дискография [FLAC]]]></title>
<jackettindexer id="source">Трекер</jackettindexer>
<pubDate>Wed, 17 Dec 2025 15:00:00 +0300</pubDate>
<link>https://host/download?apikey=private-key</link>
<enclosure url="https://host/file?apikey=private-key" length="8000000000" type="application/x-bittorrent"/>
<category>3000</category><t:attr name="category" value="3040"/>
<t:attr name="year" value="2003"/><t:attr name="artist" value="Зима"/>
<t:attr name="seeders" value="0"/><t:attr name="peers" value="4"/>
<t:attr name="downloadvolumefactor" value="0.0"/>
<t:attr name="infohash" value="ABCDEF0123456789ABCDEF0123456789ABCDEF01"/>
<extension><item><title>ignored</title></item></extension></item>
<item><title>Зима</title><prowlarrindexer id="12">Books</prowlarrindexer>
<n:attr name="category" value="3030"/><n:attr name="author" value="Автор"/>
<n:attr name="series" value="Сезоны"/><n:attr name="magneturl" value="magnet:?xt=urn:btih:0123456789012345678901234567890123456789"/>
<pubDate>n/a</pubDate><size>-1</size><n:attr name="seeders" value="bad"/></item>
<item><title>Зима [MP3]</title><link>https://host/3</link></item>
<item><title>Зима</title><category>3030</category><t:attr name="album" value="Зима"/><link>https://host/4</link></item>
<item><title>Missing location</title></item>
<item><title>private-key</title><link>https://host/6</link></item>
</channel></rss>`

func readSample(t *testing.T, scope domain.CollectionSearchScope, limit int) searchPage {
	t.Helper()
	origin := domain.OfferRef{Provider: "torznab", ConnectionID: "home", IndexerID: "source"}
	page, err := parseFeed(t.Context(), []byte(sampleRSS), origin, "private-key", scope, 0, limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestFeedSeparatesOfferDetailsAndProvisionalMetadata(t *testing.T) {
	p := readSample(t, domain.SearchAllCollections, 100)
	if len(p.Collections) != 4 || len(p.details) != 4 || p.NextCursor != "" {
		t.Fatalf("got %d collections, %d details, next %q", len(p.Collections), len(p.details), p.NextCursor)
	}
	music := p.Collections[0]
	offer := music.Offers[0]
	d := p.details[offer.Ref.Key]
	if music.ContentKind != domain.ContentMusic || music.CollectionKind != domain.CollectionDiscography || music.Artist != "Зима" || music.Year != 2003 ||
		offer.IndexerName != "Трекер" || offer.Ref.Method != "torrent" || *offer.SizeBytes != 8000000000 || offer.PublishedAt.Year() != 2025 ||
		d.Format != "flac" || *d.Seeders != 0 || *d.Peers != 4 || !*d.Freeleech || d.infoHash != "abcdef0123456789abcdef0123456789abcdef01" ||
		d.torrentURL != "https://host/file?apikey=private-key" {
		t.Fatal("incomplete music listing")
	}
	book := p.Collections[1]
	offer = book.Offers[0]
	d = p.details[offer.Ref.Key]
	if book.ContentKind != domain.ContentAudiobook || book.Author != "Автор" || book.Series != "Сезоны" ||
		offer.IndexerName != "Books" || offer.Ref.Method != "magnet" || offer.SizeBytes != nil || offer.PublishedAt != nil ||
		d.magnet == "" || d.Seeders != nil || d.Freeleech != nil {
		t.Fatal("incomplete audiobook listing")
	}
	for _, result := range p.Collections[2:] {
		if result.ContentKind != domain.ContentUnknown {
			t.Fatal("assumed a type from a codec or conflicting metadata")
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-key", "https://", "magnet:", "abcdef0123", offer.Ref.Key} {
		if strings.Contains(string(data), secret) {
			t.Fatal("private details in serialized page")
		}
	}
}

func TestFeedCursorCountsRawItems(t *testing.T) {
	p := readSample(t, domain.SearchAudiobooks, 1)
	if len(p.Collections) != 0 || len(p.details) != 0 || p.NextCursor != "1" {
		t.Fatal("filtered page lost continuation")
	}
	p = readSample(t, domain.SearchAudiobooks, 6)
	if len(p.Collections) != 1 || p.Collections[0].Author != "Автор" || p.NextCursor != "" {
		t.Fatal("unexpected audiobook page")
	}
	p = readSample(t, domain.SearchMusic, 5)
	if len(p.Collections) != 1 || p.NextCursor != "5" {
		t.Fatal("skipped items changed the offset")
	}
}

func TestEmptyOrInvalidFeed(t *testing.T) {
	parse := func(ctx context.Context, data string) (searchPage, error) {
		return parseFeed(ctx, []byte(data), domain.OfferRef{}, "", domain.SearchAllCollections, 0, 10)
	}
	for _, input := range []string{"<rss><channel/></rss>", "\uFEFF<rss><channel><item><title>Only title</title></item></channel></rss>"} {
		got, err := parse(t.Context(), input)
		if err != nil || len(got.Collections) != 0 || got.NextCursor != "" {
			t.Fatalf("expected empty page: %v", err)
		}
	}
	for _, input := range []string{"", "<rss/>", "<html/>", sampleRSS + "<error/>", "<rss><channel><item>", "<rss><channel><response offset=\"1\"/></channel></rss>"} {
		if _, err := parse(t.Context(), input); !errors.Is(err, errInvalidFeed) {
			t.Fatalf("expected safe feed error, got %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := parse(ctx, sampleRSS); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}

func TestAudiobookCollectionsDoNotBecomeMusicCompilations(t *testing.T) {
	for title, want := range map[string]domain.CollectionKind{
		"Сборник аудиокниг": domain.CollectionAuthorCollection,
		"Цикл историй":      domain.CollectionBookSeries,
		"Роман":             domain.CollectionBook,
	} {
		meta := domain.CollectionMetadata{Title: title, Author: "Автор"}
		classify(&meta, []string{"3000", "3030"})
		if meta.ContentKind != domain.ContentAudiobook || meta.CollectionKind != want {
			t.Errorf("%s: got %+v", title, meta)
		}
	}
}

func TestSameTitleAcrossAudioScopes(t *testing.T) {
	const feed = `<rss xmlns:t="http://torznab.com/schemas/2015/feed"><channel>
		<item><title>Ветер</title><link>https://host/album</link><t:attr name="album" value="Ветер"/></item>
		<item><title>Ветер</title><link>https://host/book1</link><category>3030</category></item>
		<item><title>Ветер</title><link>https://host/book2</link><category>3030</category></item>
		<item><title>Ветер</title><link>https://host/unknown</link></item>
	</channel></rss>`
	for _, tc := range []struct {
		scope domain.CollectionSearchScope
		want  []string
	}{
		{domain.SearchMusic, []string{"album"}},
		{domain.SearchAudiobooks, []string{"book1", "book2"}},
		{domain.SearchAllCollections, []string{"album", "book1", "book2", "unknown"}},
	} {
		t.Run(string(tc.scope), func(t *testing.T) {
			origin := domain.OfferRef{Provider: "torznab", ConnectionID: "home", IndexerID: "source"}
			page, err := parseFeed(t.Context(), []byte(feed), origin, "private-key", tc.scope, 0, 100)
			if err != nil || len(page.Collections) != len(tc.want) {
				t.Fatalf("got %d collections, %v", len(page.Collections), err)
			}
			for i, item := range page.Collections {
				if len(item.Offers) != 1 || page.details[item.Offers[0].Ref.Key].torrentURL != "https://host/"+tc.want[i] {
					t.Fatalf("wrong offer at position %d", i)
				}
			}
		})
	}
}
