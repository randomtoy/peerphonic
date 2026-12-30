package torrent

import (
	"cmp"
	"slices"
	"strings"

	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/safedisplay"
)

// Preserve album discovery order and every individual file, even when two
// provisional tracks would have the same logical identity.
func previewContents(catalog ParsedCatalog) ports.TorrentPreview {
	out := ports.TorrentPreview{Tracks: len(catalog.Tracks), Files: len(catalog.Files), TotalBytes: catalog.TotalBytes}
	albums := make(map[string]int)
	type discKey struct{ album, number int }
	discs := make(map[discKey]int)
	audio := 0
	for _, file := range catalog.Files {
		relative := strings.TrimPrefix(file.Path, catalog.Name+"/")
		if file.Kind != FileAudio {
			reason := "unsupported"
			if file.Kind == FileArtwork {
				reason = "artwork"
			}
			out.SkippedFiles = append(out.SkippedFiles, ports.PreviewFile{Path: safedisplay.Text(relative), SizeBytes: file.Size, Reason: reason})
			continue
		}
		track := catalog.Tracks[audio].Track
		audio++
		i, ok := albums[track.AlbumID]
		if !ok {
			i = len(out.Albums)
			albums[track.AlbumID] = i
			out.Albums = append(out.Albums, ports.PreviewAlbum{Artist: safedisplay.Text(track.Artist), Title: safedisplay.Text(track.Album)})
		}
		album := &out.Albums[i]
		key := discKey{i, track.DiscNumber}
		j, ok := discs[key]
		if !ok {
			j = len(album.Discs)
			discs[key] = j
			album.Discs = append(album.Discs, ports.PreviewDisc{Number: track.DiscNumber})
		}
		disc := &album.Discs[j]
		album.SizeBytes += track.Size
		disc.SizeBytes += track.Size
		disc.Tracks = append(disc.Tracks, ports.PreviewTrack{
			Number: track.TrackNumber, Title: safedisplay.Text(track.Title), Format: track.Suffix, SizeBytes: track.Size,
		})
	}
	for _, album := range out.Albums {
		slices.SortFunc(album.Discs, func(a, b ports.PreviewDisc) int { return cmp.Compare(a.Number, b.Number) })
		for _, disc := range album.Discs {
			slices.SortStableFunc(disc.Tracks, func(a, b ports.PreviewTrack) int { return cmp.Compare(a.Number, b.Number) })
		}
	}
	return out
}
