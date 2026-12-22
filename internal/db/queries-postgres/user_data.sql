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

-- name: ContinueWatching :many
-- Two extra filters vs. the obvious "started but not completed" rail:
--   1. Near-complete drop: position >= 90% of duration. Treat as
--      effectively done -- the user almost certainly finished and the
--      rail showing it as in-progress is noise.
--   2. Abandoned drop: last_played_at older than the caller-supplied
--      threshold AND position < 50%. The user moved on; the rail
--      should not keep nagging about the same start-of-S1E1 forever.
-- Both checks are integer-safe (ticks * 100 / 90 and ticks * 2 / 1)
-- and both require a known duration; rows with duration_ticks = 0
-- are kept (we can't reason about progress without it).
--
-- The abandoned filter is expressed positively (DeMorgan equivalent of
-- the obvious NOT (...) form) to dodge a sqlc parser bug where ?
-- placeholders nested inside NOT (...) clauses are silently dropped
-- from the generated Params struct. The IS NOT NULL guard preserves
-- the original three-valued-logic behaviour where a NULL last_played_at
-- excluded the row -- in practice the position_ticks > 0 above means
-- last_played_at is always set; this is belt and braces. See
-- docs/CONVENTIONS.md (Regeneracion sqlc section) for the full
-- story. NOTE: keep this comment pure ASCII -- multi-byte chars
-- (em-dashes, accents, backticks) trigger another parser bug that
-- silently truncates queries below.
SELECT ud.item_id, ud.position_ticks, ud.last_played_at,
       i.title, i.type, i.duration_ticks, COALESCE(i.parent_id, '') AS parent_id,
       COALESCE(i.container, '') AS container,
       COALESCE(i.season_number, 0) AS season_number,
       COALESCE(i.episode_number, 0) AS episode_number,
       COALESCE(season.parent_id, '') AS series_id,
       COALESCE(series.title, '') AS series_title,
       COALESCE(i.year, 0) AS year,
       COALESCE(series.year, 0) AS series_year
FROM user_data ud
JOIN items i ON i.id = ud.item_id
LEFT JOIN items season ON season.id = i.parent_id
LEFT JOIN items series ON series.id = season.parent_id
WHERE ud.user_id = $1 AND NOT ud.completed AND ud.position_ticks > 0
  AND i.is_available
  AND NOT (
    i.duration_ticks > 0
    AND ud.position_ticks * 100 >= i.duration_ticks * 90
  )
  AND ud.last_played_at IS NOT NULL
  AND (
    ud.last_played_at >= $2  -- abandoned threshold (sqlc auto-names it LastPlayedAt)
    OR i.duration_ticks = 0
    OR ud.position_ticks * 2 >= i.duration_ticks
  )
ORDER BY ud.last_played_at DESC
LIMIT $3;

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
JOIN items e ON e.parent_id = s.id AND e.type = 'episode'
LEFT JOIN user_data ud ON ud.user_id = $1 AND ud.item_id = e.id
WHERE s.parent_id = $2 AND s.type = 'season';

-- name: ListFavorites :many
SELECT ud.item_id, ud.updated_at,
       i.title, i.type, i.year, i.duration_ticks
FROM user_data ud
JOIN items i ON i.id = ud.item_id
WHERE ud.user_id = $1 AND ud.is_favorite
  AND i.is_available
ORDER BY ud.updated_at DESC
LIMIT $2 OFFSET $3;

-- NextUp va como SQL a mano en el repositorio.
