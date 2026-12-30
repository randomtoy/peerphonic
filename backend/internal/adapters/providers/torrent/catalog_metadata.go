package torrent

import (
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/randomtoy/peerphonic/backend/internal/audioformat"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

func makeTrack(infoHash string, parts []string, size int64, extension, contentType string) domain.TrackSource {
	fileName := parts[len(parts)-1]
	title, trackNumber := titleAndNumber(strings.TrimSuffix(fileName, path.Ext(fileName)))
	if len(parts) == 1 {
		if _, candidate, ok := strings.Cut(title, " - "); ok && strings.TrimSpace(candidate) != "" {
			title = strings.TrimSpace(candidate)
		}
	}
	artist, album, discNumber := provisionalArtistAlbum(parts)
	artistID := domain.CanonicalArtistID(artist)
	albumID := domain.CanonicalAlbumID(artist, album)
	logicalPath := strings.Join(parts, "/")
	track := domain.Track{
		Title:  title,
		Artist: artist, ArtistID: artistID, Album: album, AlbumID: albumID,
		AlbumArtist: artist, AlbumArtistID: artistID, TrackNumber: trackNumber,
		DiscNumber: discNumber, Year: leadingYear(album), Size: size,
		Suffix: strings.TrimPrefix(extension, "."), ContentType: contentType,
	}
	track.ID = domain.CanonicalTrackID(track)
	source := domain.TrackSource{
		Track: track,
		Ref:   domain.SourceRef{Provider: Name, Key: infoHash + "/" + logicalPath},
	}
	if len(parts) == 3 && discNumber > 0 {
		// Earlier versions treated each disc directory as a separate album.
		legacy := track
		legacy.Artist, legacy.Album, legacy.DiscNumber = directoryArtistAlbum(parts)
		legacy.AlbumArtist = legacy.Artist
		source.PreviousTrackID = domain.CanonicalTrackID(legacy)
	}
	return source
}

func logicalTrackID(infoHash, logicalPath string, size int64) string {
	extension := strings.ToLower(path.Ext(logicalPath))
	format, _ := audioformat.ByExtension(extension)
	return makeTrack(infoHash, strings.Split(logicalPath, "/"), size, extension, format.ContentType).Track.ID
}

func provisionalArtistAlbum(parts []string) (artist, album string, discNumber int) {
	if len(parts) == 3 {
		if number, ok := discDirectoryNumber(parts[1]); ok {
			artist, album, _ = directoryArtistAlbum([]string{parts[0], parts[2]})
			return artist, album, number
		}
	}
	return directoryArtistAlbum(parts)
}

func directoryArtistAlbum(parts []string) (artist, album string, discNumber int) {
	root := parts[0]
	if len(parts) == 1 {
		root = strings.TrimSuffix(root, path.Ext(root))
	}
	rootArtist, rootAlbum, rootSplit := strings.Cut(root, " - ")
	directories := parts[:len(parts)-1]
	if len(parts) == 1 && rootSplit {
		artist, album = strings.TrimSpace(rootArtist), "Unknown Album"
	} else if len(directories) <= 1 && rootSplit {
		artist, album = strings.TrimSpace(rootArtist), strings.TrimSpace(rootAlbum)
	} else if len(directories) <= 1 {
		artist, album = "Unknown Artist", root
	} else {
		albumIndex := len(directories) - 1
		if number, ok := discDirectoryNumber(directories[albumIndex]); ok && albumIndex > 1 {
			discNumber = number
			albumIndex--
		}
		album = directories[albumIndex]
		artistIndex := albumIndex - 1
		for index := 1; index < albumIndex; index++ {
			if collectionDirectory(directories[index]) {
				artistIndex = index - 1
				break
			}
		}
		if artistIndex >= 0 {
			artist = directories[artistIndex]
		}
		if artistIndex == 0 && rootSplit {
			artist = strings.TrimSpace(rootArtist)
		}
	}
	if artist == "" {
		artist = "Unknown Artist"
	}
	artist = normalizedArtistDirectory(artist)
	if album == "" {
		album = root
	}
	return artist, album, discNumber
}

func normalizedArtistDirectory(value string) string {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	for _, prefix := range []string{"группа ", "группа: "} {
		if strings.HasPrefix(lower, prefix) {
			name := strings.TrimSpace(value[len(prefix):])
			if name != "" {
				return name
			}
		}
	}
	return value
}

func collectionDirectory(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimLeftFunc(value, func(character rune) bool {
		return unicode.IsDigit(character) || unicode.IsSpace(character) ||
			character == '.' || character == '-' || character == '_'
	})
	for _, marker := range []string{
		"альбом", "сингл", "сборник", "компиляц", "юбилей", "неофициаль",
		"релиз", "albums", "singles", "compilation", "collection", "bootleg", "releases",
	} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func discDirectoryNumber(value string) (int, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, prefix := range []string{"cd", "disc", "disk", "диск"} {
		if !strings.HasPrefix(value, prefix) {
			continue
		}
		remainder := strings.TrimLeftFunc(strings.TrimPrefix(value, prefix), func(character rune) bool {
			return unicode.IsSpace(character) || character == '.' || character == '-' ||
				character == '_' || character == '№'
		})
		end := 0
		for end < len(remainder) && remainder[end] >= '0' && remainder[end] <= '9' {
			end++
		}
		if end == 0 {
			return 0, false
		}
		number, err := strconv.Atoi(remainder[:end])
		return number, err == nil && number > 0
	}
	return 0, false
}

func leadingYear(value string) int {
	value = strings.TrimLeft(value, " ([{")
	if len(value) < 4 {
		return 0
	}
	year, err := strconv.Atoi(value[:4])
	if err != nil || year < 1900 || year > 2100 {
		return 0
	}
	return year
}

func titleAndNumber(value string) (string, int) {
	value = strings.TrimSpace(value)
	index := 0
	for index < len(value) && index < 3 && value[index] >= '0' && value[index] <= '9' {
		index++
	}
	if index == 0 || index == len(value) || !isTrackSeparator(rune(value[index])) {
		return value, 0
	}
	number, err := strconv.Atoi(value[:index])
	if err != nil {
		return value, 0
	}
	title := strings.TrimLeftFunc(value[index:], isTrackSeparator)
	if title == "" {
		return value, 0
	}
	return title, number
}

func isTrackSeparator(value rune) bool {
	return unicode.IsSpace(value) || value == '.' || value == '-' || value == '_'
}
