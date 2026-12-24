package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// ActivityRepository responde qué se ha visto cada día, para el panel de
// administración. No hay registro de reproducciones: sale de `user_data`, que
// guarda la última vez y la posición de cada (usuario, título), así que volver
// a ver algo mueve su día en vez de sumar otro.
type ActivityRepository struct {
	db            *sql.DB
	dailyWatchSQL string
}

// NewActivityRepository escribe la consulta en el dialecto de la BD. El día
// (UTC) se saca distinto: SQLite guarda la fecha como texto con " +0000 UTC"
// al final, que strftime no entiende.
func NewActivityRepository(driver string, database *sql.DB) *ActivityRepository {
	dayExpr := "SUBSTR(ud.last_played_at, 1, 10)"
	if IsPostgres(driver) {
		dayExpr = "TO_CHAR(ud.last_played_at, 'YYYY-MM-DD')"
	}
	// Terminar un vídeo pone la posición a cero: visto y sin posición cuenta
	// entero. Los episodios se agrupan en su serie.
	return &ActivityRepository{db: database, dailyWatchSQL: rewritePlaceholders(driver, fmt.Sprintf(`
		WITH plays AS (
			SELECT
				%s AS day,
				CASE
					WHEN i.type = 'episode' AND i.parent_id IS NOT NULL
						THEN COALESCE(
							(SELECT s.parent_id FROM items s WHERE s.id = i.parent_id),
							i.parent_id
						)
					ELSE i.id
				END AS title_id,
				CASE
					WHEN ud.position_ticks > i.duration_ticks
						OR (ud.completed AND ud.position_ticks = 0)
						THEN i.duration_ticks / 600000000
					ELSE ud.position_ticks / 600000000
				END AS minutes
			FROM user_data ud
			JOIN items i ON i.id = ud.item_id
			WHERE ud.last_played_at >= ?
		)
		SELECT p.day, i.id, i.type, i.title, i.is_available,
			CAST(COALESCE(SUM(p.minutes), 0) AS BIGINT) AS watched, COUNT(*)
		FROM plays p
		JOIN items i ON i.id = p.title_id
		GROUP BY p.day, i.id, i.type, i.title, i.is_available
		ORDER BY p.day, watched DESC, i.title`, dayExpr))}
}

// DailyWatchActivity devuelve lo visto desde `cutoff`, por día y título, con
// lo más visto de cada día primero. Los días sin nada no salen.
func (r *ActivityRepository) DailyWatchActivity(ctx context.Context, cutoff time.Time) ([]librarymodel.DailyWatchRow, error) {
	rows, err := r.db.QueryContext(ctx, r.dailyWatchSQL, cutoff)
	if err != nil {
		return nil, fmt.Errorf("daily watch activity: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	out := []librarymodel.DailyWatchRow{}
	for rows.Next() {
		var w librarymodel.DailyWatchRow
		if err := rows.Scan(&w.Date, &w.ItemID, &w.Type, &w.Title, &w.Available, &w.Minutes, &w.Sessions); err != nil {
			return nil, fmt.Errorf("scan daily watch row: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
