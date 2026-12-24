package db

import (
	"context"
	"fmt"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// sqlHeroPicks: películas y series que el usuario no ha empezado. Los tres %s
// son lo propio de cada grupo de la portada de Inicio: JOIN, WHERE y orden.
var sqlHeroPicks = `
WITH ` + startedCTE + `
SELECT
	i.id, i.type, i.title, COALESCE(i.original_title, ''), CAST(i.year AS BIGINT) AS year,
	i.community_rating, i.library_id, COALESCE(i.content_rating, '') AS content_rating,
	NULL AS matched_genres, 0 AS rank
FROM items i
%s
WHERE i.is_available
  AND i.type IN ('movie', 'series')
  AND i.id NOT IN (SELECT id FROM started)
  %s
  AND ` + visibleTo + `
ORDER BY %s
LIMIT ?`

const byRating = `COALESCE(i.community_rating, 0) DESC, i.added_at DESC`

// RecentlyAdded: lo añadido desde `since`, los estrenos primero.
func (r *HomeRepository) RecentlyAdded(ctx context.Context, userID string, since time.Time, limit int) ([]librarymodel.HomeRecommendation, error) {
	query := fmt.Sprintf(sqlHeroPicks, "", "AND i.added_at >= ?", "COALESCE(i.year, 0) DESC, i.added_at DESC")
	return r.queryPicks(ctx, query, userID, since.UTC(), userID, limit)
}

// PopularWithOthers: lo que han visto desde `since` los demás, por número de
// personas. Contando al propio usuario, en una casa pequeña sería su historial.
func (r *HomeRepository) PopularWithOthers(ctx context.Context, userID string, since time.Time, limit int) ([]librarymodel.HomeRecommendation, error) {
	query := fmt.Sprintf(sqlHeroPicks, `JOIN (
	SELECT title_id, COUNT(DISTINCT user_id) AS viewers
	FROM (
		SELECT ud.user_id, `+titleOf+` AS title_id
		FROM user_data ud
		JOIN items i ON i.id = ud.item_id
		WHERE ud.last_played_at >= ? AND ud.user_id <> ?
	) plays
	GROUP BY title_id
) others ON others.title_id = i.id`, "", "others.viewers DESC, "+byRating)
	return r.queryPicks(ctx, query, userID, since.UTC(), userID, userID, limit)
}

// TopRated: lo mejor valorado. Rellena la portada de quien aún no ha visto nada.
func (r *HomeRepository) TopRated(ctx context.Context, userID string, limit int) ([]librarymodel.HomeRecommendation, error) {
	return r.queryPicks(ctx, fmt.Sprintf(sqlHeroPicks, "", "", byRating), userID, userID, limit)
}
