package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"hubplay/internal/domain"
)

// SavePlaylist guarda (o cambia) la lista M3U subida como archivo, en gzip.
func (r *LibraryRepository) SavePlaylist(ctx context.Context, libraryID string, gz []byte) error {
	_, err := r.db.ExecContext(ctx, r.rewrite(`
		INSERT INTO library_playlists (library_id, content, uploaded_at)
		VALUES (?, ?, ?)
		ON CONFLICT(library_id) DO UPDATE SET
			content = excluded.content, uploaded_at = excluded.uploaded_at`),
		libraryID, gz, timeNow().UTC())
	if err != nil {
		return fmt.Errorf("save library playlist: %w", err)
	}
	return nil
}

// Playlist devuelve la lista subida, en gzip; ErrNotFound si no hay.
func (r *LibraryRepository) Playlist(ctx context.Context, libraryID string) ([]byte, error) {
	var gz []byte
	err := r.db.QueryRowContext(ctx, r.rewrite(
		`SELECT content FROM library_playlists WHERE library_id = ?`), libraryID).Scan(&gz)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("library playlist %s: %w", libraryID, domain.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get library playlist: %w", err)
	}
	return gz, nil
}

func (r *LibraryRepository) rewrite(query string) string {
	if r.useSQLite() {
		return rewritePlaceholders(DriverSQLite, query)
	}
	return rewritePlaceholders(DriverPostgres, query)
}
