package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	iptvmodel "hubplay/internal/iptv/model"
)

// ── iptvmodel.Channel health ──────────────────────────────────────────────
//
// The proxy records outcomes per request. Reads and aggregates for
// the admin "unhealthy channels" surface live here. Raw SQL: the
// sqlc-generated queries predate the 008 migration and regenerating
// them isn't necessary for these few operations.
//
// Writes are idempotent and ignore "channel gone" errors silently
// (the proxy shouldn't care if a row has been deleted between probe
// and record — that's a race we accept).

// probeErrorLimit clips error messages to this many runes before
// persisting. Upstream error strings can get long (HTTP body
// fragments, TLS errors with cert chains) and the column isn't a
// place to archive raw upstream noise.
const probeErrorLimit = 500

// UnhealthyThreshold is the failure count at which the user-facing
// channel list hides a channel. Chosen to absorb a couple of
// transient blips (DNS hiccup, CDN rotation) without pinning a
// genuinely dead channel.
const UnhealthyThreshold = 3

// UnhealthyRetryAfter: un canal oculto por fallos vuelve a la lista si nadie
// lo ha comprobado en este tiempo. El comprobador pasa más a menudo y lo
// mantiene oculto si sigue caído; los de sintonizador y cuentas Xtream no se
// comprueban, y sin esto se quedaban ocultos para siempre (nadie puede
// abrir un canal que no ve).
const UnhealthyRetryAfter = time.Hour

// RecordProbeSuccess resets the failure counter and marks the
// channel as healthy. Called on any successful upstream fetch —
// one good response is enough to clear prior failures, so a channel
// that was flaky yesterday comes back automatically.
func (r *ChannelRepository) RecordProbeSuccess(ctx context.Context, channelID string) error {
	now := timeNow().UTC()
	query := rewritePlaceholders(r.driver(),
		`UPDATE channels SET
		    last_probe_at        = ?,
		    last_probe_status    = 'ok',
		    last_probe_error     = '',
		    consecutive_failures = 0
		 WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, now, channelID)
	if err != nil {
		return fmt.Errorf("record probe success: %w", err)
	}
	return nil
}

// RecordProbeFailure increments the failure counter atomically. The
// atomic UPDATE stops two concurrent failing viewers from racing on
// read-modify-write semantics — each failure gets its own +1.
func (r *ChannelRepository) RecordProbeFailure(ctx context.Context, channelID, errMsg string) error {
	now := timeNow().UTC()
	if len([]rune(errMsg)) > probeErrorLimit {
		errMsg = string([]rune(errMsg)[:probeErrorLimit])
	}
	query := rewritePlaceholders(r.driver(),
		`UPDATE channels SET
		    last_probe_at        = ?,
		    last_probe_status    = 'error',
		    last_probe_error     = ?,
		    consecutive_failures = consecutive_failures + 1
		 WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, now, errMsg, channelID)
	if err != nil {
		return fmt.Errorf("record probe failure: %w", err)
	}
	return nil
}

// ResetHealth clears the health state without actually probing. Used
// by the admin "marcar como OK" action when an operator knows a
// channel is working (e.g. they just tested it in a media player
// outside the app).
func (r *ChannelRepository) ResetHealth(ctx context.Context, channelID string) error {
	query := rewritePlaceholders(r.driver(),
		`UPDATE channels SET
		    last_probe_at        = NULL,
		    last_probe_status    = '',
		    last_probe_error     = '',
		    consecutive_failures = 0
		 WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, channelID)
	if err != nil {
		return fmt.Errorf("reset health: %w", err)
	}
	return nil
}

// ListUnhealthyByLibrary returns channels whose consecutive failure
// count is at or above the caller's threshold. Ordered by worst
// first so the admin sees the most troubled channels on top.
func (r *ChannelRepository) ListUnhealthyByLibrary(ctx context.Context, libraryID string, minFailures int) ([]*iptvmodel.Channel, error) {
	if minFailures <= 0 {
		minFailures = UnhealthyThreshold
	}
	query := rewritePlaceholders(r.driver(),
		`SELECT id, library_id, name, COALESCE(number, 0), COALESCE(group_name,''),
		        COALESCE(logo_url,''), stream_url, COALESCE(tvg_id,''),
		        COALESCE(language,''), COALESCE(country,''), is_active, added_at,
		        last_probe_at, last_probe_status, last_probe_error,
		        consecutive_failures
		 FROM channels
		 WHERE library_id = ? AND consecutive_failures >= ?
		 ORDER BY consecutive_failures DESC, name ASC`)
	rows, err := r.db.QueryContext(ctx, query, libraryID, minFailures)
	if err != nil {
		return nil, fmt.Errorf("list unhealthy channels: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var out []*iptvmodel.Channel
	for rows.Next() {
		ch, err := scanChannelWithHealth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// HealthSummaryByLibrary computes the three counts the admin Bibliotecas
// panel needs (total active channels, unhealthy count, without-EPG
// count) in a single SQL statement so the page-level "is this library
// happy?" decision pays one round-trip instead of three big payloads.
//
// `since` / `until` define the EPG-coverage window the without-epg
// count uses — same semantics as ListWithoutEPGByLibrary.
//
// Filtered conditional aggregates (`COUNT(*) FILTER (WHERE ...)`)
// keep the query a single scan over the channels table; the EPG
// subquery is correlated per channel, which the existing index on
// epg_programs(channel_id, start_time, end_time) covers. SQLite has
// supported FILTER since 3.30 so the same query parses on both
// dialects.
func (r *ChannelRepository) HealthSummaryByLibrary(
	ctx context.Context,
	libraryID string,
	since, until time.Time,
) (iptvmodel.ChannelHealthSummary, error) {
	query := rewritePlaceholders(r.driver(),
		`SELECT
			COUNT(*) FILTER (WHERE c.is_active)                                  AS total_active,
			COUNT(*) FILTER (WHERE c.consecutive_failures >= ?)                  AS unhealthy,
			COUNT(*) FILTER (
				WHERE c.is_active
				  AND NOT EXISTS (
				      SELECT 1 FROM epg_programs p
				      WHERE p.channel_id = c.id
				        AND p.end_time   > ?
				        AND p.start_time < ?
				  )
			) AS without_epg
		FROM channels c
		WHERE c.library_id = ?`)

	var sum iptvmodel.ChannelHealthSummary
	err := r.db.QueryRowContext(ctx, query,
		UnhealthyThreshold, since.UTC(), until.UTC(), libraryID,
	).Scan(&sum.TotalChannels, &sum.UnhealthyCount, &sum.WithoutEPGCount)
	if err != nil {
		return iptvmodel.ChannelHealthSummary{}, fmt.Errorf("health summary: %w", err)
	}
	return sum, nil
}

// ListHealthyByLibrary returns the channels the user-facing UI should
// render: active and below the unhealthy threshold (or not checked for
// UnhealthyRetryAfter). Sorted by number
// ascending — same order the M3U import produces and what viewers
// expect in the carousel / guide.
func (r *ChannelRepository) ListHealthyByLibrary(ctx context.Context, libraryID string) ([]*iptvmodel.Channel, error) {
	query := rewritePlaceholders(r.driver(),
		`SELECT id, library_id, name, COALESCE(number, 0), COALESCE(group_name,''),
		        COALESCE(logo_url,''), stream_url, COALESCE(tvg_id,''),
		        COALESCE(language,''), COALESCE(country,''), is_active, added_at,
		        last_probe_at, last_probe_status, last_probe_error,
		        consecutive_failures
		 FROM channels
		 WHERE library_id = ? AND is_active
		   AND (consecutive_failures < ? OR last_probe_at < ?)
		 ORDER BY COALESCE(number, 999999), name`)
	rows, err := r.db.QueryContext(ctx, query, libraryID, UnhealthyThreshold,
		timeNow().UTC().Add(-UnhealthyRetryAfter))
	if err != nil {
		return nil, fmt.Errorf("list healthy channels: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var out []*iptvmodel.Channel
	for rows.Next() {
		ch, err := scanChannelWithHealth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func scanChannelWithHealth(rows *sql.Rows) (*iptvmodel.Channel, error) {
	ch := &iptvmodel.Channel{}
	var probeRaw any
	if err := rows.Scan(&ch.ID, &ch.LibraryID, &ch.Name, &ch.Number, &ch.GroupName,
		&ch.LogoURL, &ch.StreamURL, &ch.TvgID, &ch.Language, &ch.Country,
		&ch.IsActive, &ch.AddedAt, &probeRaw, &ch.LastProbeStatus,
		&ch.LastProbeError, &ch.ConsecutiveFailures); err != nil {
		return nil, fmt.Errorf("scan channel: %w", err)
	}
	t, err := coerceSQLiteTime(probeRaw)
	if err != nil {
		return nil, fmt.Errorf("parse last_probe_at: %w", err)
	}
	ch.LastProbeAt = t
	return ch, nil
}
