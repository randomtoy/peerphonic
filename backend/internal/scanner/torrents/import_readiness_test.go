package torrents

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

func TestImportRequiresEverySourceEvenWhenTracksMatch(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "album.torrent")
	writeTorrent(t, path, metainfo.Info{
		Name: "Artist - Album", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{
			{Length: 100, Path: []string{"01 Song.mp3"}},
			{Length: 200, Path: []string{"01 Song.flac"}},
			{Length: 50, Path: []string{"cover.jpg"}},
		},
	})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := torrentprovider.ParseCatalog(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	// Both formats share one logical song. Neither a local copy nor
	// an unrelated torrent key can stand in for the missing FLAC.
	local, other := parsed.Tracks[1], parsed.Tracks[1]
	local.Ref.Provider = "local"
	other.Ref.Key = "unrelated/song.flac"
	if err := catalog.SaveTrackSources(ctx, []domain.TrackSource{parsed.Tracks[0], local, other}); err != nil {
		t.Fatal(err)
	}
	scans := &scanControllerStub{}
	m := testImporterWithCatalog(t, root, scans, catalog)
	submit := func() (ports.SourceImportResult, error) {
		return m.Import(ctx, bytes.NewReader(data), domain.ContentMusic)
	}
	if _, err := submit(); !errors.Is(err, ports.ErrImportRegistration) || !errors.Is(err, errMissingSources) {
		t.Fatalf("partial registration: %v", err)
	}
	failed := waitForImportState(t, m, domain.SourceImportStateFailed)
	if failed.Tracks != 2 || failed.Error == "" || strings.Contains(failed.Error, "Song") {
		t.Fatalf("failed: %+v", failed)
	}
	if err := catalog.SaveTrackSource(ctx, parsed.Tracks[1]); err != nil {
		t.Fatal(err)
	}
	if got, err := submit(); err != nil || got.Tracks != 2 || got.JobID != "" {
		t.Fatalf("complete: %+v %v", got, err)
	}
	waitForImportState(t, m, domain.SourceImportStateReady)
	if err := catalog.ReplaceProviderTracks(ctx, torrentprovider.Name, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := submit(); !errors.Is(err, errMissingSources) {
		t.Fatalf("reused stale success: %v", err)
	}
}

func TestRestartRechecksCatalogAndAllowsRepair(t *testing.T) {
	ctx := t.Context()
	data, _ := magnetFixture(t)
	root := t.TempDir()
	catalog, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	runner := New(root, catalog, torrentprovider.New())
	manager := scanner.NewManager(ctx, runner)
	first := testImporterWithCatalog(t, root, manager, catalog)
	if _, err := first.Import(ctx, bytes.NewReader(data), domain.ContentMusic); err != nil {
		t.Fatal(err)
	}
	first.Close()
	if err := catalog.ReplaceProviderTracks(ctx, torrentprovider.Name, nil, nil); err != nil {
		t.Fatal(err)
	}
	second := testImporterWithCatalog(t, root, manager, catalog)
	waitForImportState(t, second, domain.SourceImportStateFailed)
	runner.TrackImports(second)
	rescan := func(want domain.SourceImportState) domain.SourceImport {
		t.Helper()
		if _, err := manager.ScanNow(ctx); err != nil {
			t.Fatal(err)
		}
		return waitForImportState(t, second, want)
	}
	job := rescan(domain.SourceImportStateReady)
	path := filepath.Join(root, job.ID+".torrent")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := rescan(domain.SourceImportStateFailed); got.Warnings != 1 || !strings.Contains(got.Error, "skipped") {
		t.Fatalf("skipped on rescan: %+v", got)
	}
	second.Close()
	third := testImporterWithCatalog(t, root, manager, catalog)
	runner.TrackImports(third)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ScanNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got := waitForImportState(t, third, domain.SourceImportStateReady); got.Warnings != 0 || got.Error != "" {
		t.Fatalf("restored: %+v", got)
	}
}

type brokenTags struct{}

func (brokenTags) Extract(string, os.FileInfo) (scanner.Metadata, error) {
	return scanner.Metadata{}, errors.New("private tag error")
}

func TestImportKeepsNonfatalWarningsWithoutLeakingPaths(t *testing.T) {
	ctx := t.Context()
	root, cache := t.TempDir(), t.TempDir()
	data, _ := magnetFixture(t)
	dir := filepath.Join(cache, "Artist - Album")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Song.mp3"), make([]byte, 100), 0600); err != nil {
		t.Fatal(err)
	}
	provider, err := torrentprovider.NewStreaming(root, cache)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	catalog, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	manager := scanner.NewManager(ctx, NewWithEnrichment(root, catalog, provider, brokenTags{}, nil))
	m := testImporterWithCatalog(t, root, manager, catalog)
	result, err := m.Import(ctx, bytes.NewReader(data), "")
	if err != nil || result.Warnings != 1 {
		t.Fatalf("import: %+v %v", result, err)
	}
	m.Close()
	job := waitForImportState(t, testImporterWithCatalog(t, root, manager, catalog), domain.SourceImportStateReady)
	if job.Warnings != 1 || job.Error != "" {
		t.Fatalf("job: %+v", job)
	}
	raw, err := os.ReadFile(filepath.Join(root, "imports", job.ID+".json"))
	if err != nil || bytes.Contains(raw, []byte("private tag error")) || bytes.Contains(raw, []byte(cache)) || bytes.Contains(raw, []byte("Song.mp3")) {
		t.Fatalf("unexpected journal contents: %v", err)
	}
}

type unavailableRegistry struct{}

func (unavailableRegistry) HasSourceKeys(context.Context, string, []string) (bool, error) {
	return false, errors.New("private database connection")
}

func TestMagnetFailsWhenCatalogCannotBeVerified(t *testing.T) {
	data, uri := magnetFixture(t)
	m, err := newTestImporter(t, t.Context(), t.TempDir(), &magnetFetcherStub{contents: data}, nil, &scanControllerStub{}, unavailableRegistry{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.ImportURI(t.Context(), uri, nil); err != nil {
		t.Fatal(err)
	}
	job := waitForImportState(t, m, domain.SourceImportStateFailed)
	if !strings.Contains(job.Error, "catalog") || strings.Contains(job.Error, "private") {
		t.Fatalf("job: %+v", job)
	}
}

func TestImportDoesNotRegisterAnEmptyCollection(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cover.torrent")
	writeTorrent(t, file, metainfo.Info{Name: "cover.jpg", Length: 5, PieceLength: 16384, Pieces: make([]byte, 20)})
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	scans := &scanControllerStub{}
	m := testImporter(t, t.TempDir(), scans)
	if _, err := m.Import(t.Context(), bytes.NewReader(data), ""); !errors.Is(err, ports.ErrNoAudioFiles) || scans.calls != 0 {
		t.Fatalf("no audio: %v, scans %d", err, scans.calls)
	}
}
