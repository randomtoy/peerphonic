package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"testing"
	"testing/synctest"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type importRecorder struct {
	files, jobs      int
	data, uri, jobID string
	kind             domain.ContentKind
	review           *ports.SourceReview
}

func (r *importRecorder) Import(_ context.Context, src io.Reader, kind domain.ContentKind) (ports.SourceImportResult, error) {
	data, err := io.ReadAll(src)
	r.files++
	r.data, r.kind = string(data), kind
	return ports.SourceImportResult{SourceID: "stored", Tracks: 2, Warnings: 1, JobID: r.jobID}, err
}
func (r *importRecorder) ImportURI(_ context.Context, uri string, review *ports.SourceReview) (domain.SourceImport, error) {
	r.jobs++
	r.uri, r.review = uri, review
	return domain.SourceImport{ID: "job", State: domain.SourceImportStateFetching}, nil
}
func (*importRecorder) SourceImports(context.Context) ([]domain.SourceImport, error) {
	panic("unexpected job listing")
}

func TestImportUsesOnlyConfirmedMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resolves := 0
		m, owner, v := metadataSession(t, func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
			resolves++
			return ports.OfferMetadata{Torrent: []byte("valid")}, nil
		})
		rec := &importRecorder{}
		m.importers = DiscoveryImporters{Files: rec, URIs: rec}
		m.previewer = previewFetcher(nil)
		id := v.Results[0].Offers[0].ID
		view, err := m.Preview(t.Context(), owner, v.ID, "same", id, false)
		if err != nil {
			t.Fatal(err)
		}
		submit := func(actor domain.User, offer, preview string) error {
			_, err := m.ImportPreview(t.Context(), actor, v.ID, "same", offer, preview)
			return err
		}
		if err := submit(owner, id, view.PreviewID); !errors.Is(err, ErrPreviewUnconfirmed) {
			t.Fatalf("unconfirmed: %v", err)
		}
		if _, err := m.ConfirmPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID, domain.ContentAudiobook); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(submit(domain.User{Username: owner.Username}, id, view.PreviewID), ports.ErrForbidden) ||
			!errors.Is(submit(domain.User{Username: "another", Role: domain.UserRoleAdmin}, id, view.PreviewID), ports.ErrNotFound) ||
			!errors.Is(submit(owner, v.Results[0].Offers[1].ID, view.PreviewID), ErrStalePreview) ||
			!errors.Is(submit(owner, id, "another"), ErrStalePreview) || rec.files+rec.jobs != 0 {
			t.Fatal("invalid import accepted")
		}
		result, err := m.ImportPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID)
		if err != nil || result.Import == nil || result.Import.SourceID != "stored" || result.Import.Tracks != 2 || result.Import.Warnings != 1 ||
			rec.files != 1 || rec.jobs != 0 || rec.kind != domain.ContentAudiobook || rec.data != "valid" || resolves != 2 {
			t.Fatalf("import: %+v, %+v, %v", result, rec, err)
		}
	})
}

func TestImportReviewedMagnetPrefersAvailableBytes(t *testing.T) {
	for _, mode := range []string{"available", "missing", "changed"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, owner, v := metadataSession(t, func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
					return ports.OfferMetadata{MagnetURI: "private"}, nil
				})
				rec := &importRecorder{}
				m.importers = DiscoveryImporters{Files: rec, URIs: rec}
				m.previewer = previewFetcher(func(context.Context, string) ([]byte, error) { return []byte("valid"), nil })
				id := v.Results[0].Offers[0].ID
				if _, err := m.Preview(t.Context(), owner, v.ID, "same", id, false); err != nil {
					t.Fatal(err)
				}
				view, err := m.Preview(t.Context(), owner, v.ID, "same", id, true)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := m.ConfirmPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID, domain.ContentMusic); err != nil {
					t.Fatal(err)
				}
				switch mode {
				case "missing":
					m.sessions[v.ID].prepared.data.Torrent = nil
				case "changed":
					m.sessions[v.ID].prepared.data.Torrent = []byte("other")
				}
				got, err := m.ImportPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID)
				switch mode {
				case "available":
					if err != nil || rec.jobs != 0 || rec.files != 1 || rec.data != "valid" || rec.kind != domain.ContentMusic {
						t.Fatalf("file: %+v %v", rec, err)
					}
				case "missing":
					if err != nil || rec.files != 0 || rec.jobs != 1 || rec.uri != "private" || rec.review == nil || rec.review.Digest != sha256.Sum256([]byte("valid")) || rec.review.ContentKind != domain.ContentMusic || got.Import.JobID != "job" {
						t.Fatalf("job: %+v %v", rec, err)
					}
				case "changed":
					if !errors.Is(err, ErrPreviewChanged) || rec.files+rec.jobs != 0 {
						t.Fatalf("changed: %+v %v", rec, err)
					}
				}
			})
		})
	}
}

func TestConcurrentImportReturnsOneReceiptWithoutReusingApproval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, owner, v := metadataSession(t, func(context.Context, domain.OfferRef) (ports.OfferMetadata, error) {
			return ports.OfferMetadata{Torrent: []byte("valid")}, nil
		})
		rec := &importRecorder{jobID: "queued"}
		m.importers.Files = rec
		m.previewer = previewFetcher(nil)
		id := v.Results[0].Offers[0].ID
		view, err := m.Preview(t.Context(), owner, v.ID, "same", id, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.ConfirmPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID, domain.ContentMusic); err != nil {
			t.Fatal(err)
		}
		submit := func() {
			got, err := m.ImportPreview(t.Context(), owner, v.ID, "same", id, view.PreviewID)
			if err != nil || got.Import == nil || got.Import.SourceID != "stored" || got.PreviewID != view.PreviewID ||
				got.Import.JobID != "queued" || got.Import.State != domain.SourceImportStateScanning {
				t.Errorf("repeated import: %+v %v", got, err)
				return
			}
			got.Import.SourceID = "caller copy"
		}
		for range 8 {
			go submit()
		}
		synctest.Wait()
		other := v.Results[0].Offers[1].ID
		if _, err := m.Preview(t.Context(), owner, v.ID, "same", other, false); err != nil {
			t.Fatal(err)
		}
		submit()
		if _, err := m.ImportPreview(t.Context(), owner, v.ID, "same", other, view.PreviewID); !errors.Is(err, ErrStalePreview) {
			t.Fatalf("replayed for different offer: %v", err)
		}
		if _, err := m.ImportPreview(t.Context(), domain.User{Username: owner.Username}, v.ID, "same", id, view.PreviewID); !errors.Is(err, ports.ErrForbidden) {
			t.Fatalf("replayed without permission: %v", err)
		}
		if rec.files != 1 {
			t.Fatalf("got %d importer calls", rec.files)
		}
	})
}
