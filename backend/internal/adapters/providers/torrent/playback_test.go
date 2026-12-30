package torrent

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	torrentclient "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/randomtoy/peerphonic/backend/internal/adapters/storage/sqlite"
	"github.com/randomtoy/peerphonic/backend/internal/api/opensubsonic"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
)

func TestOpenSubsonicSeekFromLocalPeer(t *testing.T) {
	// Align every file to a piece boundary so bytes from either neighbour
	// can only arrive if the client actually requested that file.
	const piece = 16 << 10
	cfg := torrentclient.TestingConfig(t)
	cfg.Seed = true
	cfg.MaxAllocPeerRequestDataPerConn = 4 * piece
	root := filepath.Join(cfg.DataDir, "Artist - Album")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	var selected []byte
	for n := 1; n <= 3; n++ {
		data := make([]byte, 4*piece)
		for i := range data {
			data[i] = byte(n*10 + i/piece)
		}
		if n == 2 {
			selected = data
		}
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%02d Track.mp3", n)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	info := metainfo.Info{PieceLength: piece}
	if err := info.BuildFromFilePath(root); err != nil {
		t.Fatal(err)
	}
	data := torrentBytes(t, info)
	meta, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	peer, err := torrentclient.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if _, err := peer.AddTorrent(meta); err != nil {
		t.Fatal(err)
	}

	p, err := NewStreaming(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	local := torrentclient.TestingConfig(t)
	local.DefaultStorage = storage.NewFileByInfoHash(p.dataRoot)
	p.client, err = torrentclient.NewClient(local)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := p.ReadCatalog(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.metadataRoot, catalog.InfoHash+".torrent"), data, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveTrackSources(t.Context(), catalog.Tracks); err != nil {
		t.Fatal(err)
	}
	handler := opensubsonic.NewHandler(db, services.NewStreamingService(db, p), nil, "listener", "test")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Connect the isolated clients without a tracker or public DHT.
	handle, err := p.client.AddTorrent(meta)
	if err != nil {
		t.Fatal(err)
	}
	handle.AddClientPeer(peer)
	for _, start := range []int{0, 3*piece + 7, piece - 10} {
		end := start + 63
		req := httptest.NewRequestWithContext(ctx, "GET", "/rest/stream.view?u=listener&p=test&id="+catalog.Tracks[1].Track.ID, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		want := fmt.Sprintf("bytes %d-%d/%d", start, end, len(selected))
		if resp.Code != http.StatusPartialContent || resp.Header().Get("Content-Range") != want ||
			!bytes.Equal(resp.Body.Bytes(), selected[start:end+1]) {
			t.Fatalf("seek %s: got %d %q, %d bytes", want, resp.Code, resp.Header().Get("Content-Range"), resp.Body.Len())
		}
	}
	for i, file := range handle.Files() {
		if i != 1 && (file.Priority() != torrentclient.PiecePriorityNone || file.BytesCompleted() != 0) {
			t.Errorf("neighbour %d selected or downloaded", i)
		}
	}
}
