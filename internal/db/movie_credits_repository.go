package db

import (
	"context"
	"database/sql"
	"fmt"
)

// MovieCreditsRepository: dónde empiezan los créditos de cada película
// (068). Raw SQL, como hubtv: tres consultas.
type MovieCreditsRepository struct {
	db     *sql.DB
	driver string
}

func NewMovieCreditsRepository(driver string, database *sql.DB) *MovieCreditsRepository {
	return &MovieCreditsRepository{db: database, driver: driver}
}

// Put guarda lo encontrado en el fichero de ese tamaño (0 = no tiene).
func (r *MovieCreditsRepository) Put(ctx context.Context, itemID string, fileSize, startTicks int64) error {
	_, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`INSERT INTO movie_credits (item_id, file_size, start_ticks) VALUES (?, ?, ?)
		ON CONFLICT (item_id) DO UPDATE SET file_size = excluded.file_size, start_ticks = excluded.start_ticks`),
		itemID, fileSize, startTicks)
	if err != nil {
		return fmt.Errorf("put movie credits: %w", err)
	}
	return nil
}

// Analyzed: las películas ya miradas, con el tamaño que tenía el fichero.
func (r *MovieCreditsRepository) Analyzed(ctx context.Context) (map[string]int64, error) {
	return r.byItem(ctx, `SELECT item_id, file_size FROM movie_credits`)
}

// Starts: dónde empiezan los créditos (ticks) en las que se encontraron.
func (r *MovieCreditsRepository) Starts(ctx context.Context) (map[string]int64, error) {
	return r.byItem(ctx, `SELECT item_id, start_ticks FROM movie_credits WHERE start_ticks > 0`)
}

func (r *MovieCreditsRepository) byItem(ctx context.Context, query string) (map[string]int64, error) {
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list movie credits: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("scan movie credits: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}
