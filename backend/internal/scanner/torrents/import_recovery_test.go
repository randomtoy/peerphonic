package torrents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

type busyScanner struct {
	busy  atomic.Bool
	calls atomic.Int32
}

func (s *busyScanner) ScanNow(context.Context) (scanner.Report, error) {
	s.calls.Add(1)
	if s.busy.Load() {
		return scanner.Report{}, scanner.ErrScanInProgress
	}
	return scanner.Report{}, nil
}

func TestBusyScanRetriesWithoutRewritingOrResubmitting(t *testing.T) {
	root := t.TempDir()
	data, magnet := magnetFixture(t)
	scans := &busyScanner{}
	scans.busy.Store(true)
	m := testImporter(t, root, scans)
	first, err := m.Import(t.Context(), bytes.NewReader(data), domain.ContentMusic)
	if err != nil || first.JobID == "" || first.JobID != first.SourceID {
		t.Fatalf("queued: %+v %v", first, err)
	}
	file := filepath.Join(root, first.SourceID+".torrent")
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Import(t.Context(), bytes.NewReader(data), domain.ContentMusic)
	if err != nil || second != first {
		t.Fatalf("duplicate file: %+v %v", second, err)
	}
	if _, err := m.Import(t.Context(), bytes.NewReader(data), domain.ContentAudiobook); !errors.Is(err, ports.ErrSourceBusy) {
		t.Fatalf("conflicting classification: %v", err)
	}
	if err := NewSourceManager(torrentprovider.New(), m).RemoveSource(t.Context(), first.SourceID, false); !errors.Is(err, ports.ErrSourceBusy) {
		t.Fatalf("remove active import: %v", err)
	}
	job, err := m.ImportURI(t.Context(), magnet, nil)
	if err != nil || job.ID != first.JobID || job.State != domain.SourceImportStateScanning {
		t.Fatalf("duplicate magnet: %+v %v", job, err)
	}
	scans.busy.Store(false)
	waitForImportState(t, m, domain.SourceImportStateReady)
	calls := scans.calls.Load()
	again, err := m.Import(t.Context(), bytes.NewReader(data), domain.ContentMusic)
	if err != nil || again.JobID != "" || again.SourceID != first.SourceID || calls < 2 || scans.calls.Load() != calls {
		t.Fatalf("completed duplicate: %+v %v, scans %d", again, err, scans.calls.Load())
	}
	if after, err := os.Stat(file); err != nil || !os.SameFile(before, after) || after.ModTime() != before.ModTime() {
		t.Fatal("retry replaced the stored torrent")
	}
}

func TestRestartReconcilesPendingAndCompletedImports(t *testing.T) {
	for _, scenario := range []string{"resume", "missing", "replaced", "ready", "removed-after-ready"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			data, _ := magnetFixture(t)
			scans := &busyScanner{}
			scans.busy.Store(scenario != "ready" && scenario != "removed-after-ready")
			first := testImporter(t, root, scans)
			created, err := first.Import(t.Context(), bytes.NewReader(data), domain.ContentAudiobook)
			if err != nil {
				t.Fatal(err)
			}
			first.Close()
			file := filepath.Join(root, created.SourceID+".torrent")
			before, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			want := domain.SourceImportStateReady
			switch scenario {
			case "missing", "removed-after-ready":
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				want = domain.SourceImportStateFailed
			case "replaced":
				if err := os.WriteFile(file, []byte("different metadata"), 0600); err != nil {
					t.Fatal(err)
				}
				want = domain.SourceImportStateFailed
			}
			restartedScans := &busyScanner{}
			second := testImporter(t, root, restartedScans)
			got := waitForImportState(t, second, want)
			if got.SourceID != created.SourceID || (want == domain.SourceImportStateFailed && got.Error == "") {
				t.Fatalf("unexpected recovery: %+v", got)
			}
			if scenario == "resume" {
				after, err := os.Stat(file)
				if err != nil || !os.SameFile(before, after) || restartedScans.calls.Load() != 1 {
					t.Fatalf("resume: %v, scans %d", err, restartedScans.calls.Load())
				}
			} else if restartedScans.calls.Load() != 0 {
				t.Fatal("unexpected rescanning")
			}
		})
	}
}

func TestMagnetScanRestartsWithoutFetchingAgain(t *testing.T) {
	root := t.TempDir()
	data, magnet := magnetFixture(t)
	scans := &busyScanner{}
	scans.busy.Store(true)
	first, err := newTestImporter(t, t.Context(), root, &magnetFetcherStub{contents: data}, nil, scans, registeredSources{})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	job, err := first.ImportURI(t.Context(), magnet, nil)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(3 * time.Second)
	for scans.calls.Load() == 0 && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	first.Close()
	if scans.calls.Load() == 0 {
		t.Fatal("scan never started")
	}
	persisted, err := os.ReadFile(filepath.Join(root, "imports", job.ID+".json"))
	if err != nil || bytes.Contains(persisted, []byte("magnet:")) {
		t.Fatalf("expected file-only scan record: %v", err)
	}
	second := testImporter(t, root, &scanControllerStub{})
	if got := waitForImportState(t, second, domain.SourceImportStateReady); got.Tracks != 1 {
		t.Fatalf("resumed: %+v", got)
	}
}

func TestLegacyScanningJobUsesSavedFile(t *testing.T) {
	root := t.TempDir()
	data, uri := magnetFixture(t)
	magnet, err := metainfo.ParseMagnetUri(uri)
	if err != nil {
		t.Fatal(err)
	}
	id := magnet.InfoHash.HexString()
	job := importRecord{Import: domain.SourceImport{ID: id, SourceID: id, State: domain.SourceImportStateScanning}, URI: uri}
	encoded, err := json.Marshal(journalRecord{importRecord: job, LegacyURI: uri})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "imports"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "imports", id+".json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, id+".torrent"), data, 0600); err != nil {
		t.Fatal(err)
	}
	m := testImporter(t, root, &scanControllerStub{})
	got := waitForImportState(t, m, domain.SourceImportStateReady)
	if got.Tracks != 1 || got.SourceID != id {
		t.Fatalf("legacy job: %+v", got)
	}
}

func TestResumedImportPreservesLocalTrackAndUserData(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	data, _ := magnetFixture(t)
	metadata, err := torrentprovider.ParseCatalog(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	track := metadata.Tracks[0].Track
	local := domain.SourceRef{Provider: "local", Key: "music/song.mp3"}
	db := filepath.Join(t.TempDir(), "catalog.db")
	catalog, err := sqlite.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveTrackSource(ctx, domain.TrackSource{Track: track, Ref: local}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := catalog.SavePlaylist(ctx, domain.Playlist{ID: "mix", Name: "Mix", Owner: "alice", Created: now, Changed: now, Tracks: []domain.Track{track}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.UpdateMediaAnnotations(ctx, []ports.MediaAnnotationUpdate{{
		Owner: "alice", Media: domain.MediaRef{Type: domain.MediaSong, ID: track.ID}, StarredAt: &now,
	}}); err != nil {
		t.Fatal(err)
	}
	scans := &busyScanner{}
	scans.busy.Store(true)
	first := testImporter(t, root, scans)
	if _, err := first.Import(ctx, bytes.NewReader(data), domain.ContentMusic); err != nil {
		t.Fatal(err)
	}
	first.Close()
	if err := catalog.Close(); err != nil {
		t.Fatal(err)
	}

	catalog, err = sqlite.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	manager := scanner.NewManager(ctx, New(root, catalog, torrentprovider.New()))
	second := testImporterWithCatalog(t, root, manager, catalog)
	defer second.Close()
	waitForImportState(t, second, domain.SourceImportStateReady)
	if _, err := second.Import(ctx, bytes.NewReader(data), domain.ContentMusic); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ScanNow(ctx); err != nil {
		t.Fatal(err)
	}
	if tracks, err := catalog.TracksByAlbum(ctx, track.AlbumID); err != nil || len(tracks) != 1 || tracks[0].ID != track.ID {
		t.Fatalf("album: %+v %v", tracks, err)
	}
	if refs, err := catalog.Sources(ctx, track.ID); err != nil || len(refs) != 2 || refs[0] != local || refs[1] != metadata.Tracks[0].Ref {
		t.Fatalf("sources: %+v %v", refs, err)
	}
	if list, err := catalog.Playlist(ctx, "mix"); err != nil || len(list.Tracks) != 1 || list.Tracks[0].ID != track.ID {
		t.Fatalf("playlist: %+v %v", list, err)
	}
	if stars, err := catalog.MediaAnnotations(ctx, "alice"); err != nil || len(stars) != 1 || stars[0].Media.ID != track.ID || stars[0].StarredAt.IsZero() {
		t.Fatalf("favorites: %+v %v", stars, err)
	}
}

func TestRetryFailedScanAfterRestartChecksSavedMetadata(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	data, _ := magnetFixture(t)
	first := testImporterWithCatalog(t, root, &scanControllerStub{}, unavailableRegistry{})
	if _, err := first.Import(ctx, bytes.NewReader(data), domain.ContentMusic); !errors.Is(err, ports.ErrImportRegistration) {
		t.Fatalf("initial import: %v", err)
	}
	first.Close()
	scans := &busyScanner{}
	m := testImporter(t, root, scans)
	job := waitForImportState(t, m, domain.SourceImportStateFailed)
	if job.RetryFrom != domain.SourceImportStateScanning {
		t.Fatalf("expected a scan retry: %+v", job)
	}
	retry := func() (domain.SourceImport, error) {
		return m.RetrySourceImport(ctx, job.ID, job.UpdatedAt, job.RetryFrom)
	}
	if _, err := m.RetrySourceImport(ctx, job.ID, job.UpdatedAt.Add(-time.Second), job.RetryFrom); !errors.Is(err, ports.ErrImportChanged) {
		t.Fatalf("stale retry: %v", err)
	}
	for suffix, valid := range map[string][]byte{".torrent": data, ".kind": []byte("music")} {
		path := filepath.Join(root, job.ID+suffix)
		if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := retry(); !errors.Is(err, ports.ErrMetadataMismatch) {
			t.Fatalf("changed %s: %v", suffix, err)
		}
		if err := os.WriteFile(path, valid, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	started, err := retry()
	if err != nil || started.State != job.RetryFrom || started.Error != "" || started.ID != job.ID {
		t.Fatalf("retry: %+v, %v", started, err)
	}
	if _, err := retry(); !errors.Is(err, ports.ErrImportChanged) {
		t.Fatalf("duplicate retry: %v", err)
	}
	ready := waitForImportState(t, m, domain.SourceImportStateReady)
	if ready.RetryFrom != "" || ready.Error != "" || scans.calls.Load() != 1 {
		t.Fatalf("unexpected result: %+v, scans %d", ready, scans.calls.Load())
	}
}

func TestRetryReviewedMagnetRequiresExplicitFetch(t *testing.T) {
	ctx := t.Context()
	data, uri := magnetFixture(t)
	root := t.TempDir()
	first, err := newTestImporter(t, ctx, root, nil, &magnetFetcherStub{contents: []byte("invalid")}, &scanControllerStub{}, registeredSources{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Close)
	review := &ports.SourceReview{ContentKind: domain.ContentAudiobook, Digest: sha256.Sum256(data)}
	if _, err := first.ImportURI(ctx, uri, review); err != nil {
		t.Fatal(err)
	}
	job := waitForImportState(t, first, domain.SourceImportStateFailed)
	first.Close()
	m, err := newTestImporter(t, ctx, root, nil, &magnetFetcherStub{contents: data}, &scanControllerStub{}, registeredSources{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if _, err := m.RetrySourceImport(ctx, job.ID, job.UpdatedAt, domain.SourceImportStateScanning); !errors.Is(err, ports.ErrImportChanged) {
		t.Fatalf("unexpected fetch on scan: %v", err)
	}
	if item, err := m.RetrySourceImport(ctx, job.ID, job.UpdatedAt, job.RetryFrom); err != nil || item.State != domain.SourceImportStateFetching {
		t.Fatalf("retry: %+v, %v", item, err)
	}
	waitForImportState(t, m, domain.SourceImportStateReady)
	kind, err := os.ReadFile(filepath.Join(root, job.ID+".kind"))
	if err != nil || string(kind) != "audiobook" {
		t.Fatalf("lost review: %q, %v", kind, err)
	}
}
