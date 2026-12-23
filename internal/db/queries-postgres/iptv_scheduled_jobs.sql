-- Scheduled IPTV jobs (per-library M3U + EPG refresh automation).
--
-- Table schema: migrations/sqlite/011_iptv_scheduled_jobs.sql.
-- Composite PK: (library_id, kind in {'m3u_refresh','epg_refresh'}).
--
-- Time handling: callers MUST normalise time.Time values to UTC
-- before passing them in (see iptv_schedule_repository.go). The
-- modernc.org/sqlite driver serialises time.Time with named-zone
-- locations using a format the default Scan cannot parse, so we
-- treat UTC-on-write as a hard contract. Reads land into stdlib
-- time.Time / sql.NullTime without coerceSQLiteTime needing to
-- intervene.

-- name: ListIPTVScheduledJobsByLibrary :many
SELECT library_id, kind, interval_hours, enabled,
       last_run_at, last_status, last_error,
       last_duration_ms, created_at, updated_at
FROM iptv_scheduled_jobs
WHERE library_id = $1
ORDER BY kind ASC;

-- name: GetIPTVScheduledJob :one
SELECT library_id, kind, interval_hours, enabled,
       last_run_at, last_status, last_error,
       last_duration_ms, created_at, updated_at
FROM iptv_scheduled_jobs
WHERE library_id = $1 AND kind = $2;

-- Workers hot query. Filtered by enabled in SQL; due-ness is
-- computed in Go (see ListDue) because date arithmetic on the
-- multi-format-tolerant column would invite the same Scan problem
-- we work around elsewhere.

-- name: ListEnabledIPTVScheduledJobs :many
SELECT library_id, kind, interval_hours, enabled,
       last_run_at, last_status, last_error,
       last_duration_ms, created_at, updated_at
FROM iptv_scheduled_jobs
WHERE enabled
  AND library_id NOT IN (SELECT id FROM libraries WHERE disabled = 1)
ORDER BY last_run_at ASC NULLS FIRST;

-- Preserves last_* fields by design: only the configuration
-- (interval_hours / enabled) and updated_at change. The history
-- (last_run_at, last_status, ...) survives reconfiguration.

-- name: UpsertIPTVScheduledJob :exec
INSERT INTO iptv_scheduled_jobs (library_id, kind, interval_hours, enabled, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT(library_id, kind) DO UPDATE SET
   interval_hours = excluded.interval_hours,
   enabled        = excluded.enabled,
   updated_at     = excluded.updated_at;

-- name: RecordIPTVScheduledJobRun :exec
UPDATE iptv_scheduled_jobs SET
    last_run_at      = $1,
    last_status      = $2,
    last_error       = $3,
    last_duration_ms = $4,
    updated_at       = $5
WHERE library_id = $6 AND kind = $7;

-- name: DeleteIPTVScheduledJob :exec
DELETE FROM iptv_scheduled_jobs WHERE library_id = $1 AND kind = $2;

-- Kinds never configured: without a row nothing refreshes and the guide
-- runs out in a day. An uploaded file has nothing to download, and a
-- library without a guide would only log an error. Turning a job off
-- leaves a row, so that choice is respected.

-- name: ListLibrariesMissingM3USchedule :many
SELECT l.id FROM libraries l
WHERE l.content_type = 'livetv' AND l.source_type <> 'm3u_file'
  AND NOT EXISTS (SELECT 1 FROM iptv_scheduled_jobs j
                  WHERE j.library_id = l.id AND j.kind = 'm3u_refresh');

-- name: ListLibrariesMissingEPGSchedule :many
SELECT l.id FROM libraries l
WHERE l.content_type = 'livetv'
  AND (COALESCE(l.epg_url, '') <> '' OR l.source_type = 'xtream'
       OR EXISTS (SELECT 1 FROM library_epg_sources s WHERE s.library_id = l.id))
  AND NOT EXISTS (SELECT 1 FROM iptv_scheduled_jobs j
                  WHERE j.library_id = l.id AND j.kind = 'epg_refresh');
