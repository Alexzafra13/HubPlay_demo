-- +goose Up
-- Tiempo visto por persona, dia (UTC) y titulo, para el panel de
-- administracion. Se va sumando mientras se ve.
-- media_id: id en el catalogo (item), nombre del canal (channel: su id cambia
-- al refrescar la lista) o el del add-on o servidor amigo (online, peer).
CREATE TABLE watch_log (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day        TEXT NOT NULL,
    kind       TEXT NOT NULL,
    media_id   TEXT NOT NULL,
    title      TEXT NOT NULL DEFAULT '',
    poster_url TEXT NOT NULL DEFAULT '',
    seconds    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, day, kind, media_id)
);
CREATE INDEX idx_watch_log_day ON watch_log(day);

-- Lo que ya se sabia: la ultima vez de cada titulo. Terminar un video pone
-- la posicion a cero, asi que visto y sin posicion cuenta entero.
INSERT INTO watch_log (user_id, day, kind, media_id, seconds)
SELECT ud.user_id, TO_CHAR(ud.last_played_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), 'item', ud.item_id,
    COALESCE(CASE
        WHEN ud.position_ticks > i.duration_ticks
            OR (ud.completed AND ud.position_ticks = 0)
            THEN i.duration_ticks
        ELSE ud.position_ticks
    END, 0) / 10000000
FROM user_data ud
JOIN items i ON i.id = ud.item_id
WHERE ud.last_played_at IS NOT NULL;
