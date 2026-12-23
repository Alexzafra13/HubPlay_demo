package db

import (
	"database/sql"

	librarymodel "hubplay/internal/library/model"
	"time"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
)

// ── row mapping helpers ─────────────────────────────────────────────────

func nullableBoolPtr(b *bool) sql.NullBool {
	if b == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *b, Valid: true}
}

func nullableIntPtr(i *int) sql.NullInt64 {
	if i == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*i), Valid: true}
}

// nullableTimePtr converts an optional time pointer into a sql.NullTime ready
// for binding. Times are forced to UTC: see the UpdateProgress comment for the
// modernc.org/sqlite round-trip contract this enforces.
func nullableTimePtr(t *time.Time) sql.NullTime {
	if t == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: (*t).UTC(), Valid: true}
}

func userDataFromSqliteRow(r sqlc.UserDatum) librarymodel.UserData {
	ud := librarymodel.UserData{
		UserID:        r.UserID,
		ItemID:        r.ItemID,
		PositionTicks: r.PositionTicks.Int64,
		PlayCount:     int(r.PlayCount.Int64),
		Completed:     r.Completed.Bool,
		IsFavorite:    r.IsFavorite.Bool,
		UpdatedAt:     r.UpdatedAt,
	}
	if r.Liked.Valid {
		v := r.Liked.Bool
		ud.Liked = &v
	}
	if r.AudioStreamIndex.Valid {
		v := int(r.AudioStreamIndex.Int64)
		ud.AudioStreamIndex = &v
	}
	if r.SubtitleStreamIndex.Valid {
		v := int(r.SubtitleStreamIndex.Int64)
		ud.SubtitleStreamIndex = &v
	}
	if r.LastPlayedAt.Valid {
		ud.LastPlayedAt = &r.LastPlayedAt.Time
	}
	return ud
}

func userDataFromPgRow(r sqlc_pg.UserDatum) librarymodel.UserData {
	ud := librarymodel.UserData{
		UserID:        r.UserID,
		ItemID:        r.ItemID,
		PositionTicks: r.PositionTicks.Int64,
		PlayCount:     int(r.PlayCount.Int32),
		Completed:     r.Completed.Bool,
		IsFavorite:    r.IsFavorite.Bool,
		UpdatedAt:     r.UpdatedAt,
	}
	if r.Liked.Valid {
		v := r.Liked.Bool
		ud.Liked = &v
	}
	if r.AudioStreamIndex.Valid {
		v := int(r.AudioStreamIndex.Int32)
		ud.AudioStreamIndex = &v
	}
	if r.SubtitleStreamIndex.Valid {
		v := int(r.SubtitleStreamIndex.Int32)
		ud.SubtitleStreamIndex = &v
	}
	if r.LastPlayedAt.Valid {
		ud.LastPlayedAt = &r.LastPlayedAt.Time
	}
	return ud
}
