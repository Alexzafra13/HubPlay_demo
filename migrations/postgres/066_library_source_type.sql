-- +goose Up
-- Tipo de fuente de una lista IPTV: m3u (usa m3u_url), xtream (source_url es
-- el servidor, con usuario y clave) o hdhomerun (source_url es el
-- sintonizador). xtream_format: api o m3u_plus.
ALTER TABLE libraries ADD COLUMN source_type TEXT NOT NULL DEFAULT 'm3u';
ALTER TABLE libraries ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
ALTER TABLE libraries ADD COLUMN source_username TEXT NOT NULL DEFAULT '';
ALTER TABLE libraries ADD COLUMN source_password TEXT NOT NULL DEFAULT '';
ALTER TABLE libraries ADD COLUMN xtream_format TEXT NOT NULL DEFAULT '';
