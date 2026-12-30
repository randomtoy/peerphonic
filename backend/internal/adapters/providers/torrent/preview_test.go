package torrent

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	torrentclient "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func TestPreviewTorrent(t *testing.T) {
	p := NewPreviewer(New())
	data := func(name string) []byte {
		return torrentBytes(t, metainfo.Info{Name: name, Length: 10, PieceLength: 16384, Pieces: make([]byte, 20)})
	}
	for _, tc := range []struct {
		data []byte
		want error
	}{
		{[]byte("bad"), ports.ErrInvalidMetadata},
		{data("../bad.mp3"), ports.ErrUnsafeMetadataPath},
		{data("cover.jpg"), ports.ErrNoAudioFiles},
		{make([]byte, ports.MaxTorrentMetadataBytes+1), ports.ErrMetadataTooLarge},
	} {
		if _, err := p.PreviewTorrent(tc.data); !errors.Is(err, tc.want) {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
	}
	got, err := p.PreviewTorrent(data("chapter.m4a"))
	if err != nil || got.Tracks != 1 || got.Files != 1 || got.TotalBytes != 10 {
		t.Fatalf("preview = %+v, %v", got, err)
	}
}

func TestPreviewChecksPersistedMetadata(t *testing.T) {
	root := t.TempDir()
	provider, err := NewStreaming(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	p := NewPreviewer(provider)
	info := metainfo.Info{Name: "song.flac", Length: 10, PieceLength: 16384, Pieces: make([]byte, 20)}
	data := torrentBytes(t, info)
	meta, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	uri := meta.Magnet(nil, &info).String()
	path := filepath.Join(root, meta.HashInfoBytes().HexString()+".torrent")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := p.FetchMagnetMetadata(t.Context(), uri); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("cached metadata: %v", err)
	}
	info.Name = "other.flac"
	if err := os.WriteFile(path, torrentBytes(t, info), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.FetchMagnetMetadata(t.Context(), uri); !errors.Is(err, ports.ErrMetadataMismatch) {
		t.Fatalf("wrong cached hash: %v", err)
	}
	if _, err := p.FetchMagnetMetadata(t.Context(), "magnet:?xt=urn:btih:0000000000000000000000000000000000000000"); !errors.Is(err, ports.ErrInvalidMetadata) {
		t.Fatalf("empty hash: %v", err)
	}
}

// Use a real, isolated metadata exchange on loopback, without public DHT.
func startPreview(t *testing.T, ctx context.Context, p *Previewer, hash metainfo.Hash) (*torrentclient.Torrent, <-chan error) {
	t.Helper()
	dir := t.TempDir()
	started := make(chan *torrentclient.Client, 1)
	p.newClient = func(config *torrentclient.ClientConfig) (*torrentclient.Client, error) {
		config.NoDHT = true
		config.ListenHost = torrentclient.LoopbackListenHost
		config.DataDir = dir
		client, err := torrentclient.NewClient(config)
		if err == nil {
			started <- client
		}
		return client, err
	}
	t.Cleanup(func() {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("preview wrote to disk: %v, %v", entries, err)
		}
	})
	done := make(chan error, 1)
	go func() {
		data, err := p.FetchMagnetMetadata(ctx, "magnet:?xt=urn:btih:"+hash.HexString())
		if err == nil {
			_, err = p.PreviewTorrent(data)
		}
		done <- err
	}()
	var client *torrentclient.Client
	select {
	case client = <-started:
	case err := <-done:
		t.Fatalf("preview exited before creating client: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		if handle, ok := client.Torrent(hash); ok {
			return handle, done
		}
		select {
		case err := <-done:
			t.Fatalf("preview exited before adding magnet: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
}

func TestPreviewExchangesOnlyMetadata(t *testing.T) {
	cfg := torrentclient.TestingConfig(t)
	cfg.Seed = true
	peer, err := torrentclient.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	path := filepath.Join(cfg.DataDir, "sample.flac")
	if err := os.WriteFile(path, []byte("synthetic fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{PieceLength: 16384}
	if err := info.BuildFromFilePath(path); err != nil {
		t.Fatal(err)
	}
	meta, err := metainfo.Load(bytes.NewReader(torrentBytes(t, info)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peer.AddTorrent(meta); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	provider, err := NewStreaming(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	handle, done := startPreview(t, ctx, NewPreviewer(provider), meta.HashInfoBytes())
	handle.AddClientPeer(peer)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	stats := handle.Stats()
	if stats.BytesReadData.Int64() != 0 || stats.BytesWrittenData.Int64() != 0 {
		t.Fatal("preview exchanged media")
	}
}

func TestPreviewDiscographyContents(t *testing.T) {
	got, err := NewPreviewer(New()).PreviewTorrent(discographyMetadata(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracks != 3 || got.Files != 5 || got.TotalBytes != 1065 || len(got.Albums) != 2 || len(got.SkippedFiles) != 2 {
		t.Fatalf("unexpected discography: %+v", got)
	}
	first, second := got.Albums[0], got.Albums[1]
	if first.Artist != "Пример" || first.Title != "2001 Первый" || first.SizeBytes != 500 || len(first.Discs) != 2 ||
		second.Title != "2003 Второй" || second.SizeBytes != 500 || len(second.Discs) != 1 || second.Discs[0].Number != 0 {
		t.Fatalf("wrong albums: %+v", got.Albums)
	}
	if first.Discs[0].Number != 1 || first.Discs[0].SizeBytes != 300 || first.Discs[1].Number != 2 || first.Discs[1].SizeBytes != 200 ||
		first.Discs[0].Tracks[0] != (ports.PreviewTrack{Number: 1, Title: "Начало", Format: "flac", SizeBytes: 300}) {
		t.Fatalf("wrong discs: %+v", first.Discs)
	}
	if got.SkippedFiles[0] != (ports.PreviewFile{Path: "Альбомы/2001 Первый/CD 1/cover.jpg", SizeBytes: 40, Reason: "artwork"}) ||
		got.SkippedFiles[1] != (ports.PreviewFile{Path: "notes.txt", SizeBytes: 25, Reason: "unsupported"}) {
		t.Fatalf("wrong non-audio files: %+v", got.SkippedFiles)
	}
}

func TestPreviewOrdersDiscsAndKeepsAlternateFiles(t *testing.T) {
	data := torrentBytes(t, metainfo.Info{
		Name: "Artist - Album", PieceLength: 16384, Pieces: make([]byte, 20),
		Files: []metainfo.FileInfo{
			{Length: 1, Path: []string{"CD 2", "02 More.mp3"}},
			{Length: 2, Path: []string{"CD 1", "10 Last.mp3"}},
			{Length: 3, Path: []string{"CD 1", "01 Same.flac"}},
			{Length: 4, Path: []string{"CD 1", "01 Same.mp3"}},
		},
	})
	got, err := NewPreviewer(New()).PreviewTorrent(data)
	if err != nil || len(got.Albums) != 1 || got.Albums[0].Title != "Album" || len(got.Albums[0].Discs) != 2 {
		t.Fatalf("unexpected preview: %+v %v", got, err)
	}
	discs := got.Albums[0].Discs
	tracks := discs[0].Tracks
	if discs[0].Number != 1 || discs[1].Number != 2 || len(tracks) != 3 ||
		tracks[0].Format != "flac" || tracks[1].Format != "mp3" || tracks[2].Number != 10 {
		t.Fatalf("wrong ordering or duplicate lost: %+v", discs)
	}
}
