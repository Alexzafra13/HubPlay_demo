package db

import (
	"context"
	"database/sql"

	"errors"
	"fmt"
	librarymodel "hubplay/internal/library/model"
	"time"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
)

// UserData holds a user's interaction data for a specific item.

// UserDataRepository — dual-dialect (Pattern A + Pattern B). All sqlc
// methods branch on `useSQLite()`. Two raw-SQL methods stay outside
// sqlc: GetBatch (dynamic IN list) and NextUp (CTE with duplicate
// userID parameter that sqlc 1.31 cannot lower for SQLite).
type UserDataRepository struct {
	db *sql.DB
	sq *sqlc.Queries
	pq *sqlc_pg.Queries
}

func NewUserDataRepository(driver string, database *sql.DB) *UserDataRepository {
	r := &UserDataRepository{db: database}
	if IsPostgres(driver) {
		r.pq = sqlc_pg.New(database)
	} else {
		r.sq = sqlc.New(database)
	}
	return r
}

func (r *UserDataRepository) useSQLite() bool { return r.sq != nil }

func (r *UserDataRepository) driver() string {
	if r.useSQLite() {
		return DriverSQLite
	}
	return DriverPostgres
}

// Upsert creates or updates user data for an item.
//
// UpdatedAt is normalised to UTC at the binding boundary: see UpdateProgress
// for the modernc.org/sqlite serialisation contract this enforces. LastPlayedAt
// is normalised by nullableTimePtr.
func (r *UserDataRepository) Upsert(ctx context.Context, ud *librarymodel.UserData) error {
	if r.useSQLite() {
		err := r.sq.UpsertUserData(ctx, sqlc.UpsertUserDataParams{
			UserID:              ud.UserID,
			ItemID:              ud.ItemID,
			PositionTicks:       sql.NullInt64{Int64: ud.PositionTicks, Valid: true},
			PlayCount:           sql.NullInt64{Int64: int64(ud.PlayCount), Valid: true},
			Completed:           sql.NullBool{Bool: ud.Completed, Valid: true},
			IsFavorite:          sql.NullBool{Bool: ud.IsFavorite, Valid: true},
			Liked:               nullableBoolPtr(ud.Liked),
			AudioStreamIndex:    nullableIntPtr(ud.AudioStreamIndex),
			SubtitleStreamIndex: nullableIntPtr(ud.SubtitleStreamIndex),
			LastPlayedAt:        nullableTimePtr(ud.LastPlayedAt),
			UpdatedAt:           ud.UpdatedAt.UTC(),
		})
		if err != nil {
			return fmt.Errorf("upsert user data: %w", err)
		}
		return nil
	}
	err := r.pq.UpsertUserData(ctx, sqlc_pg.UpsertUserDataParams{
		UserID:              ud.UserID,
		ItemID:              ud.ItemID,
		PositionTicks:       sql.NullInt64{Int64: ud.PositionTicks, Valid: true},
		PlayCount:           sql.NullInt32{Int32: int32(ud.PlayCount), Valid: true},
		Completed:           sql.NullBool{Bool: ud.Completed, Valid: true},
		IsFavorite:          sql.NullBool{Bool: ud.IsFavorite, Valid: true},
		Liked:               nullableBoolPtr(ud.Liked),
		AudioStreamIndex:    nullableIntPtrInt32(ud.AudioStreamIndex),
		SubtitleStreamIndex: nullableIntPtrInt32(ud.SubtitleStreamIndex),
		LastPlayedAt:        nullableTimePtr(ud.LastPlayedAt),
		UpdatedAt:           ud.UpdatedAt.UTC(),
	})
	if err != nil {
		return fmt.Errorf("upsert user data: %w", err)
	}
	return nil
}

// Get returns user data for a specific user+item pair.
func (r *UserDataRepository) Get(ctx context.Context, userID, itemID string) (*librarymodel.UserData, error) {
	if r.useSQLite() {
		row, err := r.sq.GetUserData(ctx, sqlc.GetUserDataParams{
			UserID: userID,
			ItemID: itemID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("get user data: %w", err)
		}
		ud := userDataFromSqliteRow(row)
		return &ud, nil
	}
	row, err := r.pq.GetUserData(ctx, sqlc_pg.GetUserDataParams{
		UserID: userID,
		ItemID: itemID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user data: %w", err)
	}
	ud := userDataFromPgRow(row)
	return &ud, nil
}

// GetBatch returns user data for the given user across a batch of item IDs,
// keyed by item_id. Items with no row are simply absent from the map (the
// caller treats that as "no progress yet"). Uses raw SQL because sqlc
// doesn't support dynamic IN().
func (r *UserDataRepository) GetBatch(ctx context.Context, userID string, itemIDs []string) (map[string]*librarymodel.UserData, error) {
	if userID == "" || len(itemIDs) == 0 {
		return nil, nil
	}

	placeholders := make([]string, len(itemIDs))
	args := make([]any, 0, len(itemIDs)+1)
	args = append(args, userID)
	for i, id := range itemIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}

	query := rewritePlaceholders(r.driver(), fmt.Sprintf(
		`SELECT user_id, item_id, position_ticks, play_count, completed,
		        is_favorite, liked, audio_stream_index, subtitle_stream_index,
		        last_played_at, updated_at
		 FROM user_data
		 WHERE user_id = ? AND item_id IN (%s)`,
		joinStrings(placeholders, ","),
	))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get user data batch: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	pg := !r.useSQLite()
	out := make(map[string]*librarymodel.UserData, len(itemIDs))
	for rows.Next() {
		// play_count / audio_stream_index / subtitle_stream_index
		// are INTEGER → NullInt64 SQLite, NullInt32 Postgres. Scan
		// into the dialect's native size and project to int.
		var (
			userIDCol, itemIDCol  string
			positionTicks         sql.NullInt64
			completed, isFavorite sql.NullBool
			liked                 sql.NullBool
			lastPlayedAt          sql.NullTime
			updatedAt             time.Time
		)
		ud := &librarymodel.UserData{}
		if pg {
			var playCount sql.NullInt32
			var audio, subtitle sql.NullInt32
			if err := rows.Scan(
				&userIDCol, &itemIDCol, &positionTicks, &playCount, &completed,
				&isFavorite, &liked, &audio, &subtitle,
				&lastPlayedAt, &updatedAt,
			); err != nil {
				return nil, fmt.Errorf("scan user data batch: %w", err)
			}
			if playCount.Valid {
				ud.PlayCount = int(playCount.Int32)
			}
			if audio.Valid {
				v := int(audio.Int32)
				ud.AudioStreamIndex = &v
			}
			if subtitle.Valid {
				v := int(subtitle.Int32)
				ud.SubtitleStreamIndex = &v
			}
		} else {
			var playCount sql.NullInt64
			var audio, subtitle sql.NullInt64
			if err := rows.Scan(
				&userIDCol, &itemIDCol, &positionTicks, &playCount, &completed,
				&isFavorite, &liked, &audio, &subtitle,
				&lastPlayedAt, &updatedAt,
			); err != nil {
				return nil, fmt.Errorf("scan user data batch: %w", err)
			}
			if playCount.Valid {
				ud.PlayCount = int(playCount.Int64)
			}
			if audio.Valid {
				v := int(audio.Int64)
				ud.AudioStreamIndex = &v
			}
			if subtitle.Valid {
				v := int(subtitle.Int64)
				ud.SubtitleStreamIndex = &v
			}
		}
		ud.UserID = userIDCol
		ud.ItemID = itemIDCol
		ud.PositionTicks = positionTicks.Int64
		ud.Completed = completed.Bool
		ud.IsFavorite = isFavorite.Bool
		ud.UpdatedAt = updatedAt
		if liked.Valid {
			v := liked.Bool
			ud.Liked = &v
		}
		if lastPlayedAt.Valid {
			ud.LastPlayedAt = &lastPlayedAt.Time
		}
		out[ud.ItemID] = ud
	}
	return out, rows.Err()
}

// UpdateProgress guarda la posición y dice si el item cuenta ya como visto
// (lo dice el cliente o pasa del 90 %).
//
// Times are normalised to UTC before binding: modernc.org/sqlite serialises
// a non-UTC time.Time via time.Time.String() — "2026-04-24 12:00:00 +0200 CEST
// m=+0.001..." — whose monotonic-clock suffix the default Scan path cannot
// parse back. UTC times round-trip via RFC3339. Same hard contract the EPG
// repository documents in epg_repository.go.
func (r *UserDataRepository) UpdateProgress(ctx context.Context, userID, itemID string, positionTicks int64, completed bool) (bool, error) {
	now := timeNow().UTC()
	if r.useSQLite() {
		seen, err := r.sq.UpdateProgress(ctx, sqlc.UpdateProgressParams{
			UserID:        userID,
			ItemID:        itemID,
			PositionTicks: sql.NullInt64{Int64: positionTicks, Valid: true},
			Completed:     completed,
			LastPlayedAt:  sql.NullTime{Time: now, Valid: true},
			UpdatedAt:     now,
		})
		if err != nil {
			return false, fmt.Errorf("update progress: %w", err)
		}
		return seen.Bool, nil
	}
	seen, err := r.pq.UpdateProgress(ctx, sqlc_pg.UpdateProgressParams{
		UserID:        userID,
		ItemID:        itemID,
		PositionTicks: sql.NullInt64{Int64: positionTicks, Valid: true},
		Completed:     completed,
		LastPlayedAt:  sql.NullTime{Time: now, Valid: true},
		UpdatedAt:     now,
	})
	if err != nil {
		return false, fmt.Errorf("update progress: %w", err)
	}
	return seen.Bool, nil
}

// MarkPlayed increments play count and marks completed.
func (r *UserDataRepository) MarkPlayed(ctx context.Context, userID, itemID string) error {
	now := timeNow().UTC()
	if r.useSQLite() {
		err := r.sq.MarkPlayed(ctx, sqlc.MarkPlayedParams{
			UserID:       userID,
			ItemID:       itemID,
			LastPlayedAt: sql.NullTime{Time: now, Valid: true},
			UpdatedAt:    now,
		})
		if err != nil {
			return fmt.Errorf("mark played: %w", err)
		}
		return nil
	}
	err := r.pq.MarkPlayed(ctx, sqlc_pg.MarkPlayedParams{
		UserID:       userID,
		ItemID:       itemID,
		LastPlayedAt: sql.NullTime{Time: now, Valid: true},
		UpdatedAt:    now,
	})
	if err != nil {
		return fmt.Errorf("mark played: %w", err)
	}
	return nil
}

// SetFavorite sets or unsets favorite for an item.
func (r *UserDataRepository) SetFavorite(ctx context.Context, userID, itemID string, favorite bool) error {
	now := timeNow().UTC()
	if r.useSQLite() {
		err := r.sq.SetFavorite(ctx, sqlc.SetFavoriteParams{
			UserID:     userID,
			ItemID:     itemID,
			IsFavorite: sql.NullBool{Bool: favorite, Valid: true},
			UpdatedAt:  now,
		})
		if err != nil {
			return fmt.Errorf("set favorite: %w", err)
		}
		return nil
	}
	err := r.pq.SetFavorite(ctx, sqlc_pg.SetFavoriteParams{
		UserID:     userID,
		ItemID:     itemID,
		IsFavorite: sql.NullBool{Bool: favorite, Valid: true},
		UpdatedAt:  now,
	})
	if err != nil {
		return fmt.Errorf("set favorite: %w", err)
	}
	return nil
}

// SeriesEpisodeProgress reports total + watched episode counts for a
// single series for one user. Used by the series detail page hero to
// render "Has visto X de Y episodios". Returns (0, 0) for a series
// with no episodes — caller decides whether to render anything.
func (r *UserDataRepository) SeriesEpisodeProgress(ctx context.Context, userID, seriesID string) (total, watched int, err error) {
	if r.useSQLite() {
		row, qerr := r.sq.SeriesEpisodeProgress(ctx, sqlc.SeriesEpisodeProgressParams{
			UserID:   userID,
			ParentID: sql.NullString{String: seriesID, Valid: seriesID != ""},
		})
		if qerr != nil {
			return 0, 0, fmt.Errorf("series episode progress: %w", qerr)
		}
		return int(row.TotalEpisodes), int(row.WatchedEpisodes), nil
	}
	row, qerr := r.pq.SeriesEpisodeProgress(ctx, sqlc_pg.SeriesEpisodeProgressParams{
		UserID:   userID,
		ParentID: sql.NullString{String: seriesID, Valid: seriesID != ""},
	})
	if qerr != nil {
		return 0, 0, fmt.Errorf("series episode progress: %w", qerr)
	}
	return int(row.TotalEpisodes), int(row.WatchedEpisodes), nil
}

// MarkUnplayed olvida que se vio, pero no que es favorito.
func (r *UserDataRepository) MarkUnplayed(ctx context.Context, userID, itemID string) error {
	now := timeNow().UTC()
	var err error
	if r.useSQLite() {
		err = r.sq.MarkUnplayed(ctx, sqlc.MarkUnplayedParams{UpdatedAt: now, UserID: userID, ItemID: itemID})
	} else {
		err = r.pq.MarkUnplayed(ctx, sqlc_pg.MarkUnplayedParams{UpdatedAt: now, UserID: userID, ItemID: itemID})
	}
	if err != nil {
		return fmt.Errorf("mark unplayed: %w", err)
	}
	return nil
}

// ClearProgress zeroes position_ticks for an item so it falls off the
// Continue Watching rail. Distinct from MarkUnplayed (which also resets
// play_count + last_played_at) and
// MarkPlayed (which lies about completion). Idempotent — no error
// when the row doesn't exist (the UPDATE simply matches zero rows).
func (r *UserDataRepository) ClearProgress(ctx context.Context, userID, itemID string) error {
	now := timeNow().UTC()
	var err error
	if r.useSQLite() {
		err = r.sq.ClearProgress(ctx, sqlc.ClearProgressParams{
			UpdatedAt: now,
			UserID:    userID,
			ItemID:    itemID,
		})
	} else {
		err = r.pq.ClearProgress(ctx, sqlc_pg.ClearProgressParams{
			UpdatedAt: now,
			UserID:    userID,
			ItemID:    itemID,
		})
	}
	if err != nil {
		return fmt.Errorf("clear progress: %w", err)
	}
	return nil
}
