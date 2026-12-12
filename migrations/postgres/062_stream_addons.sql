-- +goose Up
-- Fuentes de streaming (add-ons Stremio). Ver el gemelo de SQLite.
CREATE TABLE stream_addons (
    manifest_url TEXT PRIMARY KEY,
    name         TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
