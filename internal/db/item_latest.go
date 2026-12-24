package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// LatestItems returns the most recently added items.
// Uses raw SQL because of dynamic WHERE clauses.
func (r *ItemRepository) LatestItems(ctx context.Context, libraryID string, itemType string, limit int, allowedRatings ...string) ([]*librarymodel.Item, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	// `is_available` (sin `= 1`) — truthy en SQLite (INTEGER) y Postgres (BOOLEAN).
	conds := []string{"is_available"}
	args := []any{}
	if libraryID != "" {
		conds = append(conds, "library_id = ?")
		args = append(args, libraryID)
	}
	if itemType != "" {
		conds = append(conds, "type = ?")
		args = append(args, itemType)
	}
	if len(allowedRatings) > 0 {
		// Mismo gate content_rating que List(); los rails "Reciente
		// en X" respetan el cap de contenido del perfil.
		conds = append(conds, "content_rating IS NOT NULL AND content_rating IN ("+sqlPlaceholders(len(allowedRatings))+")")
		for _, v := range allowedRatings {
			args = append(args, v)
		}
	}
	where := "WHERE " + strings.Join(conds, " AND ")
	args = append(args, limit)

	query := rewritePlaceholders(r.driver(), fmt.Sprintf(
		`SELECT id, library_id, parent_id, type, title, sort_title, year, path,
		        duration_ticks, container, added_at, is_available
		 FROM items %s ORDER BY added_at DESC LIMIT ?`, where,
	))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("latest items: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	pg := !r.useSQLite()
	var items []*librarymodel.Item
	for rows.Next() {
		item := &librarymodel.Item{}
		var parentID, path, container sql.NullString
		// Year column is INTEGER in both schemas — sqlc maps it to
		// NullInt64 on SQLite, NullInt32 on Postgres. We don't go
		// through sqlc here, so scan into the dialect's native size
		// and project to int.
		if pg {
			var year sql.NullInt32
			if err := rows.Scan(&item.ID, &item.LibraryID, &parentID, &item.Type, &item.Title,
				&item.SortTitle, &year, &path, &item.DurationTicks, &container,
				&item.AddedAt, &item.IsAvailable); err != nil {
				return nil, fmt.Errorf("scan latest item: %w", err)
			}
			if year.Valid {
				item.Year = int(year.Int32)
			}
		} else {
			var year sql.NullInt64
			if err := rows.Scan(&item.ID, &item.LibraryID, &parentID, &item.Type, &item.Title,
				&item.SortTitle, &year, &path, &item.DurationTicks, &container,
				&item.AddedAt, &item.IsAvailable); err != nil {
				return nil, fmt.Errorf("scan latest item: %w", err)
			}
			if year.Valid {
				item.Year = int(year.Int64)
			}
		}
		item.ParentID = parentID.String
		item.Path = path.String
		item.Container = container.String
		items = append(items, item)
	}
	return items, rows.Err()
}

// LatestTitles devuelve series (y películas, con f.Movies) por lo último que
// ha pasado en ellas: una serie sube cuando llega un episodio nuevo y sale
// una sola vez, así que una temporada entera no tapa las películas. Con
// cuántos episodios se han añadido en 14 días ("+N nuevos episodios").
//
// SUM(CASE) y no FILTER, que SQLite no tiene. El árbol serie → temporada →
// episodio es fijo: bastan dos JOIN, sin CTE recursiva.
func (r *ItemRepository) LatestTitles(ctx context.Context, f librarymodel.LatestTitlesFilter) ([]*librarymodel.LatestTitle, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 50)

	where, whereArgs := "", []any{}
	in := func(col string, values []string) {
		if len(values) == 0 {
			return
		}
		where += " AND s." + col + " IN (" + sqlPlaceholders(len(values)) + ")"
		for _, v := range values {
			whereArgs = append(whereArgs, v)
		}
	}
	in("library_id", f.LibraryIDs)
	in("content_rating", f.Ratings)

	args := append([]any{timeNow().UTC().Add(-14 * 24 * time.Hour)}, whereArgs...)
	movies := ""
	if f.Movies {
		movies = fmt.Sprintf(`
			UNION ALL
			SELECT * FROM (
				SELECT s.id AS title_id, s.added_at AS latest_at, 0 AS new_count
				FROM items s
				WHERE s.type = 'movie' AND s.is_available%s
				ORDER BY s.added_at DESC LIMIT ?
			) movies`, where)
		args = append(append(args, whereArgs...), limit)
	}
	args = append(args, limit)

	query := rewritePlaceholders(r.driver(), fmt.Sprintf(`
		WITH activity AS (
			SELECT
				s.id AS title_id,
				MAX(COALESCE(e.added_at, s.added_at)) AS latest_at,
				SUM(CASE WHEN e.added_at IS NOT NULL AND e.added_at >= ? THEN 1 ELSE 0 END) AS new_count
			FROM items s
			LEFT JOIN items season ON season.parent_id = s.id AND season.type = 'season'
			LEFT JOIN items e ON e.parent_id = season.id
			                 AND e.type = 'episode'
			                 AND e.is_available
			WHERE s.type = 'series'
			  AND s.is_available%s
			GROUP BY s.id%s
		)
		SELECT s.id, s.library_id, s.parent_id, s.type, s.title, s.sort_title, s.year, s.path,
		       s.duration_ticks, s.container, s.added_at, s.is_available,
		       a.latest_at, a.new_count
		FROM activity a
		JOIN items s ON s.id = a.title_id
		ORDER BY a.latest_at DESC, s.added_at DESC, s.id
		LIMIT ?`, where, movies))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("latest titles: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	pg := !r.useSQLite()
	var out []*librarymodel.LatestTitle
	for rows.Next() {
		row := &librarymodel.LatestTitle{}
		var parentID, path, container sql.NullString
		var latestAtRaw any
		var newCount sql.NullInt64
		// Same Year-column dialect split as LatestItems.
		if pg {
			var year sql.NullInt32
			if err := rows.Scan(
				&row.ID, &row.LibraryID, &parentID, &row.Type, &row.Title, &row.SortTitle,
				&year, &path, &row.DurationTicks, &container, &row.AddedAt, &row.IsAvailable,
				&latestAtRaw, &newCount,
			); err != nil {
				return nil, fmt.Errorf("scan latest title: %w", err)
			}
			if year.Valid {
				row.Year = int(year.Int32)
			}
		} else {
			var year sql.NullInt64
			if err := rows.Scan(
				&row.ID, &row.LibraryID, &parentID, &row.Type, &row.Title, &row.SortTitle,
				&year, &path, &row.DurationTicks, &container, &row.AddedAt, &row.IsAvailable,
				&latestAtRaw, &newCount,
			); err != nil {
				return nil, fmt.Errorf("scan latest title: %w", err)
			}
			if year.Valid {
				row.Year = int(year.Int64)
			}
		}
		row.ParentID = parentID.String
		row.Path = path.String
		row.Container = container.String
		// The MAX() over a heterogeneous column comes back as the
		// driver's any. coerceSQLiteTime handles the prod-legacy
		// "+0200 CEST m=+..." monotonic-clock shape too, same path
		// the trending rail already trusts. Pgx returns time.Time
		// directly — coerceSQLiteTime's `time.Time` case path
		// passes that straight through.
		t, err := coerceSQLiteTime(latestAtRaw)
		if err != nil {
			return nil, fmt.Errorf("parse latest_activity_at: %w", err)
		}
		row.LatestActivityAt = t
		row.NewEpisodesCount = int(newCount.Int64)
		out = append(out, row)
	}
	return out, rows.Err()
}
