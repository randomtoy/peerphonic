package torrent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	torrentclient "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// FetchMagnetMetadata resolves a magnet into a portable .torrent payload. It
// requests only the metadata; media files remain unselected until playback.
func (p *Provider) FetchMagnetMetadata(ctx context.Context, uri string) ([]byte, error) {
	magnet, err := metainfo.ParseMagnetUri(strings.TrimSpace(uri))
	if err != nil {
		return nil, fmt.Errorf("parse magnet URI: %w", err)
	}
	infoHash := magnet.InfoHash.HexString()
	metadataPath := filepath.Join(p.metadataRoot, infoHash+".torrent")
	if contents, err := os.ReadFile(metadataPath); err == nil {
		return contents, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read existing torrent metadata: %w", err)
	}

	p.operation.RLock()
	defer p.operation.RUnlock()
	client, err := p.ensureClient()
	if err != nil {
		return nil, err
	}
	torrent, err := client.AddMagnet(uri)
	if err != nil {
		return nil, fmt.Errorf("add magnet: %w", err)
	}
	defer torrent.Drop()
	return waitMagnetMetadata(ctx, torrent, magnet.InfoHash)
}

func waitMagnetMetadata(ctx context.Context, torrent *torrentclient.Torrent, expected metainfo.Hash) ([]byte, error) {
	select {
	case <-torrent.GotInfo():
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	metadata := torrent.Metainfo()
	// The client synthesizes a new timestamp on every read. Omit it so
	// repeated retrieval of the same peer metadata yields stable bytes.
	metadata.CreationDate = 0
	if metadata.HashInfoBytes() != expected {
		return nil, ports.ErrMetadataMismatch
	}
	var contents bytes.Buffer
	if err := metadata.Write(&contents); err != nil {
		return nil, fmt.Errorf("encode fetched torrent metadata: %w", err)
	}
	return contents.Bytes(), nil
}
