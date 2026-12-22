package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

// StudioRepository — Pattern A for the five sqlc-backed methods plus
// two raw-SQL holdouts (ListItemsForStudio / SetItemStudio) that go
// through `rewritePlaceholders` at construction time. The raw holdout
// exists because sqlc 1.31.1 truncates the trailing identifier of the
// final query in a file (ORDER BY ASC ends up as ORDER BY A).
//
// TMDb id widens between dialects: SQLite serialises INTEGER as int64,
// Postgres declares the column as INTEGER (32-bit), so the sqlc
// surface is `sql.NullInt64` / `sql.NullInt32` respectively. The
// domain stays on `*int64`; the conversion happens at the adapter.
type StudioRepository struct {
	db *sql.DB
	sq *sqlc.Queries
	pq *sqlc_pg.Queries

	listSQL          string
	listItemsSQL     string
	setItemStudioSQL string
	slugForItemSQL   string
	adoptSQL         string
}

func NewStudioRepository(driver string, database *sql.DB) *StudioRepository {
	r := &StudioRepository{
		db: database,
		// BOOLEAN predicates are written without `= 1` so the query
		// stays portable: SQLite reads 0/1 as truthy, Postgres rejects
		// the implicit int → bool cast. Same pattern applied across
		// the dual-dialect refactor.
		listItemsSQL: rewritePlaceholders(driver, `
			SELECT
			    i.id,
			    i.type,
			    i.title,
			    COALESCE(i.year, 0) AS year,
			    COALESCE(img.id, '') AS primary_image_id
			FROM metadata m
			JOIN items i ON i.id = m.item_id
			LEFT JOIN images img
			    ON img.item_id = i.id AND img.type = 'primary' AND img.is_primary
			WHERE m.studio_id = ?
			  AND i.is_available
			  AND i.type IN ('movie', 'series')
			  AND `+visibleTo+`
			ORDER BY COALESCE(i.year, 0) DESC, i.title ASC`),
		listSQL: rewritePlaceholders(driver, `
			SELECT s.id, s.name, s.slug, s.logo_url, COUNT(*) AS item_count
			FROM studios s
			JOIN metadata m ON m.studio_id = s.id
			JOIN items i ON i.id = m.item_id
			WHERE i.is_available AND `+visibleTo+`
			GROUP BY s.id, s.name, s.slug, s.logo_url
			ORDER BY item_count DESC, s.name ASC`),
		setItemStudioSQL: rewritePlaceholders(driver, `UPDATE metadata SET studio_id = NULLIF(?, '') WHERE item_id = ?`),
		slugForItemSQL: rewritePlaceholders(driver, `SELECT s.slug FROM metadata m
			JOIN studios s ON s.id = m.studio_id
			WHERE m.item_id = ?`),
		adoptSQL: rewritePlaceholders(driver, `UPDATE studios
			SET tmdb_id = ?, logo_url = CASE WHEN ? <> '' THEN ? ELSE logo_url END
			WHERE id = ?`),
	}
	if IsPostgres(driver) {
		r.pq = sqlc_pg.New(database)
	} else {
		r.sq = sqlc.New(database)
	}
	return r
}

func (r *StudioRepository) useSQLite() bool { return r.sq != nil }

// Slugify turns a free-form studio name into the URL-safe slug used
// as the row key on /studios/<slug>. Mirrors the SQL recipe in
// 032_studios.sql so the migration's backfill and the scanner agree
// on the same slug for the same name.
func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return ""
	}
	// Normalise the same separators the migration handles, in the same
	// order, so a row inserted by Go matches the row inserted by SQL.
	s = strings.ReplaceAll(s, "&", "and")
	s = strings.ReplaceAll(s, "'", "")
	// Collapse anything non-alphanumeric to '-' (catches space, period,
	// comma, slash, parens, etc. in one pass — strictly stricter than
	// the migration but the migration's chain only handles the common
	// separators, so this Go pass produces the same or more-canonical
	// result for any name the scanner sees).
	s = nonAlnumRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	// Collapse runs of dashes left by adjacent separators.
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return s
}

var nonAlnumRE = regexp.MustCompile(`[^a-z0-9]+`)

// EnsureStudio upserts a studio row keyed by tmdb_id (when present)
// or slug (legacy / non-TMDb providers), and returns the id of the
// resulting row. The scanner calls this once per item-with-studio.
//
// Empty name → ("", nil): caller treats absence as "no studio for
// this item, leave metadata.studio_id NULL".
func (r *StudioRepository) EnsureStudio(ctx context.Context, name, logoURL string, tmdbID *int64) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	slug := Slugify(name)
	if slug == "" {
		return "", nil
	}
	id := "studio:" + slug
	if tmdbID != nil && *tmdbID > 0 {
		return r.ensureStudioWithTMDB(ctx, id, name, slug, logoURL, *tmdbID)
	}
	// No tmdb_id: dedupe by slug (legacy backfill path).
	if r.useSQLite() {
		if err := r.sq.UpsertStudioBySlug(ctx, sqlc.UpsertStudioBySlugParams{
			ID:      id,
			TmdbID:  sql.NullInt64{Valid: false},
			Name:    name,
			Slug:    slug,
			LogoUrl: logoURL,
		}); err != nil {
			return "", fmt.Errorf("upsert studio (slug=%s): %w", slug, err)
		}
		return id, nil
	}
	if err := r.pq.UpsertStudioBySlug(ctx, sqlc_pg.UpsertStudioBySlugParams{
		ID:      id,
		TmdbID:  sql.NullInt32{Valid: false},
		Name:    name,
		Slug:    slug,
		LogoUrl: logoURL,
	}); err != nil {
		return "", fmt.Errorf("upsert studio (slug=%s): %w", slug, err)
	}
	return id, nil
}

// ensureStudioWithTMDB resuelve la fila del estudio cuando el scanner trae
// tmdb_id, en este orden:
//
//  1. Ya hay una fila con ese tmdb_id → esa (refresca el logo si llega uno).
//  2. Hay una fila con el mismo slug y SIN tmdb_id (la creó el backfill de la
//     migración 032) → se adopta: se le pone el tmdb_id. Antes el INSERT
//     chocaba por id/slug — el ON CONFLICT solo cubre tmdb_id —, EnsureStudio
//     fallaba y el item quedaba sin enlazar tras cada "Actualizar metadatos"
//     (estudio con 0 títulos aunque la ficha enlazaba a él).
//  3. Hay una fila con el mismo slug pero OTRO tmdb_id (dos compañías con el
//     mismo nombre) → fila propia con slug `<slug>-<tmdb_id>`.
//  4. Nada → INSERT (el ON CONFLICT(tmdb_id) cubre la carrera entre scans).
func (r *StudioRepository) ensureStudioWithTMDB(ctx context.Context, id, name, slug, logoURL string, tmdbID int64) (string, error) {
	if existing, err := r.getByTMDBID(ctx, tmdbID); err != nil {
		return "", err
	} else if existing != nil {
		if logoURL != "" && logoURL != existing.LogoURL {
			if err := r.adopt(ctx, existing.ID, tmdbID, logoURL); err != nil {
				return "", err
			}
		}
		return existing.ID, nil
	}
	sameSlug, err := r.GetBySlug(ctx, slug)
	if err != nil {
		return "", err
	}
	if sameSlug != nil {
		if sameSlug.TMDBID == nil {
			if err := r.adopt(ctx, sameSlug.ID, tmdbID, logoURL); err != nil {
				return "", err
			}
			return sameSlug.ID, nil
		}
		slug = fmt.Sprintf("%s-%d", slug, tmdbID)
		id = "studio:" + slug
	}
	if r.useSQLite() {
		if err := r.sq.UpsertStudio(ctx, sqlc.UpsertStudioParams{
			ID:      id,
			TmdbID:  sql.NullInt64{Int64: tmdbID, Valid: true},
			Name:    name,
			Slug:    slug,
			LogoUrl: logoURL,
		}); err != nil {
			return "", fmt.Errorf("upsert studio (tmdb=%d): %w", tmdbID, err)
		}
	} else if err := r.pq.UpsertStudio(ctx, sqlc_pg.UpsertStudioParams{
		ID:      id,
		TmdbID:  sql.NullInt32{Int32: int32(tmdbID), Valid: true},
		Name:    name,
		Slug:    slug,
		LogoUrl: logoURL,
	}); err != nil {
		return "", fmt.Errorf("upsert studio (tmdb=%d): %w", tmdbID, err)
	}
	// La resolución del conflicto puede haber conservado otra fila (carrera
	// con otro scan): el id real es el de ese tmdb_id.
	if row, err := r.getByTMDBID(ctx, tmdbID); err == nil && row != nil {
		return row.ID, nil
	}
	return id, nil
}

// getByTMDBID devuelve la fila con ese tmdb_id, o (nil, nil) si no hay.
func (r *StudioRepository) getByTMDBID(ctx context.Context, tmdbID int64) (*librarymodel.Studio, error) {
	if r.useSQLite() {
		row, err := r.sq.GetStudioByTMDBID(ctx, sql.NullInt64{Int64: tmdbID, Valid: true})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("get studio by tmdb_id: %w", err)
		}
		s := studioFromSqliteRow(row)
		return &s, nil
	}
	row, err := r.pq.GetStudioByTMDBID(ctx, sql.NullInt32{Int32: int32(tmdbID), Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get studio by tmdb_id: %w", err)
	}
	s := studioFromPgRow(row)
	return &s, nil
}

// adopt fija el tmdb_id de una fila (la legacy del backfill) y refresca su
// logo solo si llega uno: un re-scan sin logo no borra el que había.
func (r *StudioRepository) adopt(ctx context.Context, id string, tmdbID int64, logoURL string) error {
	if _, err := r.db.ExecContext(ctx, r.adoptSQL, tmdbID, logoURL, logoURL, id); err != nil {
		return fmt.Errorf("adopt studio %s (tmdb=%d): %w", id, tmdbID, err)
	}
	return nil
}

// GetBySlug fetches the canonical row for /studios/<slug> rendering.
// Returns (nil, nil) when no studio matches — handler converts to 404.
func (r *StudioRepository) GetBySlug(ctx context.Context, slug string) (*librarymodel.Studio, error) {
	if r.useSQLite() {
		row, err := r.sq.GetStudioBySlug(ctx, slug)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("get studio by slug: %w", err)
		}
		s := studioFromSqliteRow(row)
		return &s, nil
	}
	row, err := r.pq.GetStudioBySlug(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get studio by slug: %w", err)
	}
	s := studioFromPgRow(row)
	return &s, nil
}

// List devuelve los estudios con algún título que el usuario pueda ver, los
// que más tienen primero.
func (r *StudioRepository) List(ctx context.Context, userID string) ([]*librarymodel.StudioListEntry, error) {
	rows, err := r.db.QueryContext(ctx, r.listSQL, userID)
	if err != nil {
		return nil, fmt.Errorf("list studios: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := make([]*librarymodel.StudioListEntry, 0)
	for rows.Next() {
		var e librarymodel.StudioListEntry
		if err := rows.Scan(&e.ID, &e.Name, &e.Slug, &e.LogoURL, &e.ItemCount); err != nil {
			return nil, fmt.Errorf("scan studio: %w", err)
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// ListItemsForStudio returns the catalogue's items linked to this
// studio id, sorted year-desc. Raw SQL because the trailing ORDER BY
// hits the sqlc v1.31.1 truncation bug we work around in two other
// places already.
func (r *StudioRepository) ListItemsForStudio(ctx context.Context, studioID, userID string) ([]*librarymodel.StudioItem, error) {
	rows, err := r.db.QueryContext(ctx, r.listItemsSQL, studioID, userID)
	if err != nil {
		return nil, fmt.Errorf("list items for studio %s: %w", studioID, err)
	}
	defer rows.Close() //nolint:errcheck
	out := make([]*librarymodel.StudioItem, 0)
	for rows.Next() {
		var it librarymodel.StudioItem
		if err := rows.Scan(&it.ID, &it.Type, &it.Title, &it.Year, &it.PrimaryImageID); err != nil {
			return nil, fmt.Errorf("scan studio item: %w", err)
		}
		out = append(out, &it)
	}
	return out, rows.Err()
}

// SlugForItem devuelve el slug del estudio ENLAZADO al item ("" si no
// hay enlace). La ficha lo usa para el chip del estudio: derivarlo del
// nombre fallaba cuando el nombre del item ("Lucasfilm") y el de la fila
// canónica ("Lucasfilm Ltd.", mismo tmdb_id) no coinciden, o cuando la
// fila lleva sufijo por homónimo; el chip llevaba a otro estudio vacío.
func (r *StudioRepository) SlugForItem(ctx context.Context, itemID string) (string, error) {
	var slug string
	err := r.db.QueryRowContext(ctx, r.slugForItemSQL, itemID).Scan(&slug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("studio slug for item %s: %w", itemID, err)
	}
	return slug, nil
}

// SetItemStudio links an item's metadata row to a studio id. Empty
// studioID clears the link (used when a metadata refresh now returns
// no studio match for an item that previously had one).
func (r *StudioRepository) SetItemStudio(ctx context.Context, itemID, studioID string) error {
	if _, err := r.db.ExecContext(ctx, r.setItemStudioSQL, studioID, itemID); err != nil {
		return fmt.Errorf("set item studio: %w", err)
	}
	return nil
}

func studioFromSqliteRow(row sqlc.Studio) librarymodel.Studio {
	s := librarymodel.Studio{
		ID:      row.ID,
		Name:    row.Name,
		Slug:    row.Slug,
		LogoURL: row.LogoUrl,
	}
	if row.TmdbID.Valid {
		v := row.TmdbID.Int64
		s.TMDBID = &v
	}
	return s
}

func studioFromPgRow(row sqlc_pg.Studio) librarymodel.Studio {
	s := librarymodel.Studio{
		ID:      row.ID,
		Name:    row.Name,
		Slug:    row.Slug,
		LogoURL: row.LogoUrl,
	}
	if row.TmdbID.Valid {
		v := int64(row.TmdbID.Int32)
		s.TMDBID = &v
	}
	return s
}

// Compile-time check that domain.ErrNotFound is reachable here so
// future handler changes can return it directly from this repo if
// the contract grows that way.
var _ = domain.ErrNotFound
