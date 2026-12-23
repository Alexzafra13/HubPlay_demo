-- IPTV channels per library.
--
-- Table schema: migrations/sqlite/001_initial_schema.sql (CREATE TABLE channels).

-- name: CreateChannel :exec
INSERT INTO channels (id, library_id, name, number, group_name, logo_url,
    stream_url, tvg_id, language, country, is_active, added_at,
    user_agent, referrer)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: GetChannelByID :one
SELECT id, library_id, name, number, COALESCE(group_name, '') AS group_name,
       COALESCE(logo_url, '') AS logo_url, stream_url, COALESCE(tvg_id, '') AS tvg_id,
       COALESCE(language, '') AS language, COALESCE(country, '') AS country,
       is_active, added_at, user_agent, referrer
FROM channels
WHERE id = $1;

-- name: ListChannelsByLibrary :many
SELECT id, library_id, name, number, COALESCE(group_name, '') AS group_name,
       COALESCE(logo_url, '') AS logo_url, stream_url, COALESCE(tvg_id, '') AS tvg_id,
       COALESCE(language, '') AS language, COALESCE(country, '') AS country,
       is_active, added_at, user_agent, referrer
FROM channels
WHERE library_id = $1
ORDER BY number, name;

-- name: ListActiveChannelsByLibrary :many
SELECT id, library_id, name, number, COALESCE(group_name, '') AS group_name,
       COALESCE(logo_url, '') AS logo_url, stream_url, COALESCE(tvg_id, '') AS tvg_id,
       COALESCE(language, '') AS language, COALESCE(country, '') AS country,
       is_active, added_at, user_agent, referrer
FROM channels
WHERE library_id = $1 AND is_active
ORDER BY number, name;

-- name: DeleteChannelsByLibrary :exec
DELETE FROM channels WHERE library_id = $1;

-- name: UpdateChannelFromImport :exec
-- In-place refresh of a channel matched during an M3U re-import.
-- Keeps id, added_at and is_active so every row keyed by channel id
-- (user/admin order, favorites, EPG programs) survives the refresh.
UPDATE channels
SET name = $1, number = $2, group_name = $3, logo_url = $4,
    stream_url = $5, tvg_id = $6, language = $7, country = $8,
    user_agent = $9, referrer = $10
WHERE id = $11;

-- name: ResetChannelHealth :exec
UPDATE channels
SET last_probe_at = NULL, last_probe_status = '', last_probe_error = '',
    consecutive_failures = 0
WHERE id = $1;

-- name: DeleteChannelByID :exec
DELETE FROM channels WHERE id = $1;

-- name: SetChannelActive :execrows
UPDATE channels SET is_active = $1 WHERE id = $2;

-- name: ListChannelGroups :many
SELECT DISTINCT group_name
FROM channels
WHERE library_id = $1 AND group_name != ''
ORDER BY group_name;
