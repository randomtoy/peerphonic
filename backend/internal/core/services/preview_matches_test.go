package services

import (
	"context"
	"errors"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type previewAlbums func(context.Context, string) ([]domain.Track, error)

func (f previewAlbums) TracksByAlbum(ctx context.Context, id string) ([]domain.Track, error) {
	return f(ctx, id)
}

func TestPreviewMatchesCurrentTagsWithoutMerging(t *testing.T) {
	album := ports.PreviewAlbum{Artist: "Группа", Title: "Два слова", Discs: []ports.PreviewDisc{
		{Number: 1, Tracks: []ports.PreviewTrack{
			{Title: "Песня", Number: 1, Format: "mp3"},
			{Title: "Песня", Number: 1, Format: "flac"},
			{Title: "Песня", Number: 2},
			{Title: "Старое название", Number: 3},
			{Title: "Другая", Number: 4},
		}},
		{Number: 2, Tracks: []ports.PreviewTrack{{Title: "Песня", Number: 1}}},
	}}
	preview := ports.TorrentPreview{Albums: []ports.PreviewAlbum{
		album, {Artist: " Unknown ARTIST ", Title: album.Title}, {Artist: album.Artist, Title: "Unknown Album"},
	}}
	calls := 0
	catalog := previewAlbums(func(ctx context.Context, id string) ([]domain.Track, error) {
		calls++
		if id != domain.CanonicalAlbumID(album.Artist, album.Title) {
			t.Fatal("looked up an incomplete album")
		}
		return []domain.Track{
			{ID: "legacy", Artist: "ГРУППА", Album: "Два  слова", Title: "01. песня", DiscNumber: 1},
			{ID: domain.CanonicalTrackID(domain.Track{Artist: album.Artist, Album: album.Title, Title: "Старое название", DiscNumber: 1, TrackNumber: 3}),
				Artist: album.Artist, Album: album.Title, Title: "Новое название", DiscNumber: 1, TrackNumber: 3},
			{Artist: "Другой", AlbumArtist: album.Artist, Album: album.Title, Title: "Другая", DiscNumber: 1, TrackNumber: 4},
		}, nil
	})
	markPreviewMatches(t.Context(), catalog, &preview)
	if calls != 1 || preview.PossibleMatches != 2 || preview.MatchesUnavailable || len(album.Discs[0].Tracks) != 5 {
		t.Fatalf("unexpected matches: %+v, calls %d", preview, calls)
	}
	for _, disc := range album.Discs {
		for i, track := range disc.Tracks {
			if track.PossibleMatch != (disc.Number == 1 && i < 2) {
				t.Fatalf("wrong match for disc %d, %+v", disc.Number, track)
			}
		}
	}
}

func TestPreviewComparisonFailureLeavesContentsWithoutPartialHints(t *testing.T) {
	preview := ports.TorrentPreview{Albums: []ports.PreviewAlbum{
		{Artist: "Artist", Title: "First", Discs: []ports.PreviewDisc{{Tracks: []ports.PreviewTrack{{Title: "Song"}}}}},
		{Artist: "Artist", Title: "Second"},
	}}
	catalog := previewAlbums(func(ctx context.Context, id string) ([]domain.Track, error) {
		if id == domain.CanonicalAlbumID("Artist", "First") {
			return []domain.Track{{Artist: "Artist", Album: "First", Title: "Song"}}, nil
		}
		return nil, errors.New("private database error")
	})
	markPreviewMatches(t.Context(), catalog, &preview)
	if !preview.MatchesUnavailable || preview.PossibleMatches != 0 || preview.Albums[0].Discs[0].Tracks[0].PossibleMatch {
		t.Fatalf("partial results: %+v", preview)
	}
}
