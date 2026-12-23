-- +goose Up
-- Cabeceras que pide cada canal (las trae la lista) y User-Agent propio de
-- la biblioteca para los que no traen ninguno.
ALTER TABLE channels ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';
ALTER TABLE channels ADD COLUMN referrer TEXT NOT NULL DEFAULT '';
ALTER TABLE libraries ADD COLUMN source_user_agent TEXT NOT NULL DEFAULT '';

-- Listas M3U subidas como archivo (source_type = m3u_file), en gzip. En la BD
-- entran en la copia de seguridad y se borran con la biblioteca.
CREATE TABLE library_playlists (
    library_id  TEXT PRIMARY KEY REFERENCES libraries(id) ON DELETE CASCADE,
    content     BYTEA NOT NULL,
    uploaded_at TIMESTAMPTZ NOT NULL
);
