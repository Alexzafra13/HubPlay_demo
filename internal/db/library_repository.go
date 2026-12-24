package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

// LibraryRepository — Pattern A dual-dialect. Mixes sqlc methods
// (Create/Update/Get/...) with raw SQL holdouts (UserHasAccess,
// ListForUser) — the latter pre-date and continue post the sqlc
// 1.31.x parser bug around JOIN+COALESCE.
type LibraryRepository struct {
	db *sql.DB // kept for transactions + raw SQL holdouts
	sq *sqlc.Queries
	pq *sqlc_pg.Queries
}

func NewLibraryRepository(driver string, database *sql.DB) *LibraryRepository {
	r := &LibraryRepository{db: database}
	if IsPostgres(driver) {
		r.pq = sqlc_pg.New(database)
	} else {
		r.sq = sqlc.New(database)
	}
	return r
}

func (r *LibraryRepository) useSQLite() bool { return r.sq != nil }

func (r *LibraryRepository) Create(ctx context.Context, lib *librarymodel.Library) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	if r.useSQLite() {
		qtx := r.sq.WithTx(tx)
		if err := qtx.InsertLibrary(ctx, sqlc.InsertLibraryParams{
			ID:              lib.ID,
			Name:            lib.Name,
			ContentType:     lib.ContentType,
			ScanMode:        lib.ScanMode,
			ScanInterval:    nullableString(lib.ScanInterval),
			M3uUrl:          nullableString(lib.M3UURL),
			EpgUrl:          nullableString(lib.EPGURL),
			RefreshInterval: nullableString(lib.RefreshInterval),
			LanguageFilter:  lib.LanguageFilter,
			TlsInsecure:     boolToInt64(lib.TLSInsecure),
			SourceType:      sourceType(lib),
			SourceUrl:       lib.SourceURL,
			SourceUsername:  lib.SourceUsername,
			SourcePassword:  lib.SourcePassword,
			XtreamFormat:    lib.XtreamFormat,
			SourceUserAgent: lib.SourceUserAgent,
			XtreamVod:       boolToInt64(lib.XtreamVOD),
			CreatedAt:       lib.CreatedAt,
			UpdatedAt:       lib.UpdatedAt,
		}); err != nil {
			return fmt.Errorf("insert library: %w", err)
		}
		for _, p := range lib.Paths {
			if err := qtx.InsertLibraryPath(ctx, sqlc.InsertLibraryPathParams{
				LibraryID: lib.ID, Path: p,
			}); err != nil {
				return fmt.Errorf("insert library path: %w", err)
			}
		}
		if err := qtx.GrantPrimaryAdminLibraryAccess(ctx, lib.ID); err != nil {
			return fmt.Errorf("grant primary admin access: %w", err)
		}
		return tx.Commit()
	}

	qtx := r.pq.WithTx(tx)
	if err := qtx.InsertLibrary(ctx, sqlc_pg.InsertLibraryParams{
		ID:              lib.ID,
		Name:            lib.Name,
		ContentType:     lib.ContentType,
		ScanMode:        lib.ScanMode,
		ScanInterval:    nullableString(lib.ScanInterval),
		M3uUrl:          nullableString(lib.M3UURL),
		EpgUrl:          nullableString(lib.EPGURL),
		RefreshInterval: nullableString(lib.RefreshInterval),
		LanguageFilter:  lib.LanguageFilter,
		TlsInsecure:     int32(boolToInt64(lib.TLSInsecure)),
		SourceType:      sourceType(lib),
		SourceUrl:       lib.SourceURL,
		SourceUsername:  lib.SourceUsername,
		SourcePassword:  lib.SourcePassword,
		XtreamFormat:    lib.XtreamFormat,
		SourceUserAgent: lib.SourceUserAgent,
		XtreamVod:       int32(boolToInt64(lib.XtreamVOD)),
		CreatedAt:       lib.CreatedAt,
		UpdatedAt:       lib.UpdatedAt,
	}); err != nil {
		return fmt.Errorf("insert library: %w", err)
	}
	for _, p := range lib.Paths {
		if err := qtx.InsertLibraryPath(ctx, sqlc_pg.InsertLibraryPathParams{
			LibraryID: lib.ID, Path: p,
		}); err != nil {
			return fmt.Errorf("insert library path: %w", err)
		}
	}
	if err := qtx.GrantPrimaryAdminLibraryAccess(ctx, lib.ID); err != nil {
		return fmt.Errorf("grant primary admin access: %w", err)
	}
	return tx.Commit()
}

// CreateWithGrant inserts the library AND a library_access grant for
// `ownerUserID` in a single transaction. Used by the admin "personal
// IPTV list" shortcut so the new library is never observable in an
// orphan (created-but-ungranted) state — if the grant fails, the
// library insert rolls back too. `ownerUserID` MUST be a top-level
// user (ADR-014); the handler is responsible for resolving profiles
// to their parent.
//
// The primary admin's automatic grant (same as Create) still happens
// alongside the owner grant, so the admin keeps visibility of every
// library they create.
func (r *LibraryRepository) CreateWithGrant(ctx context.Context, lib *librarymodel.Library, ownerUserID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	if r.useSQLite() {
		qtx := r.sq.WithTx(tx)
		if err := qtx.InsertLibrary(ctx, sqlc.InsertLibraryParams{
			ID:              lib.ID,
			Name:            lib.Name,
			ContentType:     lib.ContentType,
			ScanMode:        lib.ScanMode,
			ScanInterval:    nullableString(lib.ScanInterval),
			M3uUrl:          nullableString(lib.M3UURL),
			EpgUrl:          nullableString(lib.EPGURL),
			RefreshInterval: nullableString(lib.RefreshInterval),
			LanguageFilter:  lib.LanguageFilter,
			TlsInsecure:     boolToInt64(lib.TLSInsecure),
			SourceType:      sourceType(lib),
			SourceUrl:       lib.SourceURL,
			SourceUsername:  lib.SourceUsername,
			SourcePassword:  lib.SourcePassword,
			XtreamFormat:    lib.XtreamFormat,
			SourceUserAgent: lib.SourceUserAgent,
			XtreamVod:       boolToInt64(lib.XtreamVOD),
			CreatedAt:       lib.CreatedAt,
			UpdatedAt:       lib.UpdatedAt,
		}); err != nil {
			return fmt.Errorf("insert library: %w", err)
		}
		for _, p := range lib.Paths {
			if err := qtx.InsertLibraryPath(ctx, sqlc.InsertLibraryPathParams{
				LibraryID: lib.ID, Path: p,
			}); err != nil {
				return fmt.Errorf("insert library path: %w", err)
			}
		}
		if err := qtx.GrantPrimaryAdminLibraryAccess(ctx, lib.ID); err != nil {
			return fmt.Errorf("grant primary admin access: %w", err)
		}
		if err := qtx.GrantLibraryAccess(ctx, sqlc.GrantLibraryAccessParams{
			UserID: ownerUserID, LibraryID: lib.ID,
		}); err != nil {
			return fmt.Errorf("grant owner access: %w", err)
		}
		return tx.Commit()
	}

	qtx := r.pq.WithTx(tx)
	if err := qtx.InsertLibrary(ctx, sqlc_pg.InsertLibraryParams{
		ID:              lib.ID,
		Name:            lib.Name,
		ContentType:     lib.ContentType,
		ScanMode:        lib.ScanMode,
		ScanInterval:    nullableString(lib.ScanInterval),
		M3uUrl:          nullableString(lib.M3UURL),
		EpgUrl:          nullableString(lib.EPGURL),
		RefreshInterval: nullableString(lib.RefreshInterval),
		LanguageFilter:  lib.LanguageFilter,
		TlsInsecure:     int32(boolToInt64(lib.TLSInsecure)),
		SourceType:      sourceType(lib),
		SourceUrl:       lib.SourceURL,
		SourceUsername:  lib.SourceUsername,
		SourcePassword:  lib.SourcePassword,
		XtreamFormat:    lib.XtreamFormat,
		SourceUserAgent: lib.SourceUserAgent,
		XtreamVod:       int32(boolToInt64(lib.XtreamVOD)),
		CreatedAt:       lib.CreatedAt,
		UpdatedAt:       lib.UpdatedAt,
	}); err != nil {
		return fmt.Errorf("insert library: %w", err)
	}
	for _, p := range lib.Paths {
		if err := qtx.InsertLibraryPath(ctx, sqlc_pg.InsertLibraryPathParams{
			LibraryID: lib.ID, Path: p,
		}); err != nil {
			return fmt.Errorf("insert library path: %w", err)
		}
	}
	if err := qtx.GrantPrimaryAdminLibraryAccess(ctx, lib.ID); err != nil {
		return fmt.Errorf("grant primary admin access: %w", err)
	}
	if err := qtx.GrantLibraryAccess(ctx, sqlc_pg.GrantLibraryAccessParams{
		UserID: ownerUserID, LibraryID: lib.ID,
	}); err != nil {
		return fmt.Errorf("grant owner access: %w", err)
	}
	return tx.Commit()
}

func (r *LibraryRepository) GetByID(ctx context.Context, id string) (*librarymodel.Library, error) {
	if r.useSQLite() {
		row, err := r.sq.GetLibraryByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("library %s: %w", id, domain.ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("get library %s: %w", id, err)
		}
		paths, err := r.sq.ListPathsByLibrary(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("get library paths: %w", err)
		}
		lib := libraryFromSqliteGetRow(row)
		lib.Paths = paths
		return &lib, nil
	}
	row, err := r.pq.GetLibraryByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("library %s: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get library %s: %w", id, err)
	}
	paths, err := r.pq.ListPathsByLibrary(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get library paths: %w", err)
	}
	lib := libraryFromPgGetRow(row)
	lib.Paths = paths
	return &lib, nil
}

func (r *LibraryRepository) List(ctx context.Context) ([]*librarymodel.Library, error) {
	var libs []*librarymodel.Library
	if r.useSQLite() {
		rows, err := r.sq.ListLibraries(ctx)
		if err != nil {
			return nil, fmt.Errorf("list libraries: %w", err)
		}
		libs = make([]*librarymodel.Library, len(rows))
		for i, row := range rows {
			lib := libraryFromSqliteListRow(row)
			libs[i] = &lib
		}
	} else {
		rows, err := r.pq.ListLibraries(ctx)
		if err != nil {
			return nil, fmt.Errorf("list libraries: %w", err)
		}
		libs = make([]*librarymodel.Library, len(rows))
		for i, row := range rows {
			lib := libraryFromPgListRow(row)
			libs[i] = &lib
		}
	}
	if err := r.loadPaths(ctx, libs); err != nil {
		return nil, err
	}
	return libs, nil
}

func (r *LibraryRepository) Update(ctx context.Context, lib *librarymodel.Library) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	if r.useSQLite() {
		qtx := r.sq.WithTx(tx)
		n, err := qtx.UpdateLibrary(ctx, sqlc.UpdateLibraryParams{
			Name:            lib.Name,
			ContentType:     lib.ContentType,
			ScanMode:        lib.ScanMode,
			ScanInterval:    nullableString(lib.ScanInterval),
			M3uUrl:          nullableString(lib.M3UURL),
			EpgUrl:          nullableString(lib.EPGURL),
			RefreshInterval: nullableString(lib.RefreshInterval),
			LanguageFilter:  lib.LanguageFilter,
			TlsInsecure:     boolToInt64(lib.TLSInsecure),
			SourceType:      sourceType(lib),
			SourceUrl:       lib.SourceURL,
			SourceUsername:  lib.SourceUsername,
			SourcePassword:  lib.SourcePassword,
			XtreamFormat:    lib.XtreamFormat,
			SourceUserAgent: lib.SourceUserAgent,
			XtreamVod:       boolToInt64(lib.XtreamVOD),
			Disabled:        boolToInt64(lib.Disabled),
			UpdatedAt:       lib.UpdatedAt,
			ID:              lib.ID,
		})
		if err != nil {
			return fmt.Errorf("update library: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("library %s: %w", lib.ID, domain.ErrNotFound)
		}
		if err := qtx.DeletePathsByLibrary(ctx, lib.ID); err != nil {
			return fmt.Errorf("delete library paths: %w", err)
		}
		for _, p := range lib.Paths {
			if err := qtx.InsertLibraryPath(ctx, sqlc.InsertLibraryPathParams{
				LibraryID: lib.ID, Path: p,
			}); err != nil {
				return fmt.Errorf("insert library path: %w", err)
			}
		}
		return r.commitUpdate(ctx, tx, lib)
	}

	qtx := r.pq.WithTx(tx)
	n, err := qtx.UpdateLibrary(ctx, sqlc_pg.UpdateLibraryParams{
		Name:            lib.Name,
		ContentType:     lib.ContentType,
		ScanMode:        lib.ScanMode,
		ScanInterval:    nullableString(lib.ScanInterval),
		M3uUrl:          nullableString(lib.M3UURL),
		EpgUrl:          nullableString(lib.EPGURL),
		RefreshInterval: nullableString(lib.RefreshInterval),
		LanguageFilter:  lib.LanguageFilter,
		TlsInsecure:     int32(boolToInt64(lib.TLSInsecure)),
		SourceType:      sourceType(lib),
		SourceUrl:       lib.SourceURL,
		SourceUsername:  lib.SourceUsername,
		SourcePassword:  lib.SourcePassword,
		XtreamFormat:    lib.XtreamFormat,
		SourceUserAgent: lib.SourceUserAgent,
		XtreamVod:       int32(boolToInt64(lib.XtreamVOD)),
		Disabled:        int32(boolToInt64(lib.Disabled)),
		UpdatedAt:       lib.UpdatedAt,
		ID:              lib.ID,
	})
	if err != nil {
		return fmt.Errorf("update library: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("library %s: %w", lib.ID, domain.ErrNotFound)
	}
	if err := qtx.DeletePathsByLibrary(ctx, lib.ID); err != nil {
		return fmt.Errorf("delete library paths: %w", err)
	}
	for _, p := range lib.Paths {
		if err := qtx.InsertLibraryPath(ctx, sqlc_pg.InsertLibraryPathParams{
			LibraryID: lib.ID, Path: p,
		}); err != nil {
			return fmt.Errorf("insert library path: %w", err)
		}
	}
	return r.commitUpdate(ctx, tx, lib)
}

// commitUpdate borra la lista subida si la biblioteca ya no la usa: suele
// llevar la clave del proveedor en las URLs.
func (r *LibraryRepository) commitUpdate(ctx context.Context, tx *sql.Tx, lib *librarymodel.Library) error {
	if lib.SourceType != librarymodel.SourceM3UFile {
		if _, err := tx.ExecContext(ctx, r.rewrite(`DELETE FROM library_playlists WHERE library_id = ?`), lib.ID); err != nil {
			return fmt.Errorf("delete library playlist: %w", err)
		}
	}
	return tx.Commit()
}

func (r *LibraryRepository) Delete(ctx context.Context, id string) error {
	var (
		n   int64
		err error
	)
	if r.useSQLite() {
		n, err = r.sq.DeleteLibrary(ctx, id)
	} else {
		n, err = r.pq.DeleteLibrary(ctx, id)
	}
	if err != nil {
		return fmt.Errorf("delete library: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("library %s: %w", id, domain.ErrNotFound)
	}
	return nil
}

// loadPaths fetches paths for all given libraries in a single query.
func (r *LibraryRepository) loadPaths(ctx context.Context, libs []*librarymodel.Library) error {
	if len(libs) == 0 {
		return nil
	}

	pathsByLib := make(map[string][]string)

	if r.useSQLite() {
		allPaths, err := r.sq.ListAllPaths(ctx)
		if err != nil {
			return fmt.Errorf("batch load library paths: %w", err)
		}
		for _, lp := range allPaths {
			pathsByLib[lp.LibraryID] = append(pathsByLib[lp.LibraryID], lp.Path)
		}
	} else {
		allPaths, err := r.pq.ListAllPaths(ctx)
		if err != nil {
			return fmt.Errorf("batch load library paths: %w", err)
		}
		for _, lp := range allPaths {
			pathsByLib[lp.LibraryID] = append(pathsByLib[lp.LibraryID], lp.Path)
		}
	}

	for _, lib := range libs {
		lib.Paths = pathsByLib[lib.ID]
	}
	return nil
}
