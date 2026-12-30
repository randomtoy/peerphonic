package torrents

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type magnetFetcherStub struct {
	contents []byte
	uri      string
	block    bool
	started  chan struct{}
	once     sync.Once
}

func (s *magnetFetcherStub) FetchMagnetMetadata(ctx context.Context, uri string) ([]byte, error) {
	s.once.Do(func() {
		s.uri = uri
		if s.started != nil {
			close(s.started)
		}
	})
	if s.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.contents, nil
}

func TestMagnetImporterCompletesAndPersistsJob(t *testing.T) {
	t.Parallel()

	contents, magnet := magnetFixture(t)
	root := t.TempDir()
	manager, err := newTestImporter(t,
		context.Background(), root, &magnetFetcherStub{contents: contents}, nil, &scanControllerStub{}, registeredSources{},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	created, err := manager.ImportURI(context.Background(), magnet, nil)
	if err != nil {
		t.Fatalf("ImportURI() error = %v", err)
	}
	if created.State != domain.SourceImportStateFetching || created.SourceID == "" {
		t.Fatalf("created import = %#v", created)
	}
	completed := waitForImportState(t, manager, domain.SourceImportStateReady)
	if completed.Name != "Artist - Album" || completed.Tracks != 1 || completed.SourceID != created.ID {
		t.Fatalf("completed import = %#v", completed)
	}
	if _, err := os.Stat(filepath.Join(root, "imports", created.ID+".json")); err != nil {
		t.Fatalf("persisted import job: %v", err)
	}
}

func TestMagnetImporterResumesInterruptedMetadataFetch(t *testing.T) {
	t.Parallel()

	contents, magnet := magnetFixture(t)
	root := t.TempDir()
	started := make(chan struct{})
	first, err := newTestImporter(t,
		context.Background(), root,
		&magnetFetcherStub{block: true, started: started}, nil, &scanControllerStub{}, registeredSources{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.ImportURI(context.Background(), magnet, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("metadata fetch did not start")
	}
	first.Close()

	second, err := newTestImporter(t,
		context.Background(), root, &magnetFetcherStub{contents: contents}, nil, &scanControllerStub{}, registeredSources{},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	completed := waitForImportState(t, second, domain.SourceImportStateReady)
	if completed.Tracks != 1 {
		t.Fatalf("resumed import = %#v", completed)
	}
}

func magnetFixture(t *testing.T) ([]byte, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.torrent")
	writeTorrent(t, path, metainfo.Info{
		Name: "Artist - Album", PieceLength: 16 * 1024, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{{Length: 100, Path: []string{"Song.mp3"}}},
	})
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := metainfo.LoadFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := metadata.UnmarshalInfo()
	if err != nil {
		t.Fatal(err)
	}
	magnet := metadata.Magnet(nil, &info)
	return contents, magnet.String()
}

func waitForImportState(t *testing.T, manager *Importer, state domain.SourceImportState) domain.SourceImport {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items, err := manager.SourceImports(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 1 && items[0].State == state {
			return items[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	items, _ := manager.SourceImports(context.Background())
	t.Fatalf("imports did not reach %q: %#v", state, items)
	return domain.SourceImport{}
}

func TestReviewedMagnetResumesWithOnlyHashAndVerifiedContents(t *testing.T) {
	contents, uri := magnetFixture(t)
	review := &ports.SourceReview{ContentKind: domain.ContentAudiobook, Digest: sha256.Sum256(contents)}
	for _, changed := range []bool{false, true} {
		root := t.TempDir()
		scans := &scanControllerStub{}
		started := make(chan struct{})
		first, err := newTestImporter(t, t.Context(), root, nil, &magnetFetcherStub{block: true, started: started}, scans, registeredSources{})
		if err != nil {
			t.Fatal(err)
		}
		job, err := first.ImportURI(t.Context(), uri+"&tr=https://tracker.invalid/private-passkey", review)
		if err != nil {
			first.Close()
			t.Fatal(err)
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			first.Close()
			t.Fatal("reviewed job did not start")
		}
		first.Close()
		record, err := os.ReadFile(filepath.Join(root, "imports", job.ID+".json"))
		if err != nil || strings.Contains(string(record), "private-passkey") || strings.Contains(string(record), "magnet:") {
			t.Fatal("missing job or leaked private magnet parameters")
		}
		data := contents
		want := domain.SourceImportStateReady
		if changed {
			data = []byte("different metadata")
			want = domain.SourceImportStateFailed
		}
		second, err := newTestImporter(t, t.Context(), root, nil, &magnetFetcherStub{contents: data}, scans, registeredSources{})
		if err != nil {
			t.Fatal(err)
		}
		waitForImportState(t, second, want)
		second.Close()
		kind, err := os.ReadFile(filepath.Join(root, job.ID+".kind"))
		if changed {
			if scans.calls != 0 || !os.IsNotExist(err) {
				t.Fatal("imported changed metadata")
			}
		} else if err != nil || string(kind) != "audiobook" || scans.calls != 1 {
			t.Fatalf("kind %q, err %v, scans %d", kind, err, scans.calls)
		}
	}
}

func TestManualMagnetJournalProtectsPrivateParametersAcrossRestarts(t *testing.T) {
	ctx := t.Context()
	data, uri := magnetFixture(t)
	magnet, err := metainfo.ParseMagnetUri(uri)
	if err != nil {
		t.Fatal(err)
	}
	uri = "magnet:?xt=urn:btih:" + magnet.InfoHash.HexString() + "&tr=https://tracker.invalid/private-passkey&dn=https://proxy.invalid/download?apikey=private-key"
	root := t.TempDir()
	open := func(fetcher *magnetFetcherStub) *Importer {
		t.Helper()
		m, err := newTestImporter(t, ctx, root, fetcher, nil, &scanControllerStub{}, registeredSources{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		return m
	}
	first := open(&magnetFetcherStub{block: true})
	job, err := first.ImportURI(ctx, uri, nil)
	if err != nil || job.Name != "" {
		t.Fatalf("private display name was not suppressed or import failed: %v", err)
	}
	first.Close()
	path := filepath.Join(root, "imports", job.ID+".json")
	check := func(wantSealed bool) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"magnet:", "private-passkey", "private-key", "tracker.invalid", "proxy.invalid"} {
			if strings.Contains(string(raw), marker) {
				t.Fatal("private locator in import journal")
			}
		}
		if strings.Contains(string(raw), "encryptedURI") != wantSealed {
			t.Fatal("unexpected locator retention")
		}
	}
	check(true)

	// A pre-upgrade journal must be rewritten before a worker can resume.
	job.Name = "https://proxy.invalid/download?apikey=private-key"
	job.State = domain.SourceImportStateFailed
	job.Error = "fetch https://tracker.invalid/private-passkey failed"
	legacy, err := json.Marshal(journalRecord{importRecord: importRecord{Import: job}, LegacyURI: uri})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	migrated := open(&magnetFetcherStub{block: true})
	failure := waitForImportState(t, migrated, domain.SourceImportStateFailed)
	if failure.Name != "" || failure.Error != "could not import torrent metadata" {
		t.Fatal("legacy name or private fetch error exposed")
	}
	check(true)
	if _, err := migrated.RetrySourceImport(ctx, failure.ID, failure.UpdatedAt, failure.RetryFrom); err != nil {
		t.Fatal(err)
	}
	migrated.Close()
	check(true)

	key := filepath.Join(root, ".test-key")
	if err := os.Rename(key, key+".saved"); err != nil {
		t.Fatal(err)
	}
	wrongKey := open(&magnetFetcherStub{contents: data})
	failed := waitForImportState(t, wrongKey, domain.SourceImportStateFailed)
	if failed.RetryFrom != "" || failed.Name != "" || failed.Error != "could not open import credentials" {
		t.Fatal("unreadable job should be isolated without contacting peers")
	}
	wrongKey.Close()
	check(true)
	if err := os.Rename(key+".saved", key); err != nil {
		t.Fatal(err)
	}

	fetcher := &magnetFetcherStub{contents: data}
	resumed := open(fetcher)
	waitForImportState(t, resumed, domain.SourceImportStateReady)
	resumed.Close()
	if fetcher.uri != uri {
		t.Fatal("private tracker parameters were not restored")
	}
	check(false)
}
