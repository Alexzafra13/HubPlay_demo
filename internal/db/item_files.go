package db

import (
	"context"
	"database/sql"
	"fmt"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	librarymodel "hubplay/internal/library/model"
)

// Lo que el escáner necesita para seguir los ficheros por el disco.

// LibraryFiles: los ficheros conocidos de una biblioteca.
func (r *ItemRepository) LibraryFiles(ctx context.Context, libraryID string) ([]*librarymodel.LibraryFile, error) {
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(),
		`SELECT id, path, type, title, sort_title, COALESCE(fingerprint, ''), added_at, is_available,
		        COALESCE(content_rating, ''), EXISTS (SELECT 1 FROM images WHERE images.item_id = items.id)
		 FROM items WHERE library_id = ? AND path IS NOT NULL`), libraryID)
	if err != nil {
		return nil, fmt.Errorf("library files: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var out []*librarymodel.LibraryFile
	for rows.Next() {
		f := &librarymodel.LibraryFile{}
		if err := rows.Scan(&f.ID, &f.Path, &f.Type, &f.Title, &f.SortTitle, &f.Fingerprint, &f.AddedAt,
			&f.IsAvailable, &f.ContentRating, &f.HasImages); err != nil {
			return nil, fmt.Errorf("scan library file: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Move cambia dónde está el fichero de un item y de quién cuelga.
func (r *ItemRepository) Move(ctx context.Context, id, path, parentID string) error {
	var err error
	if r.useSQLite() {
		err = r.sq.MoveItem(ctx, sqlc.MoveItemParams{
			Path: sql.NullString{String: path, Valid: true}, ParentID: nullableString(parentID), ID: id,
		})
	} else {
		err = r.pq.MoveItem(ctx, sqlc_pg.MoveItemParams{
			Path: sql.NullString{String: path, Valid: true}, ParentID: nullableString(parentID), ID: id,
		})
	}
	if err != nil {
		return fmt.Errorf("move item: %w", err)
	}
	return nil
}

// Merge pasa a "to" lo que cuelga de "from" y sus favoritos, y borra "from".
func (r *ItemRepository) Merge(ctx context.Context, from, to string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE items SET parent_id = ? WHERE parent_id = ?`, []any{to, from}},
		{`UPDATE user_data SET is_favorite = TRUE WHERE item_id = ?
		  AND user_id IN (SELECT user_id FROM user_data WHERE item_id = ? AND is_favorite)`, []any{to, from}},
		{`UPDATE user_data SET item_id = ? WHERE item_id = ?
		  AND user_id NOT IN (SELECT user_id FROM user_data WHERE item_id = ?)`, []any{to, from, to}},
		{`DELETE FROM items WHERE id = ?`, []any{from}},
	} {
		if _, err := tx.ExecContext(ctx, rewritePlaceholders(r.driver(), q.sql), q.args...); err != nil {
			return fmt.Errorf("merge item: %w", err)
		}
	}
	return tx.Commit()
}

// SyncShowAvailability: una temporada está disponible si le queda algún
// episodio, y una serie si le queda alguna temporada. No tienen fichero
// propio, así que al borrar una serie del disco seguían saliendo vacías.
func (r *ItemRepository) SyncShowAvailability(ctx context.Context, libraryID string) error {
	for _, typ := range []string{"season", "series"} {
		if _, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver(), `
			UPDATE items SET is_available = NOT is_available
			WHERE library_id = ? AND type = ?
			  AND is_available <> EXISTS (
				SELECT 1 FROM items c WHERE c.parent_id = items.id AND c.is_available)`),
			libraryID, typ); err != nil {
			return fmt.Errorf("sync %s availability: %w", typ, err)
		}
	}
	return nil
}
