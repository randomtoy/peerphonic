package torrent

import (
	"fmt"
	"io"
	"math"
	"path"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/audioformat"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type Catalog struct {
	InfoHash string
	Name     string
	Tracks   []domain.TrackSource
}

// ParsedCatalog includes every file in metadata order, including non-audio
// files which count towards the release size but do not become tracks.
type ParsedCatalog struct {
	Catalog
	Files        []ParsedFile
	TotalBytes   int64
	artworkPaths map[string]string
}

type FileKind string

const (
	FileAudio   FileKind = "audio"
	FileArtwork FileKind = "artwork"
	FileOther   FileKind = "other"
)

type ParsedFile struct {
	Path        string
	Size        int64
	Kind        FileKind
	ContentType string
}

// ParseCatalog reads metainfo without opening a torrent client, updating the
// provider's indexes or touching cached media.
func ParseCatalog(reader io.Reader) (ParsedCatalog, error) {
	meta, err := metainfo.Load(reader)
	if err != nil {
		return ParsedCatalog{}, fmt.Errorf("read torrent metainfo: %w", err)
	}
	info, err := meta.UnmarshalInfo()
	if err != nil {
		return ParsedCatalog{}, fmt.Errorf("decode torrent info: %w", err)
	}
	files, total, err := parseFiles(info)
	if err != nil {
		return ParsedCatalog{}, err
	}
	result := ParsedCatalog{
		Catalog:      Catalog{InfoHash: meta.HashInfoBytes().HexString(), Name: strings.TrimSpace(info.BestName())},
		Files:        files,
		TotalBytes:   total,
		artworkPaths: make(map[string]string),
	}
	covers := artworkByDirectory(files)
	for _, file := range files {
		if file.Kind != FileAudio {
			continue
		}
		ext := strings.ToLower(path.Ext(file.Path))
		track := makeTrack(result.InfoHash, strings.Split(file.Path, "/"), file.Size, ext, file.ContentType)
		if cover, ok := covers[path.Dir(file.Path)]; ok {
			id := domain.StableID("torrentart", result.InfoHash, cover.path)
			track.Track.CoverArtID = id
			result.artworkPaths[id] = cover.path
		}
		result.Tracks = append(result.Tracks, track)
	}
	return result, nil
}

// Validate the entire file list before registration or playback can move any
// legacy cache files. The root is also the filename in single-file torrents.
func parseFiles(info metainfo.Info) ([]ParsedFile, int64, error) {
	root := strings.TrimSpace(info.BestName())
	if !validPathComponent(root) {
		return nil, 0, fmt.Errorf("%w: invalid torrent name %q", ports.ErrUnsafeMetadataPath, root)
	}
	if info.HasV2() && info.PieceLength <= 0 {
		return nil, 0, fmt.Errorf("invalid torrent piece length %d", info.PieceLength)
	}
	var files []ParsedFile
	var total int64
	for file := range info.UpvertedFilesIter() {
		if file.Length < 0 || file.Length > math.MaxInt64-total {
			return nil, 0, fmt.Errorf("invalid or overflowing torrent file length %d", file.Length)
		}
		components := file.BestPath()
		parts := make([]string, 1, len(components)+1)
		parts[0] = root
		for _, part := range components {
			part = strings.TrimSpace(part)
			if !validPathComponent(part) {
				return nil, 0, fmt.Errorf("%w: invalid component %q", ports.ErrUnsafeMetadataPath, part)
			}
			parts = append(parts, part)
		}
		item := ParsedFile{Path: strings.Join(parts, "/"), Size: file.Length, Kind: FileOther}
		ext := strings.ToLower(path.Ext(item.Path))
		if format, ok := audioformat.ByExtension(ext); ok {
			item.Kind, item.ContentType = FileAudio, format.ContentType
		} else if mime, ok := imageContentTypes[ext]; ok {
			item.Kind, item.ContentType = FileArtwork, mime
		}
		files = append(files, item)
		total += file.Length
	}
	return files, total, nil
}

func validPathComponent(part string) bool {
	return part != "" && part != "." && part != ".." && !strings.ContainsAny(part, "/\\\x00")
}

type coverChoice struct {
	path  string
	score int
}

// Score each image once per ancestor directory, so large discographies do
// not require comparing every track against every image.
func artworkByDirectory(files []ParsedFile) map[string]coverChoice {
	covers := make(map[string]coverChoice)
	for _, file := range files {
		if file.Kind != FileArtwork {
			continue
		}
		score := torrentArtworkPriority(path.Base(file.Path))
		for dir := path.Dir(file.Path); dir != "."; dir = path.Dir(dir) {
			best, found := covers[dir]
			if !found || score < best.score || (score == best.score && file.Path < best.path) {
				covers[dir] = coverChoice{path: file.Path, score: score}
			}
			score += 10
		}
	}
	return covers
}

func torrentArtworkPriority(name string) int {
	stem := strings.ToLower(strings.TrimSuffix(name, path.Ext(name)))
	switch stem {
	case "cover", "folder", "front", "albumart":
		return 0
	}
	for _, prefix := range []string{"cover", "folder", "front", "albumart"} {
		if strings.HasPrefix(stem, prefix) {
			return 1
		}
	}
	for _, prefix := range []string{"scan", "img", "image", "artwork", "booklet"} {
		if strings.HasPrefix(stem, prefix) {
			return 30
		}
	}
	for _, prefix := range []string{"cd", "disc", "disk"} {
		if strings.HasPrefix(stem, prefix) {
			return 40
		}
	}
	if strings.HasPrefix(stem, "back") || strings.HasPrefix(stem, "rear") {
		return 80
	}
	return 50
}
