package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	"hubplay/internal/domain"
	"hubplay/internal/federation"
)

// cachedItemMaxAge: una página que nadie vuelve a visitar en este tiempo
// sale de la copia, para no enseñar títulos que el amigo borró hace mucho.
const cachedItemMaxAge = 7 * 24 * time.Hour

// SaveCachedItems guarda una página del catálogo de un amigo. complete
// indica que `items` es la biblioteca entera: entonces sustituye a lo que
// hubiera; si no, se añade o actualiza sin tocar las demás páginas.
func (r *Repository) SaveCachedItems(ctx context.Context, peerID, libraryID string, items []*federation.SharedItem, at time.Time, complete bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cache tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.trimCachedItems(ctx, tx, peerID, libraryID, at, complete); err != nil {
		return fmt.Errorf("trim cache: %w", err)
	}

	for _, it := range items {
		_, err := tx.ExecContext(ctx, r.saveCachedItemSQL,
			peerID, libraryID, it.ID, it.Type, it.Title,
			sql.NullInt64{Int64: int64(it.Year), Valid: it.Year != 0},
			nullableString(it.Overview),
			it.HasPoster,
			it.PosterColor, it.PosterColorMuted,
			at,
		)
		if err != nil {
			return fmt.Errorf("save cached item %s: %w", it.ID, err)
		}
	}
	return tx.Commit()
}

// trimCachedItems quita lo que sobra antes de guardar: toda la biblioteca
// si llega completa, o solo las páginas viejas.
func (r *Repository) trimCachedItems(ctx context.Context, tx *sql.Tx, peerID, libraryID string, at time.Time, complete bool) error {
	cutoff := at.Add(-cachedItemMaxAge)
	if r.useSQLite() {
		q := r.sq.WithTx(tx)
		if complete {
			return q.DeleteCachedItemsForLibrary(ctx, sqlc.DeleteCachedItemsForLibraryParams{PeerID: peerID, LibraryID: libraryID})
		}
		return q.DeleteOldCachedItems(ctx, sqlc.DeleteOldCachedItemsParams{PeerID: peerID, LibraryID: libraryID, CachedAt: cutoff})
	}
	q := r.pq.WithTx(tx)
	if complete {
		return q.DeleteCachedItemsForLibrary(ctx, sqlc_pg.DeleteCachedItemsForLibraryParams{PeerID: peerID, LibraryID: libraryID})
	}
	return q.DeleteOldCachedItems(ctx, sqlc_pg.DeleteOldCachedItemsParams{PeerID: peerID, LibraryID: libraryID, CachedAt: cutoff})
}

// ListCachedItems lee la cache para (peer, library), paginado.
// Resultado vacío NO es error — cache frío.
func (r *Repository) ListCachedItems(ctx context.Context, peerID, libraryID string, offset, limit int) (federation.CachedItemPage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	var (
		total int64
		err   error
	)
	if r.useSQLite() {
		total, err = r.sq.CountCachedItems(ctx, sqlc.CountCachedItemsParams{PeerID: peerID, LibraryID: libraryID})
	} else {
		total, err = r.pq.CountCachedItems(ctx, sqlc_pg.CountCachedItemsParams{PeerID: peerID, LibraryID: libraryID})
	}
	if err != nil {
		return federation.CachedItemPage{}, fmt.Errorf("count cached items: %w", err)
	}
	if total == 0 {
		return federation.CachedItemPage{Items: []*federation.SharedItem{}}, nil
	}

	// Raw SQL por bug sqlc 1.31.1 con columnas de color + COLLATE NOCASE.
	rows, err := r.db.QueryContext(ctx, r.listCachedItemsSQL, peerID, libraryID, limit, offset)
	if err != nil {
		return federation.CachedItemPage{}, fmt.Errorf("list cached items: %w", err)
	}
	defer rows.Close()
	out := []*federation.SharedItem{}
	for rows.Next() {
		var it federation.SharedItem
		if err := rows.Scan(
			&it.ID, &it.Type, &it.Title,
			&it.Year, &it.Overview,
			&it.HasPoster, &it.PosterColor, &it.PosterColorMuted,
		); err != nil {
			return federation.CachedItemPage{}, fmt.Errorf("scan cached item: %w", err)
		}
		out = append(out, &it)
	}
	if err := rows.Err(); err != nil {
		return federation.CachedItemPage{}, err
	}
	return federation.CachedItemPage{Items: out, Total: int(total)}, nil
}

// GetCachedItem busca en la copia un elemento suelto de un amigo.
// domain.ErrNotFound si no se guardó.
func (r *Repository) GetCachedItem(ctx context.Context, peerID, itemID string) (*federation.SharedItem, error) {
	var (
		it  *federation.SharedItem
		err error
	)
	if r.useSQLite() {
		var row sqlc.GetCachedItemRow
		row, err = r.sq.GetCachedItem(ctx, sqlc.GetCachedItemParams{PeerID: peerID, RemoteID: itemID})
		it = &federation.SharedItem{ID: row.RemoteID, LibraryID: row.LibraryID, Type: row.Type, Title: row.Title,
			Year: int(row.Year), Overview: row.Overview, HasPoster: row.HasPoster,
			PosterColor: row.PosterColor, PosterColorMuted: row.PosterColorMuted}
	} else {
		var row sqlc_pg.GetCachedItemRow
		row, err = r.pq.GetCachedItem(ctx, sqlc_pg.GetCachedItemParams{PeerID: peerID, RemoteID: itemID})
		it = &federation.SharedItem{ID: row.RemoteID, LibraryID: row.LibraryID, Type: row.Type, Title: row.Title,
			Year: int(row.Year), Overview: row.Overview, HasPoster: row.HasPoster,
			PosterColor: row.PosterColor, PosterColorMuted: row.PosterColorMuted}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get cached item: %w", err)
	}
	return it, nil
}

func (r *Repository) PurgeCachedItemsForLibrary(ctx context.Context, peerID, libraryID string) error {
	var err error
	if r.useSQLite() {
		err = r.sq.DeleteCachedItemsForLibrary(ctx, sqlc.DeleteCachedItemsForLibraryParams{
			PeerID:    peerID,
			LibraryID: libraryID,
		})
	} else {
		err = r.pq.DeleteCachedItemsForLibrary(ctx, sqlc_pg.DeleteCachedItemsForLibraryParams{
			PeerID:    peerID,
			LibraryID: libraryID,
		})
	}
	if err != nil {
		return fmt.Errorf("purge cache: %w", err)
	}
	return nil
}
