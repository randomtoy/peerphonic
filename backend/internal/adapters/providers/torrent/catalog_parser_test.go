package torrent

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

func discographyMetadata(t *testing.T) []byte {
	t.Helper()
	return torrentBytes(t, metainfo.Info{
		Name: "Группа Пример", PieceLength: 16 * 1024, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{
			{Length: 300, Path: []string{"Альбомы", "2001 Первый", "CD 1", "01 Начало.FLAC"}},
			{Length: 40, Path: []string{"Альбомы", "2001 Первый", "CD 1", "cover.jpg"}},
			{Length: 200, Path: []string{"Альбомы", "2001 Первый", "CD 2", "01 Начало.mp3"}},
			{Length: 25, Path: []string{"notes.txt"}},
			{Length: 500, Path: []string{"Альбомы", "2003 Второй", "02 Финал.ogg"}},
		},
	})
}

func TestReadCatalogPreservesDiscographyIdentities(t *testing.T) {
	t.Parallel()
	catalog, err := New().ReadCatalog(bytes.NewReader(discographyMetadata(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Track{
		{Artist: "Пример", Album: "2001 Первый", DiscNumber: 1, TrackNumber: 1, Title: "Начало"},
		{Artist: "Пример", Album: "2001 Первый", DiscNumber: 2, TrackNumber: 1, Title: "Начало"},
		{Artist: "Пример", Album: "2003 Второй", TrackNumber: 2, Title: "Финал"},
	}
	if len(catalog.Tracks) != len(want) {
		t.Fatalf("got %d tracks, want %d", len(catalog.Tracks), len(want))
	}
	for i, track := range want {
		got := catalog.Tracks[i].Track
		if got.ID != domain.CanonicalTrackID(track) || got.AlbumID != domain.CanonicalAlbumID(track.Artist, track.Album) {
			t.Errorf("track %d has unexpected identity: %+v", i, got)
		}
	}
	first := catalog.Tracks[0]
	if first.Ref.Key != catalog.InfoHash+"/Группа Пример/Альбомы/2001 Первый/CD 1/01 Начало.FLAC" {
		t.Errorf("unexpected source key %q", first.Ref.Key)
	}
	cover := domain.StableID("torrentart", catalog.InfoHash, "Группа Пример/Альбомы/2001 Первый/CD 1/cover.jpg")
	if first.Track.CoverArtID != cover || catalog.Tracks[1].Track.CoverArtID != "" || catalog.Tracks[2].Track.CoverArtID != "" {
		t.Errorf("expected artwork on the first disc only: %+v", catalog.Tracks)
	}
}

func TestParseCatalogMatchesRegisteredDiscography(t *testing.T) {
	t.Parallel()
	data := discographyMetadata(t)
	preview, err := ParseCatalog(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if preview.TotalBytes != 1065 || len(preview.Files) != 5 {
		t.Fatalf("got %d bytes in %d files, want 1065 in 5", preview.TotalBytes, len(preview.Files))
	}
	wantKinds := []FileKind{FileAudio, FileArtwork, FileAudio, FileOther, FileAudio}
	for i, kind := range wantKinds {
		if preview.Files[i].Kind != kind {
			t.Errorf("file %d = %+v, want %s", i, preview.Files[i], kind)
		}
	}
	if preview.Files[1].ContentType != "image/jpeg" || preview.Files[3].Path != "Группа Пример/notes.txt" ||
		preview.Files[3].Size != 25 || preview.Files[0].ContentType != "audio/flac" {
		t.Fatalf("unexpected preview files: %+v", preview.Files)
	}
	again, err := ParseCatalog(bytes.NewReader(data))
	if err != nil || !reflect.DeepEqual(again, preview) {
		t.Fatalf("repeated preview differs: %+v, err = %v", again, err)
	}
	registered, err := New().ReadCatalog(bytes.NewReader(data))
	if err != nil || !reflect.DeepEqual(registered, preview.Catalog) {
		t.Fatalf("registered catalog differs from preview: %+v, err = %v", registered, err)
	}
}

func TestParseCatalogIncludesNonAudioCollections(t *testing.T) {
	t.Parallel()
	data := torrentBytes(t, metainfo.Info{
		Name: "Booklet.pdf", Length: 100, PieceLength: 16384, Pieces: make([]byte, 20),
	})
	preview, err := ParseCatalog(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Tracks) != 0 || len(preview.Files) != 1 || preview.Files[0].Kind != FileOther || preview.TotalBytes != 100 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
}

func TestParseCatalogRejectsInvalidMetadata(t *testing.T) {
	t.Parallel()
	if _, err := ParseCatalog(bytes.NewReader([]byte("invalid"))); err == nil {
		t.Fatal("accepted malformed metainfo")
	}
	for name, info := range map[string]metainfo.Info{
		"parent root":       {Name: ".."},
		"absolute root":     {Name: "/Album"},
		"separator in root": {Name: "Artist\\Album"},
		"null in name":      {Name: "Song\x00.mp3"},
		"negative length":   {Name: "Song.mp3", Length: -1},
		"overflow": {Name: "Album", Files: []metainfo.FileInfo{
			{Path: []string{"Song.mp3"}, Length: math.MaxInt64},
			{Path: []string{"notes.txt"}, Length: 1},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			info.PieceLength = 16384
			info.Pieces = make([]byte, 20)
			if _, err := ParseCatalog(bytes.NewReader(torrentBytes(t, info))); err == nil {
				t.Fatal("accepted invalid metadata")
			}
		})
	}
}

func TestReadCatalogValidatesAllFilesBeforeMigratingCache(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	provider, err := NewStreaming(t.TempDir(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if err := os.Mkdir(filepath.Join(root, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, "Album", "Song.mp3")
	if err := os.WriteFile(legacy, []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := torrentBytes(t, metainfo.Info{
		Name: "Album", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{
			{Length: 5, Path: []string{"Song.mp3"}},
			{Length: 1, Path: []string{"..", "notes.txt"}},
		},
	})
	if _, err := provider.ReadCatalog(bytes.NewReader(data)); err == nil {
		t.Fatal("accepted unsafe trailing path")
	}
	if got, err := os.ReadFile(legacy); err != nil || string(got) != "audio" {
		t.Fatalf("legacy file changed after failed validation: %q, err = %v", got, err)
	}
}
