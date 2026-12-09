package db

import (
	"database/sql"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	librarymodel "hubplay/internal/library/model"
)

func nullableFloat64Ptr(f *float64) sql.NullFloat64 {
	if f == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *f, Valid: true}
}

// nullableIntPtrInt32 is the postgres counterpart to nullableIntPtr —
// season_number / episode_number are INTEGER in postgres, sqlc maps
// that to NullInt32.
func nullableIntPtrInt32(p *int) sql.NullInt32 {
	if p == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: int32(*p), Valid: true}
}

// itemFromSqliteModel maps a sqlc.Item (SQLite, INTEGER → NullInt64)
// into the domain librarymodel.Item. The pg counterpart (itemFromPgGetByIDRow)
// mirrors this with NullInt32 for the int-sized columns.
func itemFromSqliteModel(r sqlc.Item) librarymodel.Item {
	item := librarymodel.Item{
		ID:            r.ID,
		LibraryID:     r.LibraryID,
		ParentID:      r.ParentID.String,
		Type:          r.Type,
		Title:         r.Title,
		SortTitle:     r.SortTitle,
		OriginalTitle: r.OriginalTitle.String,
		Year:          int(r.Year.Int64),
		Path:          r.Path.String,
		Size:          r.Size.Int64,
		DurationTicks: r.DurationTicks.Int64,
		Container:     r.Container.String,
		Fingerprint:   r.Fingerprint.String,
		ContentRating: r.ContentRating.String,
		AddedAt:       r.AddedAt,
		UpdatedAt:     r.UpdatedAt,
		IsAvailable:   r.IsAvailable,
	}
	if r.SeasonNumber.Valid {
		v := int(r.SeasonNumber.Int64)
		item.SeasonNumber = &v
	}
	if r.EpisodeNumber.Valid {
		v := int(r.EpisodeNumber.Int64)
		item.EpisodeNumber = &v
	}
	if r.CommunityRating.Valid {
		item.CommunityRating = &r.CommunityRating.Float64
	}
	if r.PremiereDate.Valid {
		item.PremiereDate = &r.PremiereDate.Time
	}
	return item
}

// itemFromPgGetByIDRow / itemFromPgByPathRow / itemFromPgChildrenRows —
// pg-side counterparts. INTEGER columns come back as NullInt32, BIGINT
// columns as NullInt64. Boolean is_available is a real BOOLEAN.
func itemFromPgGetByIDRow(r sqlc_pg.GetItemByIDRow) librarymodel.Item {
	item := librarymodel.Item{
		ID:            r.ID,
		LibraryID:     r.LibraryID,
		ParentID:      r.ParentID.String,
		Type:          r.Type,
		Title:         r.Title,
		SortTitle:     r.SortTitle,
		OriginalTitle: r.OriginalTitle.String,
		Year:          int(r.Year.Int32),
		Path:          r.Path.String,
		Size:          r.Size.Int64,
		DurationTicks: r.DurationTicks.Int64,
		Container:     r.Container.String,
		Fingerprint:   r.Fingerprint.String,
		ContentRating: r.ContentRating.String,
		AddedAt:       r.AddedAt,
		UpdatedAt:     r.UpdatedAt,
		IsAvailable:   r.IsAvailable,
	}
	if r.SeasonNumber.Valid {
		v := int(r.SeasonNumber.Int32)
		item.SeasonNumber = &v
	}
	if r.EpisodeNumber.Valid {
		v := int(r.EpisodeNumber.Int32)
		item.EpisodeNumber = &v
	}
	if r.CommunityRating.Valid {
		item.CommunityRating = &r.CommunityRating.Float64
	}
	if r.PremiereDate.Valid {
		item.PremiereDate = &r.PremiereDate.Time
	}
	return item
}

func itemFromPgByPathRow(r sqlc_pg.GetItemByPathRow) librarymodel.Item {
	// Structural cast — both rows share the same column projection.
	return itemFromPgGetByIDRow(sqlc_pg.GetItemByIDRow(r))
}

func itemFromSqliteChildRow(r sqlc.GetItemChildrenRow) librarymodel.Item {
	item := librarymodel.Item{
		ID:            r.ID,
		LibraryID:     r.LibraryID,
		ParentID:      r.ParentID.String,
		Type:          r.Type,
		Title:         r.Title,
		SortTitle:     r.SortTitle,
		OriginalTitle: r.OriginalTitle.String,
		Year:          int(r.Year.Int64),
		Path:          r.Path.String,
		Size:          r.Size.Int64,
		DurationTicks: r.DurationTicks.Int64,
		Container:     r.Container.String,
		AddedAt:       r.AddedAt,
		UpdatedAt:     r.UpdatedAt,
		IsAvailable:   r.IsAvailable,
	}
	if r.SeasonNumber.Valid {
		v := int(r.SeasonNumber.Int64)
		item.SeasonNumber = &v
	}
	if r.EpisodeNumber.Valid {
		v := int(r.EpisodeNumber.Int64)
		item.EpisodeNumber = &v
	}
	if r.CommunityRating.Valid {
		item.CommunityRating = &r.CommunityRating.Float64
	}
	return item
}

func itemFromPgChildRow(r sqlc_pg.GetItemChildrenRow) librarymodel.Item {
	item := librarymodel.Item{
		ID:            r.ID,
		LibraryID:     r.LibraryID,
		ParentID:      r.ParentID.String,
		Type:          r.Type,
		Title:         r.Title,
		SortTitle:     r.SortTitle,
		OriginalTitle: r.OriginalTitle.String,
		Year:          int(r.Year.Int32),
		Path:          r.Path.String,
		Size:          r.Size.Int64,
		DurationTicks: r.DurationTicks.Int64,
		Container:     r.Container.String,
		AddedAt:       r.AddedAt,
		UpdatedAt:     r.UpdatedAt,
		IsAvailable:   r.IsAvailable,
	}
	if r.SeasonNumber.Valid {
		v := int(r.SeasonNumber.Int32)
		item.SeasonNumber = &v
	}
	if r.EpisodeNumber.Valid {
		v := int(r.EpisodeNumber.Int32)
		item.EpisodeNumber = &v
	}
	if r.CommunityRating.Valid {
		item.CommunityRating = &r.CommunityRating.Float64
	}
	return item
}

func itemsFromSqliteChildrenRows(rows []sqlc.GetItemChildrenRow) []*librarymodel.Item {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*librarymodel.Item, len(rows))
	for i, row := range rows {
		item := itemFromSqliteChildRow(row)
		out[i] = &item
	}
	return out
}

func itemsFromPgChildrenRows(rows []sqlc_pg.GetItemChildrenRow) []*librarymodel.Item {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*librarymodel.Item, len(rows))
	for i, row := range rows {
		item := itemFromPgChildRow(row)
		out[i] = &item
	}
	return out
}
