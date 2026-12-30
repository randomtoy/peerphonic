package services

import (
	"context"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// PreviewCatalog provides no way to attach a source or change library tags.
type PreviewCatalog interface {
	TracksByAlbum(context.Context, string) ([]domain.Track, error)
}

// Compare current metadata, not persisted IDs, which can survive a tag edit.
// Publish hints only after all albums have been checked successfully.
func markPreviewMatches(ctx context.Context, catalog PreviewCatalog, preview *ports.TorrentPreview) {
	if catalog == nil {
		preview.MatchesUnavailable = true
		return
	}
	var matches []*ports.PreviewTrack
	for _, album := range preview.Albums {
		artist, title := domain.CatalogNameKey(album.Artist), domain.CatalogNameKey(album.Title)
		if artist == "" || artist == "unknown artist" || title == "" || title == "unknown album" {
			continue
		}
		tracks, err := catalog.TracksByAlbum(ctx, domain.CanonicalAlbumID(album.Artist, album.Title))
		if err != nil {
			preview.MatchesUnavailable = true
			return
		}
		if len(tracks) == 0 {
			continue
		}
		known := make(map[string]bool, len(tracks))
		for _, track := range tracks {
			if domain.HasCanonicalTrackIdentity(track) {
				known[domain.CanonicalTrackID(track)] = true
			}
		}
		for _, disc := range album.Discs {
			for i := range disc.Tracks {
				item := &disc.Tracks[i]
				candidate := domain.Track{
					Artist: album.Artist, Album: album.Title, Title: item.Title,
					DiscNumber: disc.Number, TrackNumber: item.Number,
				}
				if domain.HasCanonicalTrackIdentity(candidate) && known[domain.CanonicalTrackID(candidate)] {
					matches = append(matches, item)
				}
			}
		}
	}
	for _, track := range matches {
		track.PossibleMatch = true
	}
	preview.PossibleMatches = len(matches)
}
