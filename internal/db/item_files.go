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

// FilesByFingerprint: los ficheros conocidos de una biblioteca, por huella.
func (r *ItemRepository) FilesByFingerprint(ctx context.Context, libraryID string) (map[string][]librarymodel.LibraryFile, error) {
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(),
		`SELECT id, path, fingerprint FROM items
		 WHERE library_id = ? AND path IS NOT NULL AND fingerprint IS NOT NULL`), libraryID)
	if err != nil {
		return nil, fmt.Errorf("files by fingerprint: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := make(map[string][]librarymodel.LibraryFile)
	for rows.Next() {
		var f librarymodel.LibraryFile
		var fp string
		if err := rows.Scan(&f.ID, &f.Path, &fp); err != nil {
			return nil, fmt.Errorf("scan library file: %w", err)
		}
		out[fp] = append(out[fp], f)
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
