-- +goose Up
-- HubPlay TV: canales hechos con la biblioteca. Ver el gemelo de SQLite.
CREATE TABLE hubtv_channels (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    number       INTEGER NOT NULL DEFAULT 0,
    color        TEXT NOT NULL DEFAULT '',
    template     TEXT NOT NULL,
    content_json TEXT NOT NULL DEFAULT '{}',
    options_json TEXT NOT NULL DEFAULT '{}',
    logo_path    TEXT NOT NULL DEFAULT '',
    enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE hubtv_days (
    channel_id TEXT NOT NULL REFERENCES hubtv_channels(id) ON DELETE CASCADE,
    day        TEXT NOT NULL,
    plan_json  TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (channel_id, day)
);
