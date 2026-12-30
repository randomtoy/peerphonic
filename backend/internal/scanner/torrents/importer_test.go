package torrents

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/auth"
	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

type scanControllerStub struct {
	calls int
}

func (s *scanControllerStub) ScanNow(context.Context) (scanner.Report, error) {
	s.calls++
	return scanner.Report{}, nil
}

type registeredSources struct{}

func (registeredSources) HasSourceKeys(context.Context, string, []string) (bool, error) {
	return true, nil
}

func newTestImporter(t *testing.T, ctx context.Context, root string, fetcher, reviewed magnetMetadataFetcher, scans scanController, catalog ports.SourceRegistry) (*Importer, error) {
	t.Helper()
	codec, err := auth.NewCredentialCodec(filepath.Join(root, ".test-key"))
	if err != nil {
		t.Fatal(err)
	}
	return NewImporter(ctx, root, fetcher, reviewed, scans, catalog, codec)
}

func testImporter(t *testing.T, root string, scans scanController) *Importer {
	t.Helper()
	return testImporterWithCatalog(t, root, scans, registeredSources{})
}

func testImporterWithCatalog(t *testing.T, root string, scans scanController, catalog ports.SourceRegistry) *Importer {
	t.Helper()
	m, err := newTestImporter(t, t.Context(), root, nil, nil, scans, catalog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func TestImporterStoresMetainfoByInfoHashAndStartsScan(t *testing.T) {
	t.Parallel()

	fixturePath := filepath.Join(t.TempDir(), "fixture.torrent")
	writeTorrent(t, fixturePath, metainfo.Info{
		Name: "Artist - Album", PieceLength: 16 * 1024, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{{Length: 100, Path: []string{"Song.mp3"}}},
	})
	contents, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "torrents")
	scans := &scanControllerStub{}
	importer := testImporter(t, root, scans)
	result, err := importer.Import(context.Background(), bytes.NewReader(contents), "")
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if result.SourceID == "" || result.Name != "Artist - Album" || result.Tracks != 1 || scans.calls != 1 {
		t.Fatalf("result = %#v, scans = %d", result, scans.calls)
	}
	stored, err := os.ReadFile(filepath.Join(root, result.SourceID+".torrent"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, contents) {
		t.Fatal("stored metainfo differs from upload")
	}
}

func TestSourceManagerRemovesTorrentAndSynchronizesCatalog(t *testing.T) {
	t.Parallel()

	fixturePath := filepath.Join(t.TempDir(), "fixture.torrent")
	writeTorrent(t, fixturePath, metainfo.Info{
		Name: "Artist - Album", PieceLength: 16 * 1024, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{{Length: 100, Path: []string{"Song.mp3"}}},
	})
	contents, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	metadataRoot := t.TempDir()
	provider, err := torrentprovider.NewStreaming(metadataRoot, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	scans := &scanControllerStub{}
	imports := testImporter(t, metadataRoot, scans)
	result, err := imports.Import(t.Context(), bytes.NewReader(contents), "")
	if err != nil {
		t.Fatal(err)
	}
	manager := NewSourceManager(provider, imports)
	if err := manager.RemoveSource(t.Context(), result.SourceID, false); err != nil {
		t.Fatal(err)
	}
	if scans.calls != 2 {
		t.Fatalf("scan calls = %d, want 2", scans.calls)
	}
	for _, m := range []*Importer{imports, testImporter(t, metadataRoot, scans)} {
		if jobs, err := m.SourceImports(t.Context()); err != nil || len(jobs) != 0 {
			t.Fatalf("stale import after removal: %+v %v", jobs, err)
		}
	}
}

func TestImportReportsSkippedRegistrationAndAllowsRetry(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	root, cache := t.TempDir(), t.TempDir()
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
	importer := testImporterWithCatalog(t, root, scanner.NewManager(ctx, New(root, catalog, provider)), catalog)
	fixture := filepath.Join(t.TempDir(), "single.torrent")
	writeTorrent(t, fixture, metainfo.Info{
		Name: "Song.mp3", Length: 5, PieceLength: 16384, Pieces: make([]byte, 20),
	})
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := torrentprovider.ParseCatalog(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	// Block the destination directory of a legacy cache migration.
	blocker := filepath.Join(cache, preview.InfoHash)
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "Song.mp3"), []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := importer.Import(ctx, bytes.NewReader(data), ""); !errors.Is(err, errSkippedTorrent) {
		t.Fatalf("import with blocked migration = %v, want registration failure", err)
	}

	job := waitForImportState(t, importer, "failed")
	if job.Warnings != 1 || job.Error != "scanner skipped this torrent" {
		t.Fatalf("skipped registration: %+v", job)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "unrelated.torrent"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := importer.Import(ctx, bytes.NewReader(data), ""); err != nil || result.Warnings != 0 {
		t.Fatalf("retry with unrelated warning: %+v, %v", result, err)
	}
	if _, err := catalog.Track(ctx, preview.Tracks[0].Track.ID); err != nil {
		t.Fatalf("find previewed track after import: %v", err)
	}
}

func TestImportedContentKindSurvivesReopenAndManualUpload(t *testing.T) {
	root := t.TempDir()
	data, _ := magnetFixture(t)
	importer := testImporter(t, root, &scanControllerStub{})
	result, err := importer.Import(t.Context(), bytes.NewReader(data), "audiobook")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := importer.Import(t.Context(), bytes.NewReader(data), ""); err != nil {
		t.Fatal(err)
	}
	provider, err := torrentprovider.NewStreaming(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	sources, err := provider.ManagedSources(t.Context())
	if err != nil || len(sources) != 1 || sources[0].ContentKind != "audiobook" {
		t.Fatalf("reopened sources: %+v %v", sources, err)
	}
	if err := provider.RemoveSource(t.Context(), result.SourceID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := importer.Import(t.Context(), bytes.NewReader(data), ""); err != nil {
		t.Fatal(err)
	}
	sources, err = provider.ManagedSources(t.Context())
	if err != nil || len(sources) != 1 || sources[0].ContentKind != "" {
		t.Fatalf("manual upload inherited removed classification: %+v %v", sources, err)
	}
}
