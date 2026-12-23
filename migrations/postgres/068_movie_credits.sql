-- +goose Up
-- Donde empiezan los creditos finales de cada pelicula. Ver el gemelo de SQLite.
CREATE TABLE movie_credits (
    item_id     TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    file_size   BIGINT NOT NULL,
    start_ticks BIGINT NOT NULL DEFAULT 0
);
