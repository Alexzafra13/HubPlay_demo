package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// OnlineProgressRepository: por dónde va cada usuario en lo que ve online
// (064). Raw SQL, como stream_addons: cuatro consultas.
type OnlineProgressRepository struct {
	db     *sql.DB
	driver string
}

func NewOnlineProgressRepository(driver string, database *sql.DB) *OnlineProgressRepository {
	return &OnlineProgressRepository{db: database, driver: driver}
}

type OnlineProgressRow struct {
	UserID       string
	Type         string
	TitleID      string
	EpisodeID    string
	EpisodeLabel string
	Title        string
	PosterURL    string
	BackdropURL  string
	Position     float64 // segundos
	Duration     float64
	BingeGroup   string
	UpdatedAt    time.Time
}

const onlineProgressCols = `user_id, type, title_id, episode_id, episode_label, title, poster_url,
	backdrop_url, position_s, duration_s, binge_group, updated_at`

// Upsert guarda el punto (una fila por título).
func (r *OnlineProgressRepository) Upsert(ctx context.Context, p OnlineProgressRow) error {
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = timeNow().UTC()
	}
	_, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver, `INSERT INTO online_progress (`+onlineProgressCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, type, title_id) DO UPDATE SET
			episode_id = excluded.episode_id, episode_label = excluded.episode_label,
			title = excluded.title, poster_url = excluded.poster_url, backdrop_url = excluded.backdrop_url,
			position_s = excluded.position_s, duration_s = excluded.duration_s,
			binge_group = excluded.binge_group, updated_at = excluded.updated_at`),
		p.UserID, p.Type, p.TitleID, p.EpisodeID, p.EpisodeLabel, p.Title, p.PosterURL,
		p.BackdropURL, p.Position, p.Duration, p.BingeGroup, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("upsert online progress: %w", err)
	}
	return nil
}

// Get: el punto de un título; (nil, nil) si no hay.
func (r *OnlineProgressRepository) Get(ctx context.Context, userID, typ, titleID string) (*OnlineProgressRow, error) {
	row := r.db.QueryRowContext(ctx, rewritePlaceholders(r.driver,
		`SELECT `+onlineProgressCols+` FROM online_progress WHERE user_id = ? AND type = ? AND title_id = ?`),
		userID, typ, titleID)
	p, err := scanOnlineProgress(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// List: lo último visto primero.
func (r *OnlineProgressRepository) List(ctx context.Context, userID string, limit int) ([]OnlineProgressRow, error) {
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver,
		`SELECT `+onlineProgressCols+` FROM online_progress WHERE user_id = ? ORDER BY updated_at DESC LIMIT ?`),
		userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list online progress: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var out []OnlineProgressRow
	for rows.Next() {
		p, err := scanOnlineProgress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// Delete no falla si no estaba.
func (r *OnlineProgressRepository) Delete(ctx context.Context, userID, typ, titleID string) error {
	if _, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`DELETE FROM online_progress WHERE user_id = ? AND type = ? AND title_id = ?`), userID, typ, titleID); err != nil {
		return fmt.Errorf("delete online progress: %w", err)
	}
	return nil
}

type rowScanner interface{ Scan(dest ...any) error }

func scanOnlineProgress(s rowScanner) (*OnlineProgressRow, error) {
	var p OnlineProgressRow
	if err := s.Scan(&p.UserID, &p.Type, &p.TitleID, &p.EpisodeID, &p.EpisodeLabel, &p.Title, &p.PosterURL,
		&p.BackdropURL, &p.Position, &p.Duration, &p.BingeGroup, &p.UpdatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}
