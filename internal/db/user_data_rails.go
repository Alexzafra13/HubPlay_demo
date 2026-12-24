package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// Los raíles personales: Seguir viendo, favoritos y A continuación. SQL a
// mano por visibleTo: quitar el acceso a una biblioteca los vacía también.

// AbandonedAfter: a los 30 días sin tocar algo que iba por menos de la
// mitad se da por abandonado y sale de Seguir viendo.
var AbandonedAfter = 30 * 24 * time.Hour

// Fuera lo que va por el 90 % o más (acabado) y lo abandonado. Sin duración
// conocida no se puede saber, así que se queda.
var sqlContinueWatching = `
SELECT i.id, COALESCE(ud.position_ticks, 0), ud.last_played_at,
       i.title, i.type, COALESCE(i.duration_ticks, 0), COALESCE(i.parent_id, ''),
       COALESCE(i.container, ''), COALESCE(i.season_number, 0), COALESCE(i.episode_number, 0),
       COALESCE(season.parent_id, ''), COALESCE(series.title, ''),
       COALESCE(i.year, 0), COALESCE(series.year, 0)
FROM user_data ud
JOIN items i ON i.id = ud.item_id
LEFT JOIN items season ON season.id = i.parent_id
LEFT JOIN items series ON series.id = season.parent_id
WHERE ud.user_id = ? AND NOT ud.completed AND ud.position_ticks > 0
  AND i.is_available
  AND NOT (i.duration_ticks > 0 AND ud.position_ticks * 100 >= i.duration_ticks * 90)
  AND ud.last_played_at IS NOT NULL
  AND (ud.last_played_at >= ? OR i.duration_ticks = 0 OR ud.position_ticks * 2 >= i.duration_ticks)
  AND ` + visibleTo + `
ORDER BY ud.last_played_at DESC
LIMIT ?`

// ContinueWatching devuelve lo empezado y sin acabar, lo último primero.
func (r *UserDataRepository) ContinueWatching(ctx context.Context, userID string, limit int) ([]*librarymodel.ContinueWatchingItem, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(), sqlContinueWatching),
		userID, timeNow().UTC().Add(-AbandonedAfter), userID, limit)
	if err != nil {
		return nil, fmt.Errorf("continue watching: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var items []*librarymodel.ContinueWatchingItem
	for rows.Next() {
		var it librarymodel.ContinueWatchingItem
		var season, episode int
		if err := rows.Scan(&it.ItemID, &it.PositionTicks, &it.LastPlayedAt,
			&it.Title, &it.Type, &it.DurationTicks, &it.ParentID,
			&it.Container, &season, &episode,
			&it.SeriesID, &it.SeriesTitle, &it.Year, &it.SeriesYear); err != nil {
			return nil, fmt.Errorf("scan continue watching: %w", err)
		}
		it.SeasonNumber, it.EpisodeNumber = &season, &episode
		items = append(items, &it)
	}
	return items, rows.Err()
}

var sqlFavorites = `
SELECT i.id, ud.updated_at, i.title, i.type, COALESCE(i.year, 0), COALESCE(i.duration_ticks, 0)
FROM user_data ud
JOIN items i ON i.id = ud.item_id
WHERE ud.user_id = ? AND ud.is_favorite
  AND i.is_available
  AND ` + visibleTo + `
ORDER BY ud.updated_at DESC
LIMIT ? OFFSET ?`

// Favorites devuelve los favoritos, el último marcado primero.
func (r *UserDataRepository) Favorites(ctx context.Context, userID string, limit, offset int) ([]*librarymodel.FavoriteItem, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(), sqlFavorites), userID, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("favorites: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var items []*librarymodel.FavoriteItem
	for rows.Next() {
		var it librarymodel.FavoriteItem
		if err := rows.Scan(&it.ItemID, &it.FavoritedAt, &it.Title, &it.Type, &it.Year, &it.DurationTicks); err != nil {
			return nil, fmt.Errorf("scan favorite: %w", err)
		}
		items = append(items, &it)
	}
	return items, rows.Err()
}

// Los booleanos van sin `= 1` para que valga en los dos dialectos.
var sqlNextUp = `
WITH episodes AS (
  SELECT e.id, e.title, e.season_number, e.episode_number, e.duration_ticks,
         e.is_available, season.parent_id AS series_id,
         COALESCE(e.season_number, 0) * 10000 + COALESCE(e.episode_number, 0) AS ord
  FROM items e
  JOIN items season ON season.id = e.parent_id
  WHERE e.type = 'episode' AND season.parent_id IS NOT NULL
),
last_watched AS (
  SELECT e.series_id, MAX(ud.last_played_at) AS last_played_at, MAX(e.ord) AS ord
  FROM user_data ud
  JOIN episodes e ON e.id = ud.item_id
  WHERE ud.user_id = ? AND ud.completed
  GROUP BY e.series_id
),
candidates AS (
  SELECT e.*, lw.last_played_at,
         ROW_NUMBER() OVER (PARTITION BY e.series_id ORDER BY e.ord, e.id) AS pos
  FROM last_watched lw
  JOIN episodes e ON e.series_id = lw.series_id AND e.ord > lw.ord AND e.is_available
)
SELECT c.id, c.title, c.season_number, c.episode_number, c.duration_ticks, i.title, c.series_id, c.last_played_at
FROM candidates c
JOIN items i ON i.id = c.series_id
WHERE c.pos = 1 AND ` + visibleTo + `
ORDER BY c.last_played_at DESC
LIMIT ?`

// NextUp devuelve, por cada serie empezada, el primer episodio posterior al
// último visto.
func (r *UserDataRepository) NextUp(ctx context.Context, userID string, limit int) ([]*librarymodel.NextUpItem, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(), sqlNextUp), userID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("next up: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var items []*librarymodel.NextUpItem
	for rows.Next() {
		var it librarymodel.NextUpItem
		var season, episode sql.NullInt64
		var lastPlayed any // MAX() pierde el tipo de la columna en SQLite
		if err := rows.Scan(&it.EpisodeID, &it.EpisodeTitle, &season, &episode,
			&it.DurationTicks, &it.SeriesTitle, &it.SeriesID, &lastPlayed); err != nil {
			return nil, fmt.Errorf("scan next up: %w", err)
		}
		if it.LastPlayedAt, err = coerceSQLiteTime(lastPlayed); err != nil {
			return nil, fmt.Errorf("next up last_played_at: %w", err)
		}
		it.SeasonNumber, it.EpisodeNumber = nullIntPtr(season), nullIntPtr(episode)
		items = append(items, &it)
	}
	return items, rows.Err()
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}
