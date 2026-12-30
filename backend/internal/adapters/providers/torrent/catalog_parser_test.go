package torrent

import (
	"bytes"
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
