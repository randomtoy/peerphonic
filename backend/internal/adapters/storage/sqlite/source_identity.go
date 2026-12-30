package sqlite

import (
	"context"
	"fmt"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

// Only move an old identity when the same source is still present and all
// its representations agree on a single replacement. Never reassign another
// provider's track merely because its provisional tags matched.
func reconcileSourceIdentities(ctx context.Context, tx *transaction, provider string, sources []domain.TrackSource) error {
	replacements := make(map[string]domain.Track)
	for _, source := range sources {
		old := source.PreviousTrackID
		if old == "" || old == source.Track.ID {
			continue
		}
		if prior, ok := replacements[old]; ok && prior.ID != source.Track.ID {
			replacements[old] = domain.Track{}
			continue
		}
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM track_sources
			WHERE track_id = ? AND provider = ? AND source_key = ?
			AND NOT EXISTS (SELECT 1 FROM track_sources WHERE track_id = ? AND provider <> ?))`,
			old, provider, source.Ref.Key, old, provider).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check previous source identity: %w", err)
		}
		if exists {
			replacements[old] = source.Track
		}
	}
	if len(replacements) == 0 {
		return nil
	}
	for _, source := range sources {
		delete(replacements, source.Track.ID)
	}
	for old, track := range replacements {
		if track.ID == "" {
			continue
		}
		if err := upsertMigrationTrack(ctx, tx, track); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO album_alias_tracks(provider, alias_id, track_id)
			SELECT ?, album_id, ? FROM tracks WHERE id = ? ON CONFLICT DO NOTHING`, provider, track.ID, old); err != nil {
			return fmt.Errorf("retain provisional album: %w", err)
		}
		if err := moveTrackReferences(ctx, tx, old, track.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO pinned_tracks(track_id, pinned_at)
			SELECT ?, pinned_at FROM pinned_tracks WHERE track_id = ? ON CONFLICT DO NOTHING`, track.ID, old); err != nil {
			return fmt.Errorf("retain track pin: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM pinned_tracks WHERE track_id = ?", old); err != nil {
			return fmt.Errorf("remove old pin: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_annotations(owner, media_type, media_id, starred_at, rating, play_count, last_played_at)
			SELECT owner, 'song', ?, starred_at, rating, play_count, last_played_at FROM media_annotations WHERE media_type = 'song' AND media_id = ?
			ON CONFLICT(owner, media_type, media_id) DO UPDATE SET
				play_count = media_annotations.play_count + excluded.play_count,
				rating = CASE WHEN media_annotations.rating = 0 THEN excluded.rating ELSE media_annotations.rating END,
				starred_at = CASE WHEN media_annotations.starred_at = '' THEN excluded.starred_at ELSE media_annotations.starred_at END,
				last_played_at = CASE WHEN media_annotations.last_played_at < excluded.last_played_at THEN excluded.last_played_at ELSE media_annotations.last_played_at END`, track.ID, old); err != nil {
			return fmt.Errorf("retain track annotations: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM media_annotations WHERE media_type = 'song' AND media_id = ?", old); err != nil {
			return fmt.Errorf("remove old annotations: %w", err)
		}
	}
	return nil
}
