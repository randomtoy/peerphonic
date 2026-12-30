package torrent

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	torrentclient "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/anacrolix/torrent/storage/disabled"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

// Previewer never registers a source or shares torrent handles with playback.
type Previewer struct {
	provider  *Provider
	newClient func(*torrentclient.ClientConfig) (*torrentclient.Client, error)
}

func NewPreviewer(p *Provider) *Previewer {
	return &Previewer{provider: p, newClient: torrentclient.NewClient}
}

func (*Previewer) PreviewTorrent(data []byte) (ports.TorrentPreview, error) {
	if len(data) > ports.MaxTorrentMetadataBytes {
		return ports.TorrentPreview{}, ports.ErrMetadataTooLarge
	}
	catalog, err := ParseCatalog(bytes.NewReader(data))
	switch {
	case errors.Is(err, ports.ErrUnsafeMetadataPath):
		return ports.TorrentPreview{}, ports.ErrUnsafeMetadataPath
	case err != nil:
		return ports.TorrentPreview{}, ports.ErrInvalidMetadata
	case len(catalog.Tracks) == 0:
		return ports.TorrentPreview{}, ports.ErrNoAudioFiles
	}
	return ports.TorrentPreview{Tracks: len(catalog.Tracks), Files: len(catalog.Files), TotalBytes: catalog.TotalBytes}, nil
}

func (p *Previewer) FetchMagnetMetadata(ctx context.Context, uri string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	magnet, err := metainfo.ParseMagnetUri(uri)
	if err != nil || magnet.InfoHash.IsZero() {
		return nil, ports.ErrInvalidMetadata
	}
	hash := magnet.InfoHash
	file, err := os.Open(filepath.Join(p.provider.metadataRoot, hash.HexString()+".torrent"))
	if err == nil {
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, ports.MaxTorrentMetadataBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > ports.MaxTorrentMetadataBytes {
			return nil, ports.ErrMetadataTooLarge
		}
		meta, err := metainfo.Load(bytes.NewReader(data))
		if err != nil || len(meta.InfoBytes) == 0 {
			return nil, ports.ErrInvalidMetadata
		}
		if meta.HashInfoBytes() != hash {
			return nil, ports.ErrMetadataMismatch
		}
		return data, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	p.provider.optionsMu.RLock()
	options := p.provider.options
	p.provider.optionsMu.RUnlock()
	config := previewConfig(options)
	client, err := p.newClient(config)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	return fetchPreviewMetadata(ctx, client, hash)
}

func previewConfig(options StreamingOptions) *torrentclient.ClientConfig {
	config := torrentclient.NewDefaultClientConfig()
	config.ListenPort = 0
	config.NoDefaultPortForwarding = true
	config.NoUpload = true
	config.DisableTrackers = true
	config.DisableWebtorrent = true
	config.DisableWebseeds = true
	config.DefaultStorage = metadataStorage{}
	config.Slogger = slog.New(slog.NewTextHandler(io.Discard, nil))
	applyTransferLimits(config, options)
	return config
}

// Use only the selected hash for DHT discovery. A remote indexer must not
// direct the server to arbitrary trackers, web seeds, peers or metadata URLs.
func fetchPreviewMetadata(ctx context.Context, client *torrentclient.Client, hash metainfo.Hash) ([]byte, error) {
	handle, _, err := client.AddTorrentSpec(&torrentclient.TorrentSpec{
		AddTorrentOpts: torrentclient.AddTorrentOpts{
			InfoHash: hash, DisallowDataDownload: true, DisallowDataUpload: true, DisableInitialPieceCheck: true,
		},
	})
	if err != nil {
		return nil, err
	}
	return waitMagnetMetadata(ctx, handle, hash)
}

// Adapt disabled storage to the context-aware storage interface.
type metadataStorage struct{}

func (metadataStorage) OpenTorrent(_ context.Context, info *metainfo.Info, hash metainfo.Hash) (storage.TorrentImpl, error) {
	return disabled.Client{}.OpenTorrent(info, hash)
}
