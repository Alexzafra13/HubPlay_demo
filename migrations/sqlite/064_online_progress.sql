-- +goose Up
-- Por donde va cada usuario en lo que ve online (add-ons): una fila por
-- pelicula o serie; en una serie, el episodio que toca. title, poster y
-- backdrop son los que se vieron en la ficha (las imagenes quedan en la
-- cache de disco), para pintar "Seguir viendo" sin pedir la ficha otra
-- vez. binge_group: la release, para seguir con la misma en el siguiente.
CREATE TABLE online_progress (
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type          TEXT NOT NULL,
    title_id      TEXT NOT NULL,
    episode_id    TEXT NOT NULL DEFAULT '',
    episode_label TEXT NOT NULL DEFAULT '',
    title         TEXT NOT NULL DEFAULT '',
    poster_url    TEXT NOT NULL DEFAULT '',
    backdrop_url  TEXT NOT NULL DEFAULT '',
    position_s    REAL NOT NULL DEFAULT 0,
    duration_s    REAL NOT NULL DEFAULT 0,
    binge_group   TEXT NOT NULL DEFAULT '',
    updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, type, title_id)
);
CREATE INDEX idx_online_progress_user_updated ON online_progress (user_id, updated_at);
