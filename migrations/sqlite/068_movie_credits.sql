-- +goose Up
-- Donde empiezan los creditos finales de cada pelicula: HubPlay TV corta ahi.
-- start_ticks 0 = mirada y sin encontrarlos. file_size: si el fichero cambia
-- se vuelve a mirar.
CREATE TABLE movie_credits (
    item_id     TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    file_size   INTEGER NOT NULL,
    start_ticks INTEGER NOT NULL DEFAULT 0
);
