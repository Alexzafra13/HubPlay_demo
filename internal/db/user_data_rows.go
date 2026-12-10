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

func continueWatchingFromSqliteRows(rows []sqlc.ContinueWatchingRow) []*librarymodel.ContinueWatchingItem {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*librarymodel.ContinueWatchingItem, len(rows))
	for i, r := range rows {
		item := &librarymodel.ContinueWatchingItem{
			ItemID:        r.ItemID,
			PositionTicks: r.PositionTicks.Int64,
			Title:         r.Title,
			Type:          r.Type,
			DurationTicks: r.DurationTicks.Int64,
			ParentID:      r.ParentID,
			Container:     r.Container,
			SeasonNumber:  ptrInt(int64(r.SeasonNumber)),
			EpisodeNumber: ptrInt(int64(r.EpisodeNumber)),
			SeriesID:      r.SeriesID,
			SeriesTitle:   r.SeriesTitle,
			Year:          int(r.Year),
			SeriesYear:    int(r.SeriesYear),
		}
		if r.LastPlayedAt.Valid {
			item.LastPlayedAt = &r.LastPlayedAt.Time
		}
		out[i] = item
	}
	return out
}

func continueWatchingFromPgRows(rows []sqlc_pg.ContinueWatchingRow) []*librarymodel.ContinueWatchingItem {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*librarymodel.ContinueWatchingItem, len(rows))
	for i, r := range rows {
		item := &librarymodel.ContinueWatchingItem{
			ItemID:        r.ItemID,
			PositionTicks: r.PositionTicks.Int64,
			Title:         r.Title,
			Type:          r.Type,
			DurationTicks: r.DurationTicks.Int64,
			ParentID:      r.ParentID,
			Container:     r.Container,
			SeasonNumber:  ptrInt(int64(r.SeasonNumber)),
			EpisodeNumber: ptrInt(int64(r.EpisodeNumber)),
			SeriesID:      r.SeriesID,
			SeriesTitle:   r.SeriesTitle,
			Year:          int(r.Year),
			SeriesYear:    int(r.SeriesYear),
		}
		if r.LastPlayedAt.Valid {
			item.LastPlayedAt = &r.LastPlayedAt.Time
		}
		out[i] = item
	}
	return out
}

func favoritesFromSqliteRows(rows []sqlc.ListFavoritesRow) []*librarymodel.FavoriteItem {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*librarymodel.FavoriteItem, len(rows))
	for i, r := range rows {
		out[i] = &librarymodel.FavoriteItem{
			ItemID:        r.ItemID,
			FavoritedAt:   r.UpdatedAt,
			Title:         r.Title,
			Type:          r.Type,
			Year:          int(r.Year.Int64),
			DurationTicks: r.DurationTicks.Int64,
		}
	}
	return out
}

func favoritesFromPgRows(rows []sqlc_pg.ListFavoritesRow) []*librarymodel.FavoriteItem {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*librarymodel.FavoriteItem, len(rows))
	for i, r := range rows {
		out[i] = &librarymodel.FavoriteItem{
			ItemID:        r.ItemID,
			FavoritedAt:   r.UpdatedAt,
			Title:         r.Title,
			Type:          r.Type,
			Year:          int(r.Year.Int32),
			DurationTicks: r.DurationTicks.Int64,
		}
	}
	return out
}

func ptrInt(v int64) *int {
	n := int(v)
	return &n
}
