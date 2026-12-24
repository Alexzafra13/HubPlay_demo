package db

import (
	"context"
	"database/sql"
	"fmt"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	librarymodel "hubplay/internal/library/model"
)

func (r *LibraryRepository) GrantAccess(ctx context.Context, userID, libraryID string) error {
	if r.useSQLite() {
		if err := r.sq.GrantLibraryAccess(ctx, sqlc.GrantLibraryAccessParams{
			UserID: userID, LibraryID: libraryID,
		}); err != nil {
			return fmt.Errorf("grant library access: %w", err)
		}
		return nil
	}
	if err := r.pq.GrantLibraryAccess(ctx, sqlc_pg.GrantLibraryAccessParams{
		UserID: userID, LibraryID: libraryID,
	}); err != nil {
		return fmt.Errorf("grant library access: %w", err)
	}
	return nil
}

func (r *LibraryRepository) RevokeAccess(ctx context.Context, userID, libraryID string) error {
	if r.useSQLite() {
		if err := r.sq.RevokeLibraryAccess(ctx, sqlc.RevokeLibraryAccessParams{
			UserID: userID, LibraryID: libraryID,
		}); err != nil {
			return fmt.Errorf("revoke library access: %w", err)
		}
		return nil
	}
	if err := r.pq.RevokeLibraryAccess(ctx, sqlc_pg.RevokeLibraryAccessParams{
		UserID: userID, LibraryID: libraryID,
	}); err != nil {
		return fmt.Errorf("revoke library access: %w", err)
	}
	return nil
}

func (r *LibraryRepository) ListAccessByUser(ctx context.Context, userID string) ([]string, error) {
	var (
		ids []string
		err error
	)
	if r.useSQLite() {
		ids, err = r.sq.ListLibraryAccessByUser(ctx, userID)
	} else {
		ids, err = r.pq.ListLibraryAccessByUser(ctx, userID)
	}
	if err != nil {
		return nil, fmt.Errorf("list library access by user: %w", err)
	}
	return ids, nil
}

func (r *LibraryRepository) ReplaceAccess(ctx context.Context, userID string, libraryIDs []string) error {
	desired := make(map[string]struct{}, len(libraryIDs))
	for _, id := range libraryIDs {
		desired[id] = struct{}{}
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	if r.useSQLite() {
		qtx := r.sq.WithTx(tx)
		current, err := qtx.ListLibraryAccessByUser(ctx, userID)
		if err != nil {
			return fmt.Errorf("list current access: %w", err)
		}
		currentSet := make(map[string]struct{}, len(current))
		for _, id := range current {
			currentSet[id] = struct{}{}
		}
		for id := range desired {
			if _, ok := currentSet[id]; ok {
				continue
			}
			if err := qtx.GrantLibraryAccess(ctx, sqlc.GrantLibraryAccessParams{
				UserID: userID, LibraryID: id,
			}); err != nil {
				return fmt.Errorf("grant library access: %w", err)
			}
		}
		for _, id := range current {
			if _, ok := desired[id]; ok {
				continue
			}
			if err := qtx.RevokeLibraryAccess(ctx, sqlc.RevokeLibraryAccessParams{
				UserID: userID, LibraryID: id,
			}); err != nil {
				return fmt.Errorf("revoke library access: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit replace access: %w", err)
		}
		return nil
	}

	qtx := r.pq.WithTx(tx)
	current, err := qtx.ListLibraryAccessByUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("list current access: %w", err)
	}
	currentSet := make(map[string]struct{}, len(current))
	for _, id := range current {
		currentSet[id] = struct{}{}
	}
	for id := range desired {
		if _, ok := currentSet[id]; ok {
			continue
		}
		if err := qtx.GrantLibraryAccess(ctx, sqlc_pg.GrantLibraryAccessParams{
			UserID: userID, LibraryID: id,
		}); err != nil {
			return fmt.Errorf("grant library access: %w", err)
		}
	}
	for _, id := range current {
		if _, ok := desired[id]; ok {
			continue
		}
		if err := qtx.RevokeLibraryAccess(ctx, sqlc_pg.RevokeLibraryAccessParams{
			UserID: userID, LibraryID: id,
		}); err != nil {
			return fmt.Errorf("revoke library access: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace access: %w", err)
	}
	return nil
}

// UserHasAccess — raw SQL holdout (JOIN+COALESCE trips sqlc 1.31.1).
// Dialect-aware via rewritePlaceholders.
func (r *LibraryRepository) UserHasAccess(ctx context.Context, userID, libraryID string) (bool, error) {
	driver := DriverSQLite
	if !r.useSQLite() {
		driver = DriverPostgres
	}
	// `SELECT EXISTS(...)` returns BOOLEAN on Postgres and INTEGER 0/1
	// on SQLite; wrapping in CASE…WHEN gives both dialects the same
	// int-shaped result that scans cleanly into Go without driver-
	// specific bool↔int coercion.
	query := rewritePlaceholders(driver, `
		SELECT CASE WHEN EXISTS (
			SELECT 1 FROM library_access la
			JOIN users u ON u.id = ?
			WHERE la.library_id = ?
			  AND la.user_id = COALESCE(u.parent_user_id, u.id)
		) THEN 1 ELSE 0 END`)
	var has int
	if err := r.db.QueryRowContext(ctx, query, userID, libraryID).Scan(&has); err != nil {
		return false, fmt.Errorf("check library access: %w", err)
	}
	return has == 1, nil
}

// ListForUser — raw SQL holdout (JOIN+COALESCE+ORDER BY trips sqlc).
// Dialect-aware via rewritePlaceholders.
func (r *LibraryRepository) ListForUser(ctx context.Context, userID string) ([]*librarymodel.Library, error) {
	driver := DriverSQLite
	if !r.useSQLite() {
		driver = DriverPostgres
	}
	query := rewritePlaceholders(driver, `
		SELECT l.id, l.name, l.content_type, l.scan_mode,
		       COALESCE(l.scan_interval, '6h') AS scan_interval,
		       COALESCE(l.m3u_url, '') AS m3u_url,
		       COALESCE(l.epg_url, '') AS epg_url,
		       COALESCE(l.refresh_interval, '24h') AS refresh_interval,
		       l.language_filter, l.tls_insecure,
		       l.source_type, l.source_url, l.source_username, l.source_password, l.xtream_format,
		       l.source_user_agent, l.disabled, l.xtream_vod,
		       l.created_at, l.updated_at
		FROM libraries l
		JOIN users u ON u.id = ?
		JOIN library_access la
		  ON la.library_id = l.id
		 AND la.user_id = COALESCE(u.parent_user_id, u.id)
		ORDER BY l.name`)
	rows, err := r.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list libraries for user: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var libs []*librarymodel.Library
	for rows.Next() {
		var lib librarymodel.Library
		var langFilter sql.NullString
		var tlsInsecure, disabled, xtreamVOD int64
		if err := rows.Scan(
			&lib.ID, &lib.Name, &lib.ContentType, &lib.ScanMode,
			&lib.ScanInterval, &lib.M3UURL, &lib.EPGURL,
			&lib.RefreshInterval, &langFilter, &tlsInsecure,
			&lib.SourceType, &lib.SourceURL, &lib.SourceUsername, &lib.SourcePassword, &lib.XtreamFormat,
			&lib.SourceUserAgent, &disabled, &xtreamVOD,
			&lib.CreatedAt, &lib.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan library row: %w", err)
		}
		if langFilter.Valid {
			lib.LanguageFilter = langFilter.String
		}
		lib.TLSInsecure = tlsInsecure != 0
		lib.Disabled = disabled != 0
		lib.XtreamVOD = xtreamVOD != 0
		libs = append(libs, &lib)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.loadPaths(ctx, libs); err != nil {
		return nil, err
	}
	return libs, nil
}
