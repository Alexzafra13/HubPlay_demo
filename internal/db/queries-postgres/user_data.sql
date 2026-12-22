-- Per-user per-item interaction data (progress, favorites, play history).
--
-- Table schema: migrations/sqlite/001_initial_schema.sql (CREATE TABLE user_data).
-- PK: (user_id, item_id).

-- name: UpsertUserData :exec
INSERT INTO user_data (user_id, item_id, position_ticks, play_count, completed,
    is_favorite, liked, audio_stream_index, subtitle_stream_index, last_played_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    position_ticks = excluded.position_ticks,
    play_count = excluded.play_count,
    completed = excluded.completed,
    is_favorite = excluded.is_favorite,
    liked = excluded.liked,
    audio_stream_index = excluded.audio_stream_index,
    subtitle_stream_index = excluded.subtitle_stream_index,
    last_played_at = excluded.last_played_at,
    updated_at = excluded.updated_at;

-- name: GetUserData :one
SELECT user_id, item_id, position_ticks, play_count, completed,
       is_favorite, liked, audio_stream_index, subtitle_stream_index,
       last_played_at, updated_at
FROM user_data
WHERE user_id = $1 AND item_id = $2;

-- name: UpdateProgress :one
-- A partir del 90% cuenta como visto: lo normal es salir en los creditos,
-- y sin esto la serie desaparecia de Seguir viendo (mismo corte) y tampoco
-- salia en A continuacion.
INSERT INTO user_data (user_id, item_id, position_ticks, completed, last_played_at, updated_at)
VALUES (@user_id, @item_id, @position_ticks, @completed::boolean OR EXISTS (
    SELECT 1 FROM items i
    WHERE i.id = @item_id AND i.duration_ticks > 0
      AND i.duration_ticks * 9 / 10 <= @position_ticks
), @last_played_at, @updated_at)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    position_ticks = excluded.position_ticks,
    completed = excluded.completed,
    last_played_at = excluded.last_played_at,
    updated_at = excluded.updated_at
RETURNING completed;

-- name: MarkPlayed :exec
INSERT INTO user_data (user_id, item_id, play_count, completed, last_played_at, updated_at)
VALUES ($1, $2, 1, TRUE, $3, $4)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    play_count = user_data.play_count + 1,
    completed = TRUE,
    position_ticks = 0,
    last_played_at = excluded.last_played_at,
    updated_at = excluded.updated_at;

-- name: SetFavorite :exec
INSERT INTO user_data (user_id, item_id, is_favorite, updated_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT(user_id, item_id) DO UPDATE SET
    is_favorite = excluded.is_favorite,
    updated_at = excluded.updated_at;

-- name: MarkUnplayed :exec
-- Sin borrar la fila: tambien guarda el favorito.
UPDATE user_data
SET completed = FALSE,
    play_count = 0,
    position_ticks = 0,
    last_played_at = NULL,
    updated_at = $1
WHERE user_id = $2 AND item_id = $3;

-- name: ClearProgress :exec
-- Drop the row from "Seguir viendo" / Continue Watching without touching
-- play_count, is_favorite or last_played_at. The CW SQL gates on
-- position_ticks > 0, so zeroing it is enough to make the item vanish
-- from the rail; everything else stays intact so a future Play resumes
-- the play-count history and a favorited title remains favorited.
UPDATE user_data
SET position_ticks = 0,
    updated_at = $1
WHERE user_id = $2 AND item_id = $3;

-- name: SeriesEpisodeProgress :one
-- Aggregate "X of Y episodes watched" for a single series.
-- The grid is series -> seasons -> episodes via parent_id; LEFT JOIN
-- on user_data so episodes the user has never touched count as
-- unwatched without forcing an INNER row to exist. Both columns come
-- back as plain integers; SQLite COUNT() is well-typed for sqlc.
SELECT
    COUNT(e.id) AS total_episodes,
    COUNT(CASE WHEN ud.completed THEN 1 END) AS watched_episodes
FROM items s
JOIN items e ON e.parent_id = s.id AND e.type = 'episode' AND e.is_available
LEFT JOIN user_data ud ON ud.user_id = $1 AND ud.item_id = e.id
WHERE s.parent_id = $2 AND s.type = 'season';

-- ContinueWatching, Favorites y NextUp: SQL a mano en user_data_rails.go.
