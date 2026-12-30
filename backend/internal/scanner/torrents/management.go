package torrents

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	torrentprovider "github.com/randomtoy/peerphonic/backend/internal/adapters/providers/torrent"
	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type SourceManager struct {
	provider *torrentprovider.Provider
	imports  *Importer
}

func NewSourceManager(provider *torrentprovider.Provider, imports *Importer) *SourceManager {
	return &SourceManager{provider: provider, imports: imports}
}

func (m *SourceManager) ManagedSources(ctx context.Context) ([]domain.ManagedSource, error) {
	return m.provider.ManagedSources(ctx)
}

func (m *SourceManager) PauseSource(ctx context.Context, id string) error {
	return m.provider.PauseSource(ctx, id)
}

func (m *SourceManager) ResumeSource(ctx context.Context, id string) error {
	return m.provider.ResumeSource(ctx, id)
}

func (m *SourceManager) PinSource(ctx context.Context, id string, pinned bool) error {
	return m.provider.PinSource(ctx, id, pinned)
}

func (m *SourceManager) RemoveSource(ctx context.Context, id string, deleteData bool) error {
	if err := m.remove(ctx, id, deleteData); err != nil {
		return err
	}
	if _, err := m.imports.scans.ScanNow(ctx); err != nil {
		return fmt.Errorf("synchronize catalog after source removal: %w", err)
	}
	return nil
}

// Serialize removal with import admission so a pending job cannot recreate
// a removed source or leave an obsolete receipt after a restart.
func (m *SourceManager) remove(ctx context.Context, id string, deleteData bool) error {
	m.imports.mu.Lock()
	defer m.imports.mu.Unlock()
	switch m.imports.jobs[id].Import.State {
	case domain.SourceImportStateFetching, domain.SourceImportStateScanning:
		return ports.ErrSourceBusy
	}
	if err := m.provider.RemoveSource(ctx, id, deleteData); err != nil {
		return err
	}
	delete(m.imports.jobs, id)
	if err := os.Remove(filepath.Join(m.imports.root, "imports", id+".json")); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove torrent import job: %w", err)
	}
	return nil
}
