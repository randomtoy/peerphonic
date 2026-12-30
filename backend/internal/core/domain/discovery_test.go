package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func discoveryOffer() SourceOffer {
	return SourceOffer{Ref: OfferRef{
		Provider: "test", ConnectionID: "server", IndexerID: "index", Method: "metadata", Key: "private-handle",
	}}
}

func TestDiscoveredCollectionIdentityIsTemporary(t *testing.T) {
	metadata := CollectionMetadata{Title: "По ту сторону. MP3"}
	first, err := NewDiscoveredCollection(metadata, discoveryOffer())
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewDiscoveredCollection(metadata, discoveryOffer())
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatal("identical listings must receive distinct temporary IDs")
	}
	if first.ContentKind != ContentUnknown || first.CollectionKind != CollectionUnknown {
		t.Fatal("missing classification should remain unknown")
	}
}

func TestDiscoveredCollectionClassification(t *testing.T) {
	for _, tc := range []struct {
		content ContentKind
		kind    CollectionKind
		valid   bool
	}{
		{ContentMusic, CollectionAlbum, true},
		{ContentMusic, CollectionSingle, true},
		{ContentMusic, CollectionCompilation, true},
		{ContentMusic, CollectionDiscography, true},
		{ContentAudiobook, CollectionBook, true},
		{ContentAudiobook, CollectionBookSeries, true},
		{ContentAudiobook, CollectionAuthorCollection, true},
		{ContentAudiobook, CollectionUnknown, true},
		{ContentUnknown, CollectionBook, true},
		{ContentAudiobook, CollectionAlbum, false},
		{ContentMusic, CollectionBookSeries, false},
		{"all", CollectionUnknown, false},
		{ContentUnknown, "invalid", false},
	} {
		t.Run(string(tc.content)+"/"+string(tc.kind), func(t *testing.T) {
			metadata := CollectionMetadata{ContentKind: tc.content, CollectionKind: tc.kind}
			got, err := NewDiscoveredCollection(metadata, discoveryOffer())
			if (err == nil) != tc.valid {
				t.Fatalf("valid = %v, error = %v", tc.valid, err)
			}
			if tc.valid && got.CollectionMetadata != metadata {
				t.Errorf("classification changed: %+v", got.CollectionMetadata)
			}
		})
	}
}

func TestDiscoveredCollectionPreservesSeparateOffers(t *testing.T) {
	first, second := discoveryOffer(), discoveryOffer()
	second.Ref.ConnectionID = "another-server"
	offers := []SourceOffer{first, second}
	got, err := NewDiscoveredCollection(CollectionMetadata{}, offers...)
	if err != nil {
		t.Fatal(err)
	}
	offers[0] = SourceOffer{}
	if len(got.Offers) != 2 || got.Offers[0] != first || got.Offers[1] != second {
		t.Fatal("lost offers from independent connections with the same indexer ID")
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), first.Ref.Key) {
		t.Fatal("serialized a private offer handle")
	}
}

func TestDiscoveredCollectionRequiresRetrievableOffers(t *testing.T) {
	if _, err := NewDiscoveredCollection(CollectionMetadata{}); err == nil {
		t.Fatal("accepted a collection without offers")
	}
	for missing, remove := range map[string]func(*OfferRef){
		"provider":   func(ref *OfferRef) { ref.Provider = "" },
		"connection": func(ref *OfferRef) { ref.ConnectionID = "" },
		"indexer":    func(ref *OfferRef) { ref.IndexerID = "" },
		"method":     func(ref *OfferRef) { ref.Method = " " },
		"key":        func(ref *OfferRef) { ref.Key = "" },
	} {
		t.Run(missing, func(t *testing.T) {
			offer := discoveryOffer()
			remove(&offer.Ref)
			_, err := NewDiscoveredCollection(CollectionMetadata{}, discoveryOffer(), offer)
			if err == nil || strings.Contains(err.Error(), discoveryOffer().Ref.Key) {
				t.Fatalf("expected a safe validation error, got %v", err)
			}
		})
	}
}
