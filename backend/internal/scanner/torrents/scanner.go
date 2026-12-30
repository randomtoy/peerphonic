package torrents

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

var errSkippedTorrent = errors.New("skipped torrent metadata")

type Scanner struct {
	root      string
	catalog   ports.Catalog
	provider  *torrentprovider.Provider
	extractor scanner.Extractor
	artwork   scanner.ArtworkWriter
	imports   atomic.Pointer[Importer]
}

func New(root string, catalog ports.Catalog, provider *torrentprovider.Provider) *Scanner {
	return &Scanner{root: root, catalog: catalog, provider: provider}
}

func NewWithEnrichment(
	root string,
	catalog ports.Catalog,
	provider *torrentprovider.Provider,
	extractor scanner.Extractor,
	artwork scanner.ArtworkWriter,
) *Scanner {
	return &Scanner{
		root: root, catalog: catalog, provider: provider, extractor: extractor, artwork: artwork,
	}
}

// TrackImports also accounts for scans started outside the import queue.
// A resumed job may already be scanning when the importer is attached.
func (s *Scanner) TrackImports(imports *Importer) {
	s.imports.Store(imports)
}

func (s *Scanner) Scan(ctx context.Context) (scanner.Report, error) {
	var tracks []domain.TrackSource
	var warnings []scanner.Warning
	seen := make(map[string]struct{})
	registered := make(map[string]string)
	err := filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if os.IsNotExist(walkErr) && path == s.root {
				return fs.SkipAll
			}
			warnings = append(warnings, scanner.Warning{Path: path, Err: fmt.Errorf("%w: %w", errSkippedTorrent, walkErr)})
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".torrent") {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			warnings = append(warnings, scanner.Warning{Path: path, Err: fmt.Errorf("%w: %w", errSkippedTorrent, err)})
			return nil
		}
		metadata, parseErr := s.provider.ReadCatalog(file)
		closeErr := file.Close()
		if parseErr != nil {
			warnings = append(warnings, scanner.Warning{Path: path, Err: fmt.Errorf("%w: %w", errSkippedTorrent, parseErr)})
			return nil
		}
		registered[path] = metadata.InfoHash
		if closeErr != nil {
			warnings = append(warnings, scanner.Warning{Path: path, Err: closeErr})
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			warnings = append(warnings, scanner.Warning{Path: path, Err: infoErr})
		}
		kind, err := metadata.StoredContentKind(s.root)
		if err != nil {
			return err
		}
		for _, track := range metadata.Tracks {
			track.ContentKind = kind
			if _, exists := seen[track.Ref.Key]; exists {
				continue
			}
			seen[track.Ref.Key] = struct{}{}
			if s.extractor != nil {
				if cachedPath, ok := s.provider.CachedPath(track.Ref, track.Track.Size); ok {
					if err := scanner.EnrichTrack(ctx, &track.Track, cachedPath, s.extractor, s.artwork); err != nil {
						warnings = append(warnings, scanner.Warning{Path: path, Err: fmt.Errorf("enrich cached track %q: %w", cachedPath, err)})
					}
				}
			}
			if infoErr == nil {
				track.DiscoveredAt = info.ModTime().UTC()
			}
			tracks = append(tracks, track)
		}
		return nil
	})
	if err != nil {
		return scanner.Report{}, fmt.Errorf("walk torrent metadata directory: %w", err)
	}
	if err := s.catalog.ReplaceProviderTracks(ctx, torrentprovider.Name, tracks, nil); err != nil {
		return scanner.Report{}, fmt.Errorf("replace torrent catalog: %w", err)
	}
	if imports := s.imports.Load(); imports != nil {
		if err := imports.afterScan(ctx, registered, warnings); err != nil {
			warnings = append(warnings, scanner.Warning{Path: s.root, Err: err})
		}
	}
	return scanner.Report{Tracks: len(tracks), Warnings: warnings}, nil
}
