-- +goose Up
-- Fuentes de streaming (add-ons Stremio) que el admin pega desde
-- Ajustes. Solo la URL del manifest y el nombre que dio al validarlo;
-- el manifest en si se cachea en memoria. Se consultan en el orden en
-- que se anadieron (la primera que responde gana).
CREATE TABLE stream_addons (
    manifest_url TEXT PRIMARY KEY,
    name         TEXT NOT NULL DEFAULT '',
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
