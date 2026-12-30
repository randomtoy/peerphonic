package sqlite

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

func (c *Catalog) DiscoverySettings(ctx context.Context) (ports.DiscoverySettingsRecord, error) {
	var record ports.DiscoverySettingsRecord
	var data string
	err := c.db.QueryRowContext(ctx, "SELECT version, settings FROM discovery_settings WHERE id = 1").Scan(&record.Version, &data)
	if err != nil {
		return record, fmt.Errorf("read discovery settings: %w", err)
	}
	if err := json.Unmarshal([]byte(data), &record); err != nil {
		return ports.DiscoverySettingsRecord{}, fmt.Errorf("decode discovery settings: %w", err)
	}
	return record, nil
}

func (c *Catalog) SaveDiscoverySettings(ctx context.Context, settings ports.DiscoverySettingsRecord) error {
	data, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("encode discovery settings: %w", err)
	}
	result, err := c.db.ExecContext(ctx, `UPDATE discovery_settings SET settings = ?, version = version + 1
		WHERE id = 1 AND version = ?`, string(data), settings.Version)
	if err != nil {
		return fmt.Errorf("save discovery settings: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check discovery settings version: %w", err)
	}
	if count == 0 {
		return ports.ErrDiscoverySettingsConflict
	}
	return nil
}
