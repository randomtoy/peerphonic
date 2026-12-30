package services

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestConfirmPreviewRequiresLatestOwnedSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		m, owner, v := metadataSession(t, func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
			calls++
			return ports.OfferMetadata{Torrent: []byte("valid")}, nil
		})
		m.previewer = previewFetcher(nil)
		id, other := v.Results[0].Offers[0].ID, v.Results[0].Offers[1].ID
		confirm := func(actor domain.User, result, offer, preview string, kind domain.ContentKind) error {
			_, err := m.ConfirmPreview(t.Context(), actor, v.ID, result, offer, preview, kind)
			return err
		}
		prepared, err := m.PrepareMetadata(t.Context(), owner, v.ID, "same", id)
		if err != nil || prepared.PreviewID != "" || !errors.Is(confirm(owner, "same", id, "", domain.ContentMusic), ErrStalePreview) {
			t.Fatal("metadata alone must not authorize confirmation")
		}
		preview := func(offer string) string {
			got, err := m.Preview(t.Context(), owner, v.ID, "same", offer, false)
			if err != nil || got.PreviewID == "" || got.Confirmed || got.ContentKind != domain.ContentUnknown {
				t.Fatalf("preview: %+v, %v", got, err)
			}
			return got.PreviewID
		}
		first, latest := preview(id), preview(id)
		for _, tc := range []struct {
			actor                  domain.User
			result, offer, preview string
			kind                   domain.ContentKind
			want                   error
		}{
			{domain.User{Username: owner.Username}, "same", id, latest, domain.ContentMusic, ports.ErrForbidden},
			{domain.User{Username: "another", Role: domain.UserRoleAdmin}, "same", id, latest, domain.ContentMusic, ports.ErrNotFound},
			{owner, "other", id, latest, domain.ContentMusic, ports.ErrNotFound},
			{owner, "same", other, latest, domain.ContentMusic, ErrStalePreview},
			{owner, "same", id, first, domain.ContentMusic, ErrStalePreview},
			{owner, "same", id, "fake", domain.ContentMusic, ErrStalePreview},
			{owner, "same", id, latest, "", ErrPreviewContentKind},
			{owner, "same", id, latest, "video", ErrPreviewContentKind},
		} {
			if err := confirm(tc.actor, tc.result, tc.offer, tc.preview, tc.kind); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		}
		if calls != 1 {
			t.Fatal("invalid confirmation contacted the indexer")
		}
		got, err := m.ConfirmPreview(t.Context(), owner, v.ID, "same", id, latest, domain.ContentAudiobook)
		if err != nil || calls != 2 || !got.Confirmed || got.PreviewID != latest || got.ContentKind != domain.ContentAudiobook || got.Preview != nil {
			t.Fatalf("confirmation: %+v %v", got, err)
		}
		if err := confirm(owner, "same", id, latest, domain.ContentMusic); !errors.Is(err, ErrPreviewContentKind) {
			t.Fatal("changed the confirmed type")
		}
		next := preview(other)
		if err := confirm(owner, "same", id, latest, domain.ContentAudiobook); !errors.Is(err, ErrStalePreview) {
			t.Fatal("confirmed a superseded offer")
		}
		time.Sleep(searchLifetime)
		if err := confirm(owner, "same", other, next, domain.ContentMusic); !errors.Is(err, ports.ErrNotFound) {
			t.Fatal("confirmed an expired search")
		}
	})
}

func TestConfirmMagnetUsesOnlyReviewedPeerMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		uri := "private"
		m, owner, v := metadataSession(t, func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
			return ports.OfferMetadata{MagnetURI: uri}, nil
		})
		calls := 0
		m.previewer = previewFetcher(func(context.Context, string) ([]byte, error) {
			calls++
			return []byte("valid"), nil
		})
		id := v.Results[0].Offers[0].ID
		confirm := func(token string) error {
			_, err := m.ConfirmPreview(t.Context(), owner, v.ID, "same", id, token, domain.ContentMusic)
			return err
		}
		start, err := m.Preview(t.Context(), owner, v.ID, "same", id, false)
		if err != nil || !start.NeedsPeers || start.PreviewID != "" || !errors.Is(confirm("fake"), ErrStalePreview) {
			t.Fatal("magnet before peer consent was confirmable")
		}
		view, err := m.Preview(t.Context(), owner, v.ID, "same", id, true)
		if err != nil || view.PreviewID == "" || confirm(view.PreviewID) != nil {
			t.Fatalf("magnet preview: %+v, %v", view, err)
		}
		uri = "changed"
		if !errors.Is(confirm(view.PreviewID), ErrPreviewChanged) || !errors.Is(confirm(view.PreviewID), ErrStalePreview) || calls != 1 {
			t.Fatal("changed magnet reused approval or contacted peers")
		}
	})
}

func TestConfirmationInvalidatesOnlyChangedMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var failure error
		data := "valid"
		m, owner, v := metadataSession(t, func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
			return ports.OfferMetadata{Torrent: []byte(data)}, failure
		})
		m.previewer = previewFetcher(nil)
		id := v.Results[0].Offers[0].ID
		view, err := m.Preview(t.Context(), owner, v.ID, "same", id, false)
		if err != nil {
			t.Fatal(err)
		}
		confirm := func() error {
			_, err := m.ConfirmPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID, domain.ContentMusic)
			return err
		}
		failure = context.DeadlineExceeded
		if !errors.Is(confirm(), failure) {
			t.Fatal("timeout should be retryable")
		}
		failure = nil
		data = "other"
		if !errors.Is(confirm(), ErrPreviewChanged) {
			t.Fatal("accepted different bytes of the same size")
		}
		data = "valid"
		if !errors.Is(confirm(), ErrStalePreview) {
			t.Fatal("reused invalidated preview")
		}
		view, err = m.Preview(t.Context(), owner, v.ID, "same", id, false)
		if err != nil {
			t.Fatal(err)
		}
		failure = ports.ErrMetadataMismatch
		if !errors.Is(confirm(), ErrPreviewChanged) || !errors.Is(confirm(), ErrStalePreview) {
			t.Fatal("resolver mismatch left a valid preview")
		}
	})
}

func TestConfirmationCanRetryCancelledCheckWithoutChangingKnownType(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		m, owner, v := metadataSession(t, func(ctx context.Context, ref domain.OfferRef) (ports.OfferMetadata, error) {
			calls++
			if calls == 2 {
				<-ctx.Done()
			}
			return ports.OfferMetadata{Torrent: []byte("valid")}, nil
		})
		m.previewer = previewFetcher(nil)
		id := v.Results[1].Offers[0].ID
		view, err := m.Preview(t.Context(), owner, v.ID, "other", id, false)
		if err != nil || view.ContentKind != domain.ContentMusic {
			t.Fatalf("known type: %+v, %v", view, err)
		}
		if _, err := m.ConfirmPreview(t.Context(), owner, v.ID, "other", id, view.PreviewID, domain.ContentAudiobook); !errors.Is(err, ErrPreviewContentKind) {
			t.Fatal("changed the reviewed content type")
		}
		confirm := func(ctx context.Context) (MetadataReceipt, error) {
			return m.ConfirmPreview(ctx, owner, v.ID, "other", id, view.PreviewID, "")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { _, err := confirm(ctx); done <- err }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("confirmation after cancellation: %v", err)
		}
		if got, err := confirm(t.Context()); err != nil || !got.Confirmed || got.ContentKind != domain.ContentMusic || calls != 3 {
			t.Fatalf("retry: %+v, %v", got, err)
		}
	})
}

func TestConflictingPageInvalidatesReviewedClassification(t *testing.T) {
	for _, phase := range []string{"before confirmation", "during confirmation", "after confirmation"} {
		t.Run(phase, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls int
				var more func()
				provider := metadataIndexers{
					fakeIndexers: func(id string) searchFunc {
						return func(_ context.Context, _ domain.CollectionSearchQuery, cursor string, _ int) (ports.CollectionSearchPage, error) {
							item := domain.DiscoveredCollection{ID: "merged", Offers: []domain.SourceOffer{{Ref: domain.OfferRef{ConnectionID: ManagedJackettID, IndexerID: id, Key: "offer" + cursor}}}}
							item.ContentKind = domain.ContentMusic
							next := "second"
							if cursor != "" {
								item.ContentKind = domain.ContentAudiobook
								next = ""
							}
							return ports.CollectionSearchPage{Collections: []domain.DiscoveredCollection{item}, NextCursor: next}, nil
						}
					},
					resolve: func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
						calls++
						if phase == "during confirmation" && calls == 2 {
							more()
						}
						return ports.OfferMetadata{Torrent: []byte("valid")}, nil
					},
				}
				m, owner := sessionsWithProvider(t, []string{"one"}, provider)
				rec := &importRecorder{}
				m.importers.Files = rec
				m.previewer = previewFetcher(nil)
				ctx := t.Context()
				start, err := m.Start(ctx, owner, domain.CollectionSearchQuery{Scope: domain.SearchAllCollections, Text: "Winter"})
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				view, err := m.Poll(owner, start.ID, SearchOptions{Limit: 10})
				if err != nil || len(view.Results) != 1 {
					t.Fatalf("first page: %+v %v", view, err)
				}
				id := view.Results[0].Offers[0].ID
				more = func() {
					if _, err := m.LoadMore(owner, start.ID, 1); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
				}
				preview, err := m.Preview(ctx, owner, start.ID, "merged", id, false)
				if err != nil || preview.ContentKind != domain.ContentMusic {
					t.Fatalf("preview: %+v %v", preview, err)
				}
				if phase == "before confirmation" {
					more()
				}
				_, err = m.ConfirmPreview(ctx, owner, start.ID, "merged", id, preview.PreviewID, "")
				if phase == "after confirmation" {
					if err != nil {
						t.Fatal(err)
					}
					more()
					_, err = m.ImportPreview(ctx, owner, start.ID, "merged", id, preview.PreviewID)
				}
				if !errors.Is(err, ErrStalePreview) || rec.files != 0 {
					t.Fatalf("accepted stale classification: %v, imports %d", err, rec.files)
				}
				fresh, err := m.Preview(ctx, owner, start.ID, "merged", id, false)
				if err != nil || fresh.ContentKind != domain.ContentUnknown {
					t.Fatalf("new preview: %+v %v", fresh, err)
				}
				if _, err := m.ConfirmPreview(ctx, owner, start.ID, "merged", id, fresh.PreviewID, domain.ContentAudiobook); err != nil {
					t.Fatal(err)
				}
				if _, err := m.ImportPreview(ctx, owner, start.ID, "merged", id, fresh.PreviewID); err != nil || rec.kind != domain.ContentAudiobook {
					t.Fatalf("reviewed choice: %+v %v", rec, err)
				}
			})
		})
	}
}
