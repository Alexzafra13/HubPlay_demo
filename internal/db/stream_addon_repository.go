package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// StreamAddonRepository guarda las fuentes de streaming (add-ons
// Stremio) añadidas desde Ajustes. Raw SQL: tres métodos no justifican
// un fichero sqlc.
type StreamAddonRepository struct {
	db     *sql.DB
	driver string
}

func NewStreamAddonRepository(driver string, database *sql.DB) *StreamAddonRepository {
	return &StreamAddonRepository{db: database, driver: driver}
}

type StreamAddonRow struct {
	ManifestURL string
	Name        string
	CreatedAt   time.Time
}

var ErrStreamAddonExists = errors.New("stream addon already exists")

func (r *StreamAddonRepository) Insert(ctx context.Context, row StreamAddonRow) error {
	createdAt := row.CreatedAt
	if createdAt.IsZero() {
		createdAt = timeNow().UTC()
	}
	_, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`INSERT INTO stream_addons (manifest_url, name, created_at) VALUES (?, ?, ?)`),
		row.ManifestURL, row.Name, createdAt)
	if err != nil {
		if isUniqueConstraintError(err) {
			return ErrStreamAddonExists
		}
		return fmt.Errorf("insert stream addon: %w", err)
	}
	return nil
}

// Delete no falla si ya no estaba.
func (r *StreamAddonRepository) Delete(ctx context.Context, manifestURL string) error {
	if _, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`DELETE FROM stream_addons WHERE manifest_url = ?`), manifestURL); err != nil {
		return fmt.Errorf("delete stream addon: %w", err)
	}
	return nil
}

// List en orden de alta: es el orden en que se prueban al reproducir.
func (r *StreamAddonRepository) List(ctx context.Context) ([]StreamAddonRow, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT manifest_url, name, created_at FROM stream_addons ORDER BY created_at, manifest_url`)
	if err != nil {
		return nil, fmt.Errorf("list stream addons: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var out []StreamAddonRow
	for rows.Next() {
		var row StreamAddonRow
		if err := rows.Scan(&row.ManifestURL, &row.Name, &row.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan stream addon: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
