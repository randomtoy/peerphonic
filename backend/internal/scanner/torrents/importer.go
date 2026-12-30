package torrents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

type scanController interface {
	ScanNow(ctx context.Context) (scanner.Report, error)
}

type Importer struct {
	root  string
	scans scanController
}

func NewImporter(root string, scans scanController) *Importer {
	return &Importer{root: root, scans: scans}
}

func (i *Importer) Import(ctx context.Context, source io.Reader, kind domain.ContentKind) (ports.SourceImportResult, error) {
	if kind != "" && kind != domain.ContentMusic && kind != domain.ContentAudiobook {
		return ports.SourceImportResult{}, fmt.Errorf("invalid source content type")
	}
	contents, err := io.ReadAll(&contextReader{ctx: ctx, reader: source})
	if err != nil {
		return ports.SourceImportResult{}, fmt.Errorf("read torrent upload: %w", err)
	}
	metadata, err := torrentprovider.ParseCatalog(bytes.NewReader(contents))
	if err != nil {
		return ports.SourceImportResult{}, err
	}
	if err := os.MkdirAll(i.root, 0o755); err != nil {
		return ports.SourceImportResult{}, fmt.Errorf("create torrent metadata directory: %w", err)
	}
	target := filepath.Join(i.root, metadata.InfoHash+".torrent")
	if err := i.writeMetadata(target, contents); err != nil {
		return ports.SourceImportResult{}, err
	}
	// A manual upload has no classification and preserves an existing one.
	if kind != "" {
		if err := i.writeMetadata(filepath.Join(i.root, metadata.InfoHash+".kind"), []byte(kind)); err != nil {
			return ports.SourceImportResult{}, fmt.Errorf("save source content type: %w", err)
		}
	}
	report, err := i.scans.ScanNow(ctx)
	if err != nil {
		return ports.SourceImportResult{}, fmt.Errorf("scan imported torrent metadata: %w", err)
	}
	// A scan may succeed overall even when this particular source was skipped.
	for _, warning := range report.Warnings {
		if warning.Path == target && errors.Is(warning.Err, errSkippedTorrent) {
			return ports.SourceImportResult{}, fmt.Errorf("register imported torrent: %w", warning.Err)
		}
	}
	return ports.SourceImportResult{
		SourceID: metadata.InfoHash, Name: metadata.Name, Tracks: len(metadata.Tracks),
	}, nil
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
