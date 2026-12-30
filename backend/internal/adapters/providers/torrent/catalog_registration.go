package torrent

import (
	"fmt"
	"io"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

// ReadCatalog prepares a torrent for playback during scanning and import.
// Call ParseCatalog instead when inspecting an unconfirmed release.
func (p *Provider) ReadCatalog(reader io.Reader) (Catalog, error) {
	parsed, err := ParseCatalog(reader)
	if err != nil {
		return Catalog{}, err
	}
	if err := p.registerCatalog(parsed); err != nil {
		return Catalog{}, err
	}
	return parsed.Catalog, nil
}

func (p *Provider) registerCatalog(parsed ParsedCatalog) error {
	if err := p.migrateLegacyData(parsed.InfoHash, parsed.Files); err != nil {
		return fmt.Errorf("migrate legacy torrent cache: %w", err)
	}
	for _, track := range parsed.Tracks {
		p.registerTrack(track.Ref.Key, track.Track.ID)
	}
	for _, file := range parsed.Files {
		if file.Kind == FileAudio || file.Kind == FileArtwork {
			p.registerCacheFile(parsed.InfoHash+"/"+file.Path, parsed.InfoHash, file.Path)
		}
	}
	for id, logicalPath := range parsed.artworkPaths {
		p.registerArtwork(id, domain.SourceRef{Provider: Name, Key: parsed.InfoHash + "/" + logicalPath})
	}
	return nil
}
