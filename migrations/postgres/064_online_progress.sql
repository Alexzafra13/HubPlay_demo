-- +goose Up
-- Por donde va cada usuario en lo que ve online. Ver el gemelo de SQLite.
CREATE TABLE online_progress (
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type          TEXT NOT NULL,
    title_id      TEXT NOT NULL,
    episode_id    TEXT NOT NULL DEFAULT '',
    episode_label TEXT NOT NULL DEFAULT '',
    title         TEXT NOT NULL DEFAULT '',
    poster_url    TEXT NOT NULL DEFAULT '',
    backdrop_url  TEXT NOT NULL DEFAULT '',
    position_s    DOUBLE PRECISION NOT NULL DEFAULT 0,
    duration_s    DOUBLE PRECISION NOT NULL DEFAULT 0,
    binge_group   TEXT NOT NULL DEFAULT '',
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, type, title_id)
);
CREATE INDEX idx_online_progress_user_updated ON online_progress (user_id, updated_at);
