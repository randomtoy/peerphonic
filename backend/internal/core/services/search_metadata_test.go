package services

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type metadataIndexers struct {
	fakeIndexers
	resolve func(context.Context, domain.OfferRef) (ports.OfferMetadata, error)
}

func (p metadataIndexers) ResolveMetadata(ctx context.Context, ref domain.OfferRef, conn ports.DiscoveryConnection, key string, managed bool) (ports.OfferMetadata, error) {
	if conn.ID != ManagedJackettID || !managed || key != "key" {
		return ports.OfferMetadata{}, errors.New("wrong connection")
	}
	return p.resolve(ctx, ref)
}

func metadataSession(t *testing.T, resolve func(context.Context, domain.OfferRef) (ports.OfferMetadata, error)) (*SearchSessions, domain.User, SearchSnapshot) {
	t.Helper()
	indexers := func(id string) searchFunc {
		return func(ctx context.Context, q domain.CollectionSearchQuery, cursor string, limit int) (ports.CollectionSearchPage, error) {
			item := func(result string) domain.DiscoveredCollection {
				return domain.DiscoveredCollection{ID: result, Offers: []domain.SourceOffer{{Ref: domain.OfferRef{Provider: "test", ConnectionID: ManagedJackettID, IndexerID: id, Key: "private-" + id}}}}
			}
			other := item("other")
			other.ContentKind = domain.ContentMusic
			return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{item("same"), other}}, nil
		}
	}
	m, owner := sessionsWithProvider(t, []string{"first", "second"}, metadataIndexers{indexers, resolve})
	start, err := m.Start(t.Context(), owner, domain.CollectionSearchQuery{Scope: domain.SearchMusic, Text: "Example"})
	if err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	view, err := m.Poll(owner, start.ID, SearchOptions{Limit: 50})
	if err != nil || len(view.Results) != 2 || len(view.Results[0].Offers) != 2 {
		t.Fatalf("missing offers: %v", err)
	}
	return m, owner, view
}

func TestMetadataRequiresOwnedResultAndExactOffer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		m, owner, v := metadataSession(t, func(ctx context.Context, ref domain.OfferRef) (ports.OfferMetadata, error) {
			calls.Add(1)
			if ref.IndexerID == "second" {
				return ports.OfferMetadata{MagnetURI: "private"}, nil
			}
			return ports.OfferMetadata{Torrent: []byte("metadata")}, nil
		})
		offers := v.Results[0].Offers
		if offers[0].Ref.IndexerID != "first" {
			offers[0], offers[1] = offers[1], offers[0]
		}
		if offers[0].ID == "" || offers[0].ID == offers[0].Ref.Key || offers[0].ID == offers[1].ID {
			t.Fatal("missing separate public IDs")
		}
		for _, tc := range []struct {
			actor      domain.User
			result, id string
			want       error
		}{
			{domain.User{Username: "other", Role: domain.UserRoleAdmin}, "same", offers[0].ID, ports.ErrNotFound},
			{domain.User{Username: owner.Username}, "same", offers[0].ID, ports.ErrForbidden},
			{owner, "other", offers[0].ID, ports.ErrNotFound},
			{owner, "same", offers[0].Ref.Key, ports.ErrNotFound},
			{owner, "missing", offers[0].ID, ports.ErrNotFound},
		} {
			if _, err := m.PrepareMetadata(t.Context(), tc.actor, v.ID, tc.result, tc.id); !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if calls.Load() != 0 {
			t.Fatal("fetched an unauthorized offer")
		}
		for _, offer := range offers {
			got, err := m.PrepareMetadata(t.Context(), owner, v.ID, "same", offer.ID)
			if err != nil || got.OfferID != offer.ID || got.ResultID != "same" {
				t.Fatalf("receipt: %+v %v", got, err)
			}
			if offer.Ref.IndexerID == "first" && (got.Kind != "torrent" || got.SizeBytes != 8) || offer.Ref.IndexerID == "second" && (got.Kind != "magnet" || got.SizeBytes != 0) {
				t.Fatalf("wrong selection: %+v", got)
			}
		}
		time.Sleep(searchLifetime)
		if _, err := m.PrepareMetadata(t.Context(), owner, v.ID, "same", offers[1].ID); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("expired metadata available")
		}
	})
}

func TestMetadataSharesOnlySuccessfulFetches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		m, owner, v := metadataSession(t, func(ctx context.Context, ref domain.OfferRef) (ports.OfferMetadata, error) {
			calls.Add(1)
			select {
			case <-ctx.Done():
				return ports.OfferMetadata{}, ctx.Err()
			case <-release:
				return ports.OfferMetadata{Torrent: []byte("metadata")}, nil
			}
		})
		fetch := func(ctx context.Context) error {
			_, err := m.PrepareMetadata(ctx, owner, v.ID, "same", v.Results[0].Offers[0].ID)
			return err
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 2)
		go func() { done <- fetch(ctx) }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		for range 2 {
			go func() { done <- fetch(t.Context()) }()
		}
		synctest.Wait()
		if _, err := m.Poll(owner, v.ID, SearchOptions{Limit: 50}); err != nil {
			t.Fatal(err)
		}
		close(release)
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if calls.Load() != 2 {
			t.Fatal("duplicate request or cached failure")
		}
	})
}

type previewFetcher func(context.Context, string) ([]byte, error)

func (f previewFetcher) FetchMagnetMetadata(ctx context.Context, uri string) ([]byte, error) {
	return f(ctx, uri)
}

func (previewFetcher) PreviewTorrent(data []byte) (ports.TorrentPreview, error) {
	if string(data) != "valid" {
		return ports.TorrentPreview{}, ports.ErrInvalidMetadata
	}
	return ports.TorrentPreview{Tracks: 2, Files: 3, TotalBytes: 42}, nil
}

func TestPreviewRequiresConsentAndCachesOnlyCompletedMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, owner, view := metadataSession(t, func(ctx context.Context, ref domain.OfferRef) (ports.OfferMetadata, error) {
			return ports.OfferMetadata{MagnetURI: ref.Key}, nil
		})
		offers := view.Results[0].Offers
		var calls atomic.Int32
		m.previewer = previewFetcher(func(ctx context.Context, uri string) ([]byte, error) {
			if uri != offers[0].Ref.Key {
				t.Error("contacted peers for a different offer")
			}
			switch calls.Add(1) {
			case 1, 2:
				<-ctx.Done()
				// A late response cannot be reused after cancellation.
				return []byte("valid"), nil
			case 3:
				return []byte("invalid"), nil
			default:
				return []byte("valid"), nil
			}
		})
		preview := func(ctx context.Context, peers bool) (MetadataReceipt, error) {
			return m.Preview(ctx, owner, view.ID, "same", offers[0].ID, peers)
		}
		if _, err := preview(t.Context(), true); !errors.Is(err, ErrPreviewSelection) {
			t.Fatalf("missing initial selection: %v", err)
		}
		if got, err := preview(t.Context(), false); err != nil || !got.NeedsPeers || got.Preview != nil {
			t.Fatalf("initial preview: %+v %v", got, err)
		}
		if _, err := m.Preview(t.Context(), owner, view.ID, "same", offers[1].ID, true); !errors.Is(err, ErrPreviewSelection) || calls.Load() != 0 {
			t.Fatalf("confirmation for a different offer: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { _, err := preview(ctx, true); done <- err }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		for _, want := range []error{ports.ErrPeersUnavailable, ports.ErrInvalidMetadata} {
			if _, err := preview(t.Context(), true); !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		}
		for _, peers := range []bool{true, false, true} {
			got, err := preview(t.Context(), peers)
			if err != nil || got.NeedsPeers || got.Preview == nil || got.Preview.Tracks != 2 || got.SizeBytes != 5 || calls.Load() != 4 {
				t.Fatalf("preview: %+v %v, %d fetches", got, err, calls.Load())
			}
		}
	})
}
