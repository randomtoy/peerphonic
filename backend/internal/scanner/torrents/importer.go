package torrents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"time"

	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/safedisplay"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

type scanController interface {
	ScanNow(ctx context.Context) (scanner.Report, error)
}

// Import returns synchronously when the scanner is free. Once accepted,
// the job belongs to the application, independent of the HTTP connection.
func (m *Importer) Import(ctx context.Context, source io.Reader, kind domain.ContentKind) (ports.SourceImportResult, error) {
	if kind != "" && kind != domain.ContentMusic && kind != domain.ContentAudiobook {
		return ports.SourceImportResult{}, fmt.Errorf("invalid source content type")
	}
	data, err := io.ReadAll(&contextReader{ctx: ctx, reader: source})
	if err != nil {
		return ports.SourceImportResult{}, fmt.Errorf("read torrent upload: %w", err)
	}
	record, err := fileRecord(data, kind)
	if err != nil {
		return ports.SourceImportResult{}, err
	}
	id := record.Import.ID
	m.mu.Lock()
	if ctx.Err() != nil || m.ctx.Err() != nil {
		m.mu.Unlock()
		return ports.SourceImportResult{}, context.Canceled
	}
	if prev, ok := m.jobs[id]; ok {
		same := prev.File != nil && prev.File.Digest == record.File.Digest &&
			(kind == "" || prev.File.ContentKind == kind)
		switch prev.Import.State {
		case domain.SourceImportStateScanning, domain.SourceImportStateFetching:
			m.mu.Unlock()
			if !same {
				return ports.SourceImportResult{}, ports.ErrSourceBusy
			}
			return importResult(prev.Import), nil
		case domain.SourceImportStateReady:
			if same && m.verifySaved(prev) == nil {
				err := m.checkCatalog(ctx, prev)
				if err == nil {
					m.mu.Unlock()
					return importResult(prev.Import), nil
				}
				if !errors.Is(err, errMissingSources) {
					m.mu.Unlock()
					return ports.SourceImportResult{}, fmt.Errorf("%w: %w", ports.ErrImportRegistration, err)
				}
			}
		}
	}
	if err := m.storeLocked(record); err != nil {
		m.mu.Unlock()
		return ports.SourceImportResult{}, err
	}
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	// A failed registration can be retried without touching the saved file.
	if m.verifySaved(record) != nil {
		if err := m.save(record, data); err != nil {
			m.fail(record, err)
			return ports.SourceImportResult{}, err
		}
	}
	err = m.scan(&record)
	if errors.Is(err, scanner.ErrScanInProgress) {
		m.wg.Go(func() { m.retryScan(record) })
		return importResult(record.Import), nil
	}
	if err != nil {
		return ports.SourceImportResult{}, fmt.Errorf("%w: %w", ports.ErrImportRegistration, err)
	}
	return importResult(record.Import), nil
}

func importResult(job domain.SourceImport) ports.SourceImportResult {
	result := ports.SourceImportResult{SourceID: job.SourceID, Name: job.Name, Tracks: job.Tracks, Warnings: job.Warnings}
	if job.State != domain.SourceImportStateReady {
		result.JobID = job.ID
	}
	return result
}

func fileRecord(data []byte, kind domain.ContentKind) (importRecord, error) {
	if len(data) > ports.MaxTorrentMetadataBytes {
		return importRecord{}, ports.ErrMetadataTooLarge
	}
	metadata, err := torrentprovider.ParseCatalog(bytes.NewReader(data))
	if err != nil {
		return importRecord{}, err
	}
	if len(metadata.Tracks) == 0 {
		return importRecord{}, ports.ErrNoAudioFiles
	}
	keys := make([]string, len(metadata.Tracks))
	for i, track := range metadata.Tracks {
		keys[i] = track.Ref.Key
	}
	now := time.Now().UTC()
	return importRecord{
		Import: domain.SourceImport{ID: metadata.InfoHash, SourceID: metadata.InfoHash, Name: safedisplay.Text(metadata.Name),
			Provider: torrentprovider.Name, Tracks: len(metadata.Tracks), State: domain.SourceImportStateScanning,
			CreatedAt: now, UpdatedAt: now},
		File: &ports.SourceReview{ContentKind: kind, Digest: sha256.Sum256(data)},
		keys: keys,
	}, nil
}

func (m *Importer) save(record importRecord, data []byte) error {
	base := filepath.Join(m.root, record.Import.ID)
	if err := m.writeMetadata(base+".torrent", data); err != nil {
		return err
	}
	// A manual upload has no classification and preserves an existing one.
	if kind := record.File.ContentKind; kind != "" {
		if err := m.writeMetadata(base+".kind", []byte(kind)); err != nil {
			return fmt.Errorf("save source content type: %w", err)
		}
	}
	return nil
}

// verifySaved prevents a retry from registering a missing or replaced file.
func (m *Importer) verifySaved(record importRecord) error {
	base := filepath.Join(m.root, record.Import.ID)
	f, err := os.Open(base + ".torrent")
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if !bytes.Equal(hash.Sum(nil), record.File.Digest[:]) {
		return ports.ErrMetadataMismatch
	}
	return m.verifyKind(record)
}

func (m *Importer) verifyKind(record importRecord) error {
	if kind := record.File.ContentKind; kind != "" {
		stored, err := os.ReadFile(filepath.Join(m.root, record.Import.ID+".kind"))
		if err != nil {
			return err
		}
		if string(stored) != string(kind) {
			return ports.ErrMetadataMismatch
		}
	}
	return nil
}

var (
	errMissingSources = errors.New("catalog is missing imported sources")
	errCatalogCheck   = errors.New("could not check imported sources")
)

// A local match, a different encoding, or a stale track ID is insufficient.
// Check the exact file references independently of logical track identity.
func (m *Importer) checkCatalog(ctx context.Context, record importRecord) error {
	ok, err := m.catalog.HasSourceKeys(ctx, torrentprovider.Name, record.keys)
	if err != nil {
		return fmt.Errorf("%w: %w", errCatalogCheck, err)
	}
	if !ok {
		return errMissingSources
	}
	return nil
}

func (m *Importer) scan(record *importRecord) error {
	id := record.Import.ID
	report, err := m.scans.ScanNow(m.ctx)
	if m.ctx.Err() != nil {
		return m.ctx.Err()
	}
	if errors.Is(err, scanner.ErrScanInProgress) {
		return err
	}
	if err == nil {
		target := filepath.Join(m.root, id+".torrent")
		for _, warning := range report.Warnings {
			if warning.Path != target {
				continue
			}
			record.Import.Warnings++
			if errors.Is(warning.Err, errSkippedTorrent) {
				err = fmt.Errorf("register imported torrent: %w", warning.Err)
				break
			}
		}
	}
	if err == nil {
		err = m.verifySaved(*record)
	}
	if err == nil {
		err = m.checkCatalog(m.ctx, *record)
	}
	if m.ctx.Err() != nil {
		return m.ctx.Err()
	}
	if err != nil {
		m.fail(*record, err)
		return err
	}
	record.Import.State = domain.SourceImportStateReady
	record.Import.UpdatedAt = time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.storeLocked(*record); err != nil {
		// The disk record still requests a scan on restart. Do not leave an
		// inactive job in the running state for this process.
		record.Import.State = domain.SourceImportStateFailed
		record.Import.Error = "could not save import status"
		m.jobs[id] = *record
		return err
	}
	return nil
}

func (m *Importer) retryScan(record importRecord) {
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(scanRetryInterval):
		}
		if err := m.verifySaved(record); err != nil {
			m.fail(record, err)
			return
		}
		if !errors.Is(m.scan(&record), scanner.ErrScanInProgress) {
			return
		}
	}
}

func (i *Importer) writeMetadata(target string, contents []byte) error {
	temporary, err := os.CreateTemp(i.root, ".peerphonic-torrent-*")
	if err != nil {
		return fmt.Errorf("create temporary torrent metadata: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(contents); err != nil {
		temporary.Close()
		return fmt.Errorf("write torrent metadata: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync torrent metadata: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close torrent metadata: %w", err)
	}
	if err := os.Rename(temporaryPath, target); err != nil {
		return fmt.Errorf("commit torrent metadata: %w", err)
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

// afterScan reconciles completed jobs with the atomic provider replacement.
// Active jobs verify their own result in scan. Only a transition back to
// ready needs another database lookup, even for large libraries.
func (m *Importer) afterScan(ctx context.Context, registered map[string]string, warnings []scanner.Warning) error {
	counts := make(map[string]int)
	for _, warning := range warnings {
		counts[warning.Path]++
	}
	m.mu.Lock()
	jobs := maps.Clone(m.jobs)
	m.mu.Unlock()
	var saveErr error
	for id, record := range jobs {
		before := record.Import
		if ctx.Err() != nil || m.ctx.Err() != nil {
			break
		}
		if record.File == nil {
			continue
		}
		path := filepath.Join(m.root, id+".torrent")
		count := counts[path]
		switch record.Import.State {
		case domain.SourceImportStateReady:
			if registered[path] != id {
				record.Import.State = domain.SourceImportStateFailed
				record.Import.Error = importError(errMissingSources)
				if count > 0 {
					record.Import.Error = importError(errSkippedTorrent)
				}
			} else if count == record.Import.Warnings {
				continue
			}
		case domain.SourceImportStateFailed:
			if registered[path] != id {
				continue
			}
			// A new scan may have repaired an earlier registration failure.
			record.Import.State = domain.SourceImportStateReady
			if err := m.reconcileSaved(&record); err != nil {
				continue
			}
			record.Import.Error = ""
		default:
			continue
		}
		record.Import.Warnings = count
		record.Import.UpdatedAt = time.Now().UTC()
		// The source may have been removed or resubmitted during verification.
		m.mu.Lock()
		if current, ok := m.jobs[id]; ok && current.Import == before {
			m.jobs[id] = record
			if err := m.persistLocked(record); err != nil {
				saveErr = errors.New("could not save updated import status")
			}
		}
		m.mu.Unlock()
	}
	return saveErr
}
