package db

import (
	"context"
	"fmt"
	"slices"
	"strings"

	librarymodel "hubplay/internal/library/model"
)

// visibleTo es la regla de qué items (alias `i`) ve un usuario: los de sus
// bibliotecas (un perfil hereda las del titular; un admin, todas) que no
// pasen de su edad máxima. Lleva un `?`: el id del usuario. Toda consulta
// que junte items de varias bibliotecas tiene que incluirla.
//
// Temporadas y episodios no traen edad propia: cuenta la de su serie.
var visibleTo = `EXISTS (
	SELECT 1 FROM users viewer
	WHERE viewer.id = ?
	  AND (viewer.role = 'admin' OR EXISTS (
		SELECT 1 FROM library_access la
		WHERE la.library_id = i.library_id
		  AND la.user_id = COALESCE(viewer.parent_user_id, viewer.id)
	  ))
	  AND ` + ratingRankSQL("viewer.max_content_rating", noRatingCap, noRatingCap) + ` >= ` +
	ratingRankSQL(`COALESCE(
		NULLIF(i.content_rating, ''),
		(SELECT COALESCE(NULLIF(p.content_rating, ''), g.content_rating)
		 FROM items p LEFT JOIN items g ON g.id = p.parent_id
		 WHERE p.id = i.parent_id))`, unratedRank, librarymodel.ContentRatingRank("otra")) + `
)`

// Mismo criterio que librarymodel.AllowedRating: sin tope (o con uno
// desconocido) pasa todo, y lo no clasificado solo pasa sin tope.
const (
	noRatingCap = 99
	unratedRank = 98
)

// ratingRankSQL traduce una calificación a su nivel, con los mismos valores
// que librarymodel.
func ratingRankSQL(expr string, empty, unknown int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "(CASE COALESCE(%s, '') WHEN '' THEN %d", expr, empty)
	for _, rating := range slices.Sorted(slices.Values(librarymodel.AllowedRatingsAtMost("NC-17"))) {
		fmt.Fprintf(&b, " WHEN '%s' THEN %d", rating, librarymodel.ContentRatingRank(rating))
	}
	fmt.Fprintf(&b, " ELSE %d END)", unknown)
	return b.String()
}

// VisibleItems devuelve cuáles de esos items puede ver el usuario.
func (r *LibraryRepository) VisibleItems(ctx context.Context, userID string, itemIDs []string) (map[string]bool, error) {
	visible := make(map[string]bool, len(itemIDs))
	if len(itemIDs) == 0 {
		return visible, nil
	}
	driver := DriverSQLite
	if !r.useSQLite() {
		driver = DriverPostgres
	}
	args := make([]any, 0, len(itemIDs)+1)
	for _, id := range itemIDs {
		args = append(args, id)
	}
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(driver,
		`SELECT i.id FROM items i WHERE i.id IN (`+sqlPlaceholders(len(itemIDs))+`) AND `+visibleTo),
		append(args, userID)...)
	if err != nil {
		return nil, fmt.Errorf("visible items: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan visible item: %w", err)
		}
		visible[id] = true
	}
	return visible, rows.Err()
}
