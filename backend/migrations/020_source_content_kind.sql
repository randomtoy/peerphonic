ALTER TABLE track_sources ADD COLUMN content_kind TEXT NOT NULL DEFAULT 'unknown'
    CHECK (content_kind IN ('unknown', 'music', 'audiobook'));
