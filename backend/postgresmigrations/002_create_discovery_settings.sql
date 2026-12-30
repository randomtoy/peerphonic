CREATE TABLE discovery_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    version BIGINT NOT NULL,
    settings TEXT NOT NULL
);

INSERT INTO discovery_settings (id, version, settings) VALUES (1, 0, '{"connections":[]}');
