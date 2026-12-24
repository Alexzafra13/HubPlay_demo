-- +goose Up
-- xtream_vod = 1: de la cuenta Xtream salen tambien las peliculas y series.
ALTER TABLE libraries ADD COLUMN xtream_vod INTEGER NOT NULL DEFAULT 1;
