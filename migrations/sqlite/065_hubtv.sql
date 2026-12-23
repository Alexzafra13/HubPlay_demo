-- +goose Up
-- HubPlay TV: canales hechos con la biblioteca. La configuracion (que
-- contenido entra y los ajustes) va en JSON: la lee solo el paquete hubtv.
CREATE TABLE hubtv_channels (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    number       INTEGER NOT NULL DEFAULT 0,
    color        TEXT NOT NULL DEFAULT '',
    template     TEXT NOT NULL,
    content_json TEXT NOT NULL DEFAULT '{}',
    options_json TEXT NOT NULL DEFAULT '{}',
    logo_path    TEXT NOT NULL DEFAULT '',
    enabled      BOOLEAN NOT NULL DEFAULT 1,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- La parrilla de cada dia, generada la primera vez que se pide (no hay
-- proceso de fondo). plan_json: franjas y el estado con el que acaba el
-- dia (capitulo de cada serie, peliculas emitidas).
CREATE TABLE hubtv_days (
    channel_id TEXT NOT NULL REFERENCES hubtv_channels(id) ON DELETE CASCADE,
    day        TEXT NOT NULL,
    plan_json  TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (channel_id, day)
);
