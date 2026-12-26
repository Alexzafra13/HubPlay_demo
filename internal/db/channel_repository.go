package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	iptvmodel "hubplay/internal/iptv/model"
)

// ChannelRepository — dual-dialect (Pattern A + Pattern B). The sqlc
// surface (Create, GetByID, ListByLibrary, SetActive, Groups,
// ReplaceForLibrary tx) branches per-call on `useSQLite()`. The raw-SQL
// surface (Listlivetv, the four health writers, ListUnhealthy /
// HealthSummary / ListHealthy / ListWithoutEPG, UpdateTvgID) uses
// `rewritePlaceholders` for `?` → `$N`.
//
// BOOLEAN gotcha: `is_active = 1` literals are SQLite-only (BOOLEAN
// stored as INTEGER). The raw-SQL paths use `is_active` (truthy in
// both dialects) instead.
type ChannelRepository struct {
	db *sql.DB
	sq *sqlc.Queries
	pq *sqlc_pg.Queries
}

func NewChannelRepository(driver string, database *sql.DB) *ChannelRepository {
	r := &ChannelRepository{db: database}
	if IsPostgres(driver) {
		r.pq = sqlc_pg.New(database)
	} else {
		r.sq = sqlc.New(database)
	}
	return r
}

func (r *ChannelRepository) useSQLite() bool { return r.sq != nil }

func (r *ChannelRepository) driver() string {
	if r.useSQLite() {
		return DriverSQLite
	}
	return DriverPostgres
}

// ErrChannelNotFound is returned when a channel doesn't exist.
var ErrChannelNotFound = fmt.Errorf("channel not found")

// Create inserts a new channel.
func (r *ChannelRepository) Create(ctx context.Context, ch *iptvmodel.Channel) error {
	var err error
	if r.useSQLite() {
		err = r.sq.CreateChannel(ctx, channelToSqliteCreateParams(ch))
	} else {
		err = r.pq.CreateChannel(ctx, channelToPgCreateParams(ch))
	}
	if err != nil {
		return fmt.Errorf("create channel: %w", err)
	}
	return nil
}

// GetByID returns a channel by ID.
func (r *ChannelRepository) GetByID(ctx context.Context, id string) (*iptvmodel.Channel, error) {
	if r.useSQLite() {
		row, err := r.sq.GetChannelByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("channel %s: %w", id, ErrChannelNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("get channel: %w", err)
		}
		ch := channelFromSqliteGetRow(row)
		return &ch, nil
	}
	row, err := r.pq.GetChannelByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("channel %s: %w", id, ErrChannelNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get channel: %w", err)
	}
	ch := channelFromPgGetRow(row)
	return &ch, nil
}

func (r *ChannelRepository) CountByLibrary(ctx context.Context, libraryID string) (int, error) {
	var n int
	query := rewritePlaceholders(r.driver(), "SELECT COUNT(*) FROM channels WHERE library_id = ?")
	if err := r.db.QueryRowContext(ctx, query, libraryID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count channels: %w", err)
	}
	return n, nil
}

// ListByLibrary trae la lista entera, con sus datos. Para saber cuántos hay,
// CountByLibrary.
func (r *ChannelRepository) ListByLibrary(ctx context.Context, libraryID string, activeOnly bool) ([]*iptvmodel.Channel, error) {
	if r.useSQLite() {
		if activeOnly {
			rows, err := r.sq.ListActiveChannelsByLibrary(ctx, libraryID)
			if err != nil {
				return nil, fmt.Errorf("list channels: %w", err)
			}
			return channelsFromSqliteActiveRows(rows), nil
		}
		rows, err := r.sq.ListChannelsByLibrary(ctx, libraryID)
		if err != nil {
			return nil, fmt.Errorf("list channels: %w", err)
		}
		return channelsFromSqliteListRows(rows), nil
	}
	if activeOnly {
		rows, err := r.pq.ListActiveChannelsByLibrary(ctx, libraryID)
		if err != nil {
			return nil, fmt.Errorf("list channels: %w", err)
		}
		return channelsFromPgActiveRows(rows), nil
	}
	rows, err := r.pq.ListChannelsByLibrary(ctx, libraryID)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	return channelsFromPgListRows(rows), nil
}

// ListLivetvChannels returns every channel that lives in a livetv-
// type library, across the whole instance. Used by the EPG matcher
// to build a global channel index: a single XMLTV source attached to
// one library can then resolve programs against channels in OTHER
// libraries by name / tvg-id, which is what most operators expect
// when they have one M3U for "Cat TV" and another for "Movistar"
// but only configure EPG sources on one.
//
// Raw SQL because sqlc would need a JOIN-with-WHERE generator and the
// project keeps a small allow-list of raw queries (5 today) for
// exactly this kind of cross-table read.
func (r *ChannelRepository) ListLivetvChannels(ctx context.Context) ([]*iptvmodel.Channel, error) {
	query := rewritePlaceholders(r.driver(),
		`SELECT c.id, c.library_id, c.name, COALESCE(c.number, 0), COALESCE(c.group_name,''),
		        COALESCE(c.logo_url,''), c.stream_url, COALESCE(c.tvg_id,''),
		        COALESCE(c.language,''), COALESCE(c.country,''), c.is_active, c.added_at
		 FROM channels c
		 INNER JOIN libraries l ON l.id = c.library_id
		 WHERE l.content_type = 'livetv'
		 ORDER BY c.library_id, COALESCE(c.number, 999999), c.name`)
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list livetv channels: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var out []*iptvmodel.Channel
	for rows.Next() {
		c, err := scanChannelBasic(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetActive enables or disables a channel.
func (r *ChannelRepository) SetActive(ctx context.Context, id string, active bool) error {
	var (
		n   int64
		err error
	)
	if r.useSQLite() {
		n, err = r.sq.SetChannelActive(ctx, sqlc.SetChannelActiveParams{
			IsActive: active,
			ID:       id,
		})
	} else {
		n, err = r.pq.SetChannelActive(ctx, sqlc_pg.SetChannelActiveParams{
			IsActive: active,
			ID:       id,
		})
	}
	if err != nil {
		return fmt.Errorf("set active: %w", err)
	}
	if n == 0 {
		return ErrChannelNotFound
	}
	return nil
}

// scanChannelBasic scans a row from a SELECT that returns the 12
// non-health columns (id, library_id, name, number, group_name,
// logo_url, stream_url, tvg_id, language, country, is_active,
// added_at). `number` is INTEGER → int64 SQLite, int32 Postgres after
// the COALESCE(number, 0) wrap, so we read into the row's `any`
// variant — both drivers happily decode numeric values into
// `int` directly when the column is non-NULL after COALESCE.
func scanChannelBasic(rows *sql.Rows) (*iptvmodel.Channel, error) {
	var c iptvmodel.Channel
	if err := rows.Scan(
		&c.ID, &c.LibraryID, &c.Name, &c.Number, &c.GroupName,
		&c.LogoURL, &c.StreamURL, &c.TvgID,
		&c.Language, &c.Country, &c.IsActive, &c.AddedAt,
	); err != nil {
		return nil, fmt.Errorf("scan channel: %w", err)
	}
	return &c, nil
}

// ── Manual editing surface ──────────────────────────────────────

// UpdateTvgID rewrites the tvg_id of one channel. Used by the admin
// PATCH flow; the override persistence layer lives separately in
// channel_overrides so that this UPDATE is wiped on the next M3U
// refresh but the override table reapplies it.
func (r *ChannelRepository) UpdateTvgID(ctx context.Context, channelID, tvgID string) error {
	var value sql.NullString
	if tvgID != "" {
		value = sql.NullString{String: tvgID, Valid: true}
	}
	query := rewritePlaceholders(r.driver(), `UPDATE channels SET tvg_id = ? WHERE id = ?`)
	res, err := r.db.ExecContext(ctx, query, value, channelID)
	if err != nil {
		return fmt.Errorf("update tvg_id: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrChannelNotFound
	}
	return nil
}

// ListWithoutEPGByLibrary returns active channels that have no EPG
// programmes overlapping the given time window — the "canales sin
// guía" admin view. Uses a LEFT JOIN + EXISTS subquery so a channel
// with stale old programmes but nothing current still shows up.
//
// `since`/`until` bound the window the caller considers "current";
// typical admin use sends now-2h..now+24h to match the user-facing
// guide window.
func (r *ChannelRepository) ListWithoutEPGByLibrary(ctx context.Context, libraryID string, since, until time.Time) ([]*iptvmodel.Channel, error) {
	query := rewritePlaceholders(r.driver(),
		`SELECT c.id, c.library_id, c.name, COALESCE(c.number, 0),
		        COALESCE(c.group_name,''), COALESCE(c.logo_url,''),
		        c.stream_url, COALESCE(c.tvg_id,''),
		        COALESCE(c.language,''), COALESCE(c.country,''),
		        c.is_active, c.added_at,
		        c.last_probe_at, c.last_probe_status,
		        c.last_probe_error, c.consecutive_failures
		 FROM channels c
		 WHERE c.library_id = ?
		   AND c.is_active
		   AND NOT EXISTS (
		       SELECT 1 FROM epg_programs p
		       WHERE p.channel_id = c.id
		         AND p.end_time   > ?
		         AND p.start_time < ?
		   )
		 ORDER BY COALESCE(c.number, 999999), c.name`)
	rows, err := r.db.QueryContext(ctx, query, libraryID, since.UTC(), until.UTC())
	if err != nil {
		return nil, fmt.Errorf("list channels without epg: %w", err)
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

// Groups returns distinct group names for a library.
func (r *ChannelRepository) Groups(ctx context.Context, libraryID string) ([]string, error) {
	var (
		rows []sql.NullString
		err  error
	)
	if r.useSQLite() {
		rows, err = r.sq.ListChannelGroups(ctx, libraryID)
	} else {
		rows, err = r.pq.ListChannelGroups(ctx, libraryID)
	}
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	groups := make([]string, 0, len(rows))
	for _, ns := range rows {
		if ns.Valid {
			groups = append(groups, ns.String)
		}
	}
	return groups, nil
}

// Libraries: la biblioteca de cada canal; los desconocidos no salen.
func (r *ChannelRepository) Libraries(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	for chunk := range slices.Chunk(ids, bulkScheduleChunkSize) {
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(),
			`SELECT id, library_id FROM channels WHERE id IN (`+sqlPlaceholders(len(chunk))+`)`), args...)
		if err != nil {
			return nil, fmt.Errorf("channel libraries: %w", err)
		}
		defer rows.Close() //nolint:errcheck
		for rows.Next() {
			var id, libraryID string
			if err := rows.Scan(&id, &libraryID); err != nil {
				return nil, fmt.Errorf("scan channel library: %w", err)
			}
			out[id] = libraryID
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("channel libraries: %w", err)
		}
	}
	return out, nil
}
