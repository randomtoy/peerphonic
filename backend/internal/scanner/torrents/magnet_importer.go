package torrents

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

const scanRetryInterval = 500 * time.Millisecond

type magnetMetadataFetcher interface {
	FetchMagnetMetadata(ctx context.Context, uri string) ([]byte, error)
}

type importRecord struct {
	Import domain.SourceImport `json:"import"`
	URI    string              `json:"uri,omitempty"`
	File   *ports.SourceReview `json:"file,omitempty"`
	Review *ports.SourceReview `json:"review,omitempty"`
}

// Importer owns one persistent job per source for uploads and magnets.
// Scanning jobs retain a digest and never need a second peer exchange.
type Importer struct {
	ctx             context.Context
	cancel          context.CancelFunc
	root            string
	fetcher         magnetMetadataFetcher
	reviewedFetcher magnetMetadataFetcher
	scans           scanController

	mu   sync.Mutex
	jobs map[string]importRecord
	wg   sync.WaitGroup
}

func NewImporter(
	ctx context.Context,
	root string,
	fetcher, reviewedFetcher magnetMetadataFetcher,
	scans scanController,
) (*Importer, error) {
	workerContext, cancel := context.WithCancel(ctx)
	manager := &Importer{
		ctx: workerContext, cancel: cancel, root: root,
		fetcher: fetcher, reviewedFetcher: reviewedFetcher, scans: scans,
		jobs: make(map[string]importRecord),
	}
	if err := manager.load(); err != nil {
		cancel()
		return nil, err
	}
	manager.mu.Lock()
	for _, record := range manager.jobs {
		switch record.Import.State {
		case domain.SourceImportStateFetching, domain.SourceImportStateScanning:
			manager.startLocked(record)
		}
	}
	manager.mu.Unlock()
	return manager, nil
}

func (m *Importer) ImportURI(ctx context.Context, uri string, review *ports.SourceReview) (domain.SourceImport, error) {
	if err := ctx.Err(); err != nil {
		return domain.SourceImport{}, err
	}
	uri = strings.TrimSpace(uri)
	magnet, err := metainfo.ParseMagnetUri(uri)
	if err != nil {
		return domain.SourceImport{}, fmt.Errorf("parse magnet URI: %w", err)
	}
	id := magnet.InfoHash.HexString()
	if magnet.InfoHash.IsZero() {
		return domain.SourceImport{}, ports.ErrInvalidMetadata
	}
	if review != nil {
		if m.reviewedFetcher == nil || (review.ContentKind != domain.ContentMusic && review.ContentKind != domain.ContentAudiobook) {
			return domain.SourceImport{}, ports.ErrInvalidMetadata
		}
		// Never persist private indexer parameters or hand them to the
		// manual magnet client. The isolated fetcher only needs the hash.
		uri = "magnet:?xt=urn:btih:" + id
		magnet.DisplayName = ""
		snapshot := *review
		review = &snapshot
	}
	now := time.Now().UTC()

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ctx.Err(); err != nil {
		return domain.SourceImport{}, err
	}
	if existing, ok := m.jobs[id]; ok && existing.Import.State != domain.SourceImportStateFailed &&
		(existing.Import.State != domain.SourceImportStateReady || existing.File == nil || m.verifySaved(existing) == nil) {
		if review != nil && (existing.Review == nil || *existing.Review != *review) && (existing.File == nil || *existing.File != *review) {
			return domain.SourceImport{}, ports.ErrMetadataMismatch
		}
		return existing.Import, nil
	}
	createdAt := now
	if existing, ok := m.jobs[id]; ok && !existing.Import.CreatedAt.IsZero() {
		createdAt = existing.Import.CreatedAt
	}
	record := importRecord{
		Import: domain.SourceImport{
			ID: id, Provider: torrentprovider.Name, Name: strings.TrimSpace(magnet.DisplayName),
			SourceID: id, State: domain.SourceImportStateFetching,
			CreatedAt: createdAt, UpdatedAt: now,
		},
		URI: uri, Review: review,
	}
	if err := m.storeLocked(record); err != nil {
		return domain.SourceImport{}, err
	}
	m.startLocked(record)
	return record.Import, nil
}

func (m *Importer) SourceImports(ctx context.Context) ([]domain.SourceImport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]domain.SourceImport, 0, len(m.jobs))
	for _, record := range m.jobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result = append(result, record.Import)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].UpdatedAt.After(result[j].UpdatedAt)
	})
	return result, nil
}

func (m *Importer) Close() {
	m.mu.Lock()
	m.cancel()
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *Importer) startLocked(record importRecord) {
	m.wg.Go(func() { m.run(record) })
}

func (m *Importer) run(record importRecord) {
	id := record.Import.ID
	if record.File != nil {
		if err := m.verifySaved(record); err != nil {
			m.fail(id, err)
			return
		}
	} else {
		var err error
		record, err = m.fetchAndSave(record)
		if err != nil {
			if m.ctx.Err() == nil {
				m.fail(id, err)
			}
			return
		}
	}
	if errors.Is(m.scan(record), scanner.ErrScanInProgress) {
		m.retryScan(record)
	}
}

func (m *Importer) fetchAndSave(record importRecord) (importRecord, error) {
	fetcher := m.fetcher
	ctx := m.ctx
	var kind domain.ContentKind
	if record.Review != nil {
		if m.reviewedFetcher == nil {
			return record, ports.ErrUnsupportedSearch
		}
		fetcher = m.reviewedFetcher
		kind = record.Review.ContentKind
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}
	contents, err := fetcher.FetchMagnetMetadata(ctx, record.URI)
	if err != nil {
		return record, fmt.Errorf("fetch torrent metadata: %w", err)
	}
	file, err := fileRecord(contents, kind)
	if err != nil {
		return record, err
	}
	if file.Import.ID != record.Import.ID || (record.Review != nil && file.File.Digest != record.Review.Digest) {
		return record, ports.ErrMetadataMismatch
	}
	file.Import.CreatedAt = record.Import.CreatedAt
	m.mu.Lock()
	err = m.storeLocked(file)
	m.mu.Unlock()
	if err != nil {
		return record, err
	}
	return file, m.save(file, contents)
}

func (m *Importer) fail(id string, cause error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	record := m.jobs[id]
	record.Import.State = domain.SourceImportStateFailed
	record.Import.Error = "could not import torrent metadata"
	if errors.Is(cause, ports.ErrMetadataMismatch) {
		record.Import.Error = "metadata changed, preview the offer again"
	} else if errors.Is(cause, os.ErrNotExist) {
		record.Import.Error = "saved torrent metadata is missing"
	}
	record.Import.UpdatedAt = time.Now().UTC()
	m.jobs[id] = record
	_ = m.persistLocked(record)
}

func (m *Importer) storeLocked(record importRecord) error {
	if err := m.persistLocked(record); err != nil {
		return err
	}
	m.jobs[record.Import.ID] = record
	return nil
}

func (m *Importer) load() error {
	root := filepath.Join(m.root, "imports")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read torrent import jobs: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		contents, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			return fmt.Errorf("read torrent import job %q: %w", entry.Name(), err)
		}
		var record importRecord
		if err := json.Unmarshal(contents, &record); err != nil {
			return fmt.Errorf("decode torrent import job %q: %w", entry.Name(), err)
		}
		id := record.Import.ID
		if _, err := hex.DecodeString(id); err != nil || len(id) != 40 || entry.Name() != id+".json" || (record.URI == "" && record.File == nil) {
			return fmt.Errorf("torrent import job %q is incomplete", entry.Name())
		}
		if record.Import.State == domain.SourceImportStateScanning || record.Import.State == domain.SourceImportStateReady {
			legacy := record.File == nil
			if err := m.reconcileSaved(&record); err != nil {
				record.Import.State = domain.SourceImportStateFailed
				record.Import.Error = "saved metadata missing or changed"
				record.Import.UpdatedAt = time.Now().UTC()
			}
			if legacy && record.File != nil || record.Import.State == domain.SourceImportStateFailed {
				if err := m.persistLocked(record); err != nil {
					return err
				}
			}
		}
		m.jobs[record.Import.ID] = record
	}
	return nil
}

func (m *Importer) reconcileSaved(record *importRecord) error {
	// Older magnet jobs only recorded the URI. Their scanning state could
	// precede the file write, so only those jobs may need another fetch.
	if record.File == nil {
		id := record.Import.ID
		data, err := os.ReadFile(filepath.Join(m.root, id+".torrent"))
		if os.IsNotExist(err) && record.Import.State == domain.SourceImportStateScanning {
			return nil
		}
		if err != nil {
			return err
		}
		var kind domain.ContentKind
		if record.Review != nil {
			kind = record.Review.ContentKind
		}
		file, err := fileRecord(data, kind)
		if err != nil || file.Import.ID != id || (record.Review != nil && record.Review.Digest != file.File.Digest) {
			return ports.ErrMetadataMismatch
		}
		record.File, record.URI, record.Review = file.File, "", nil
		record.Import.Tracks, record.Import.Name = file.Import.Tracks, file.Import.Name
	}
	if record.Import.State == domain.SourceImportStateReady {
		return m.verifySaved(*record)
	}
	// Pending jobs verify their file in the worker immediately before scanning.
	return nil
}

func (m *Importer) persistLocked(record importRecord) error {
	root := filepath.Join(m.root, "imports")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("create torrent import job directory: %w", err)
	}
	temporary, err := os.CreateTemp(root, ".peerphonic-import-*")
	if err != nil {
		return fmt.Errorf("create temporary torrent import job: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("secure temporary torrent import job: %w", err)
	}
	if err := json.NewEncoder(temporary).Encode(record); err != nil {
		temporary.Close()
		return fmt.Errorf("encode torrent import job: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync torrent import job: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close torrent import job: %w", err)
	}
	if err := os.Rename(temporaryPath, filepath.Join(root, record.Import.ID+".json")); err != nil {
		return fmt.Errorf("commit torrent import job: %w", err)
	}
	return nil
}
