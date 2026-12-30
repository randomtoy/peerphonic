package torrents

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

type importURICodec interface {
	SealImportURI(id, uri string) ([]byte, error)
	OpenImportURI(id string, encrypted []byte) (string, error)
}

type journalRecord struct {
	importRecord
	LegacyURI    string `json:"uri,omitempty"`
	EncryptedURI []byte `json:"encryptedURI,omitempty"`
}

type importRecord struct {
	// Derived from verified metainfo. Never copy file paths into the journal.
	keys   []string
	Import domain.SourceImport `json:"import"`
	URI    string              `json:"-"`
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
	catalog         ports.SourceRegistry
	codec           importURICodec

	mu   sync.Mutex
	jobs map[string]importRecord
	wg   sync.WaitGroup
}

func NewImporter(
	ctx context.Context,
	root string,
	fetcher, reviewedFetcher magnetMetadataFetcher,
	scans scanController, catalog ports.SourceRegistry, codec importURICodec,
) (*Importer, error) {
	if codec == nil {
		return nil, errors.New("torrent imports require a credential codec")
	}
	if catalog == nil {
		return nil, errors.New("torrent imports require a source registry")
	}
	workerContext, cancel := context.WithCancel(ctx)
	manager := &Importer{
		ctx: workerContext, cancel: cancel, root: root,
		fetcher: fetcher, reviewedFetcher: reviewedFetcher, scans: scans, catalog: catalog, codec: codec,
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
		(existing.Import.State != domain.SourceImportStateReady || m.verifySaved(existing) == nil) {
		if review != nil && (existing.Review == nil || *existing.Review != *review) && (existing.File == nil || *existing.File != *review) {
			return domain.SourceImport{}, ports.ErrMetadataMismatch
		}
		if existing.Import.State == domain.SourceImportStateReady {
			err := m.checkCatalog(ctx, existing)
			if err == nil {
				return existing.Import, nil
			}
			if !errors.Is(err, errMissingSources) {
				return domain.SourceImport{}, fmt.Errorf("%w: %w", ports.ErrImportRegistration, err)
			}
			existing.Import.State = domain.SourceImportStateScanning
			existing.Import.UpdatedAt = now
			existing.Import.Warnings = 0
			if err := m.storeLocked(existing); err != nil {
				return domain.SourceImport{}, err
			}
			m.startLocked(existing)
		}
		return existing.Import, nil
	}
	createdAt := now
	if existing, ok := m.jobs[id]; ok && !existing.Import.CreatedAt.IsZero() {
		createdAt = existing.Import.CreatedAt
	}
	record := importRecord{
		Import: domain.SourceImport{
			ID: id, Provider: torrentprovider.Name, Name: importName(magnet.DisplayName),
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
		item := record.Import
		item.RetryFrom = record.retryFrom()
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].UpdatedAt.After(result[j].UpdatedAt)
	})
	return result, nil
}

func (r importRecord) retryFrom() domain.SourceImportState {
	if r.Import.State != domain.SourceImportStateFailed {
		return ""
	}
	if r.File != nil {
		return domain.SourceImportStateScanning
	}
	if r.URI != "" {
		return domain.SourceImportStateFetching
	}
	return ""
}

// RetrySourceImport resumes the failed attempt the caller reviewed. A scan
// must never silently turn into another peer request for the same source.
func (m *Importer) RetrySourceImport(ctx context.Context, id string, updatedAt time.Time, from domain.SourceImportState) (domain.SourceImport, error) {
	var empty domain.SourceImport
	m.mu.Lock()
	record, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return empty, ports.ErrNotFound
	}
	if from == "" || from != record.retryFrom() || !record.Import.UpdatedAt.Equal(updatedAt) {
		return empty, ports.ErrImportChanged
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if from == domain.SourceImportStateScanning {
		// Failed records loaded from disk have no in-memory source keys.
		if err := m.reconcileSaved(&record); err != nil {
			return empty, fmt.Errorf("%w: %w", ports.ErrMetadataMismatch, err)
		}
		if err := m.verifyKind(record); err != nil {
			return empty, fmt.Errorf("%w: %w", ports.ErrMetadataMismatch, err)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := m.ctx.Err(); err != nil {
		return empty, err
	}
	current, ok := m.jobs[id]
	if !ok || !current.Import.UpdatedAt.Equal(updatedAt) || current.retryFrom() != from {
		return empty, ports.ErrImportChanged
	}
	record.Import.State = from
	record.Import.Error = ""
	record.Import.Warnings = 0
	record.Import.UpdatedAt = time.Now().UTC()
	if err := m.storeLocked(record); err != nil {
		return empty, err
	}
	m.startLocked(record)
	return record.Import, nil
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
	if record.File != nil {
		if err := m.verifySaved(record); err != nil {
			m.fail(record, err)
			return
		}
	} else {
		var err error
		record, err = m.fetchAndSave(record)
		if err != nil {
			if m.ctx.Err() == nil {
				m.fail(record, err)
			}
			return
		}
	}
	if errors.Is(m.scan(&record), scanner.ErrScanInProgress) {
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

// A display name can itself be a signed URL supplied by an indexer or magnet.
func importName(name string) string {
	name = strings.TrimSpace(name)
	lower := strings.ToLower(name)
	for _, marker := range []string{"://", "magnet:", "apikey=", "api_key=", "passkey=", "password=", "token="} {
		if strings.Contains(lower, marker) {
			return ""
		}
	}
	return name
}

// Do not expose scanner paths, tracker parameters or database errors.
func importError(cause error) string {
	switch {
	case errors.Is(cause, errSkippedTorrent):
		return "scanner skipped this torrent"
	case errors.Is(cause, errMissingSources):
		return "some imported files are missing from the catalog"
	case errors.Is(cause, errCatalogCheck):
		return "could not verify the imported files in the catalog"
	case errors.Is(cause, ports.ErrNoAudioFiles):
		return "torrent contains no supported audio files"
	case errors.Is(cause, ports.ErrMetadataMismatch):
		return "metadata changed, preview the offer again"
	case errors.Is(cause, os.ErrNotExist):
		return "saved torrent metadata is missing"
	default:
		return "could not import torrent metadata"
	}
}

func (m *Importer) fail(record importRecord, cause error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	record.Import.State = domain.SourceImportStateFailed
	record.Import.Error = importError(cause)
	record.Import.UpdatedAt = time.Now().UTC()
	m.jobs[record.Import.ID] = record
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
		var stored journalRecord
		if err := json.Unmarshal(contents, &stored); err != nil {
			return fmt.Errorf("decode torrent import job %q: %w", entry.Name(), err)
		}
		record := stored.importRecord
		id := record.Import.ID
		if _, err := hex.DecodeString(id); err != nil || len(id) != 40 || entry.Name() != id+".json" {
			return fmt.Errorf("torrent import job %q is incomplete", entry.Name())
		}
		cleanName := importName(record.Import.Name)
		rewrite := stored.LegacyURI != "" || record.Import.Name != cleanName
		record.Import.Name = cleanName
		// Old manual jobs could include raw fetch errors with signed tracker URLs.
		if stored.LegacyURI != "" && record.Import.Error != "" {
			record.Import.Error = "could not import torrent metadata"
		}
		switch {
		case record.File != nil:
			// A saved file is sufficient for all future scan attempts.
			rewrite = rewrite || len(stored.EncryptedURI) != 0
		case record.Review != nil:
			record.URI = "magnet:?xt=urn:btih:" + id
		case len(stored.EncryptedURI) != 0:
			record.URI, err = m.codec.OpenImportURI(id, stored.EncryptedURI)
			if err != nil {
				// Leave the ciphertext intact so restoring the key can recover the job.
				record.Import.State = domain.SourceImportStateFailed
				record.Import.Error = "could not open import credentials"
				m.jobs[id] = record
				continue
			}
		case stored.LegacyURI != "":
			record.URI = stored.LegacyURI
		default:
			return fmt.Errorf("torrent import job %q is incomplete", entry.Name())
		}
		if record.Import.State == domain.SourceImportStateScanning || record.Import.State == domain.SourceImportStateReady {
			legacy := record.File == nil
			if err := m.reconcileSaved(&record); err != nil {
				if m.ctx.Err() != nil {
					return m.ctx.Err()
				}
				record.Import.State = domain.SourceImportStateFailed
				record.Import.Error = importError(err)
				record.Import.UpdatedAt = time.Now().UTC()
				rewrite = true
			}
			rewrite = rewrite || (legacy && record.File != nil)
		}
		if rewrite {
			if err := m.persistLocked(record); err != nil {
				return err
			}
		}
		m.jobs[record.Import.ID] = record
	}
	return nil
}

func (m *Importer) reconcileSaved(record *importRecord) error {
	// Older magnet jobs only recorded the URI. Their scanning state could
	// precede the file write, so only those jobs may need another fetch.
	id := record.Import.ID
	f, err := os.Open(filepath.Join(m.root, id+".torrent"))
	if os.IsNotExist(err) && record.File == nil && record.Import.State == domain.SourceImportStateScanning {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, ports.MaxTorrentMetadataBytes+1))
	if err != nil {
		return err
	}
	if len(data) > ports.MaxTorrentMetadataBytes {
		return ports.ErrMetadataTooLarge
	}
	review := record.File
	if review == nil {
		review = record.Review
	}
	var kind domain.ContentKind
	if review != nil {
		kind = review.ContentKind
	}
	file, err := fileRecord(data, kind)
	if err != nil || file.Import.ID != id || (review != nil && review.Digest != file.File.Digest) {
		return ports.ErrMetadataMismatch
	}
	record.keys = file.keys
	record.File, record.URI, record.Review = file.File, "", nil
	record.Import.Tracks, record.Import.Name = file.Import.Tracks, file.Import.Name
	if record.Import.State == domain.SourceImportStateReady {
		if err := m.verifyKind(*record); err != nil {
			return err
		}
		return m.checkCatalog(m.ctx, *record)
	}
	return nil
}

func (m *Importer) persistLocked(record importRecord) error {
	stored := journalRecord{importRecord: record}
	// Reviewed magnets need only the job ID. Manual magnets may need
	// private tracker parameters again after a restart.
	if record.URI != "" && record.Review == nil && record.File == nil {
		encrypted, err := m.codec.SealImportURI(record.Import.ID, record.URI)
		if err != nil {
			return errors.New("protect torrent import credentials")
		}
		stored.EncryptedURI = encrypted
	}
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
	if err := json.NewEncoder(temporary).Encode(stored); err != nil {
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
