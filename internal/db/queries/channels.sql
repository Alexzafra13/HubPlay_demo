-- IPTV channels per library.
--
-- Table schema: migrations/sqlite/001_initial_schema.sql (CREATE TABLE channels).

-- name: CreateChannel :exec
INSERT INTO channels (id, library_id, name, number, group_name, logo_url,
    stream_url, tvg_id, language, country, is_active, added_at,
    user_agent, referrer)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetChannelByID :one
SELECT id, library_id, name, number, COALESCE(group_name, '') AS group_name,
       COALESCE(logo_url, '') AS logo_url, stream_url, COALESCE(tvg_id, '') AS tvg_id,
       COALESCE(language, '') AS language, COALESCE(country, '') AS country,
       is_active, added_at, user_agent, referrer
FROM channels
WHERE id = ?;

-- name: ListChannelsByLibrary :many
SELECT id, library_id, name, number, COALESCE(group_name, '') AS group_name,
       COALESCE(logo_url, '') AS logo_url, stream_url, COALESCE(tvg_id, '') AS tvg_id,
       COALESCE(language, '') AS language, COALESCE(country, '') AS country,
       is_active, added_at, user_agent, referrer
FROM channels
WHERE library_id = ?
ORDER BY number, name;

-- name: ListActiveChannelsByLibrary :many
SELECT id, library_id, name, number, COALESCE(group_name, '') AS group_name,
       COALESCE(logo_url, '') AS logo_url, stream_url, COALESCE(tvg_id, '') AS tvg_id,
       COALESCE(language, '') AS language, COALESCE(country, '') AS country,
       is_active, added_at, user_agent, referrer
FROM channels
WHERE library_id = ? AND is_active = 1
ORDER BY number, name;

-- name: DeleteChannelsByLibrary :exec
DELETE FROM channels WHERE library_id = ?;

-- name: UpdateChannelFromImport :exec
-- In-place refresh of a channel matched during an M3U re-import.
-- Keeps id, added_at and is_active so every row keyed by channel id
-- (user/admin order, favorites, EPG programs) survives the refresh.
UPDATE channels
SET name = ?, number = ?, group_name = ?, logo_url = ?,
    stream_url = ?, tvg_id = ?, language = ?, country = ?,
    user_agent = ?, referrer = ?
WHERE id = ?;

-- name: ResetChannelHealth :exec
UPDATE channels
SET last_probe_at = NULL, last_probe_status = '', last_probe_error = '',
    consecutive_failures = 0
WHERE id = ?;

-- name: DeleteChannelByID :exec
DELETE FROM channels WHERE id = ?;

-- name: SetChannelActive :execrows
UPDATE channels SET is_active = ? WHERE id = ?;

-- name: ListChannelGroups :many
SELECT DISTINCT group_name
FROM channels
WHERE library_id = ? AND group_name != ''
ORDER BY group_name;
