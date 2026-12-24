package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// ActivityRepository guarda y resume cuánto ve cada persona al día
// (watch_log), para el panel de administración.
type ActivityRepository struct {
	db            *sql.DB
	addSQL        string
	dailyWatchSQL string
	pruneSQL      string
}

func NewActivityRepository(driver string, database *sql.DB) *ActivityRepository {
	return &ActivityRepository{
		db: database,
		// Desde users: lo que pide un servidor amigo ("peer:<id>") no es de
		// nadie de aquí y no se guarda.
		addSQL: rewritePlaceholders(driver, `
			INSERT INTO watch_log (user_id, day, kind, media_id, title, poster_url, seconds)
			SELECT id, CAST(? AS TEXT), CAST(? AS TEXT), CAST(? AS TEXT), CAST(? AS TEXT), CAST(? AS TEXT), CAST(? AS BIGINT)
			FROM users WHERE id = ?
			ON CONFLICT (user_id, day, kind, media_id) DO UPDATE SET
				title = excluded.title,
				poster_url = excluded.poster_url,
				seconds = watch_log.seconds + excluded.seconds`),
		// Los episodios se agrupan en su serie; los de un amigo, por el nombre.
		dailyWatchSQL: rewritePlaceholders(driver, `
			WITH plays AS (
				SELECT w.day, w.user_id, w.kind, w.title, w.poster_url, w.seconds,
					CASE
						WHEN w.kind = 'peer' THEN w.title
						WHEN i.type = 'episode' AND i.parent_id IS NOT NULL
							THEN COALESCE(
								(SELECT s.parent_id FROM items s WHERE s.id = i.parent_id),
								i.parent_id
							)
						ELSE w.media_id
					END AS title_id
				FROM watch_log w
				LEFT JOIN items i ON w.kind = 'item' AND i.id = w.media_id
				WHERE w.day >= ?
			), logos AS (
				SELECT name, MIN(id) AS channel_id
				FROM channels
				WHERE logo_url <> '' AND name IN (SELECT title_id FROM plays WHERE kind = 'channel')
				GROUP BY name
			)
			SELECT p.day, p.user_id, p.kind, p.title_id,
				COALESCE(MAX(i.type), ''),
				CASE
					WHEN p.kind = 'item' THEN COALESCE(MAX(CASE WHEN i.is_available THEN i.title END), '')
					ELSE MAX(p.title)
				END,
				COALESCE('/api/v1/channels/' || MAX(l.channel_id) || '/logo', MAX(p.poster_url)),
				CAST(SUM(p.seconds) AS BIGINT),
				SUM(CASE WHEN p.kind <> 'channel' AND p.seconds >= 60 THEN 1 ELSE 0 END)
			FROM plays p
			LEFT JOIN items i ON p.kind = 'item' AND i.id = p.title_id
			LEFT JOIN logos l ON p.kind = 'channel' AND l.name = p.title_id
			GROUP BY p.day, p.user_id, p.kind, p.title_id
			ORDER BY p.day, p.title_id, p.user_id`),
		pruneSQL: rewritePlaceholders(driver, `DELETE FROM watch_log WHERE day < ?`),
	}
}

// AddWatchTime suma lo visto al día de `at`.
func (r *ActivityRepository) AddWatchTime(ctx context.Context, at time.Time, rows []librarymodel.WatchedTime) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("add watch time: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	day := watchDay(at)
	for _, w := range rows {
		if _, err := tx.ExecContext(ctx, r.addSQL, day, w.Kind, w.MediaID, w.Title, w.PosterURL, w.Seconds, w.UserID); err != nil {
			return fmt.Errorf("add watch time: %w", err)
		}
	}
	return tx.Commit()
}

// DailyWatchActivity devuelve lo visto desde el día de `since`, una fila por
// día, persona y título.
func (r *ActivityRepository) DailyWatchActivity(ctx context.Context, since time.Time) ([]librarymodel.DailyWatchRow, error) {
	rows, err := r.db.QueryContext(ctx, r.dailyWatchSQL, watchDay(since))
	if err != nil {
		return nil, fmt.Errorf("daily watch activity: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	out := []librarymodel.DailyWatchRow{}
	for rows.Next() {
		var w librarymodel.DailyWatchRow
		if err := rows.Scan(&w.Date, &w.UserID, &w.Kind, &w.TitleID, &w.Type, &w.Title, &w.PosterURL, &w.Seconds, &w.Videos); err != nil {
			return nil, fmt.Errorf("scan daily watch row: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// PruneWatchLogBefore borra los días anteriores al de `cutoff`.
func (r *ActivityRepository) PruneWatchLogBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, r.pruneSQL, watchDay(cutoff))
	if err != nil {
		return 0, fmt.Errorf("prune watch log: %w", err)
	}
	return res.RowsAffected()
}

func watchDay(t time.Time) string { return t.UTC().Format(time.DateOnly) }
