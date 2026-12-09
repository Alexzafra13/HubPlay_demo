-- +goose Up
--
-- 061_federation_progress_display.sql - datos para pintar un episodio de
-- un amigo en "Seguir viendo". Los episodios no estan en
-- federation_item_cache (solo guarda la raiz de cada biblioteca), asi
-- que el JOIN los perdia. El cliente los manda al guardar el progreso.
ALTER TABLE federation_progress ADD COLUMN library_id TEXT NOT NULL DEFAULT '';
ALTER TABLE federation_progress ADD COLUMN item_type TEXT NOT NULL DEFAULT '';
ALTER TABLE federation_progress ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE federation_progress ADD COLUMN series_id TEXT NOT NULL DEFAULT '';
ALTER TABLE federation_progress ADD COLUMN series_title TEXT NOT NULL DEFAULT '';
ALTER TABLE federation_progress ADD COLUMN season_number INTEGER;
ALTER TABLE federation_progress ADD COLUMN episode_number INTEGER;
