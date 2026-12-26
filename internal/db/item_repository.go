package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

// ItemRepository — dual-dialect (Pattern A + Pattern B). The sqlc-backed
// methods (Create / GetByID / GetByPath / Update / Delete /
// DeleteByLibrary / CountByLibrary / GetChildren) branch per-call on
// `useSQLite()`. The four dynamic-SQL methods (List, ChildCountsByParents,
// LatestItems, LatestTitles) build their query strings on
// the fly and call `r.db` directly with `rewritePlaceholders` to handle
// `?` → `$N` for Postgres.
//
// One last cross-dialect gotcha worth flagging: SQLite stores BOOLEAN
// as INTEGER so `WHERE is_available = 1` works there but Postgres needs
// a real boolean predicate. We sidestep with `WHERE is_available` —
// truthy in both, no rewrite needed.
type ItemRepository struct {
	db *sql.DB
	sq *sqlc.Queries
	pq *sqlc_pg.Queries

	// ingestMu pone en fila las altas en SQLite, que no reparte turnos: con
	// varios escaneos a la vez, uno podía esperar más de busy_timeout y el
	// fichero se saltaba.
	ingestMu sync.Mutex
}

func NewItemRepository(driver string, database *sql.DB) *ItemRepository {
	r := &ItemRepository{db: database}
	if IsPostgres(driver) {
		r.pq = sqlc_pg.New(database)
	} else {
		r.sq = sqlc.New(database)
	}
	return r
}

func (r *ItemRepository) useSQLite() bool { return r.sq != nil }

// driver returns the driver string this repo was built with — used
// by raw-SQL methods that need to call rewritePlaceholders.
func (r *ItemRepository) driver() string {
	if r.useSQLite() {
		return DriverSQLite
	}
	return DriverPostgres
}

func (r *ItemRepository) Create(ctx context.Context, item *librarymodel.Item) error {
	if r.useSQLite() {
		if err := r.sq.CreateItem(ctx, sqliteCreateItemParams(item)); err != nil {
			return fmt.Errorf("create item: %w", err)
		}
		return nil
	}
	if err := r.pq.CreateItem(ctx, pgCreateItemParams(item)); err != nil {
		return fmt.Errorf("create item: %w", err)
	}
	return nil
}

func (r *ItemRepository) GetByID(ctx context.Context, id string) (*librarymodel.Item, error) {
	if r.useSQLite() {
		row, err := r.sq.GetItemByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("item %s: %w", id, domain.ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("get item %s: %w", id, err)
		}
		item := itemFromSqliteModel(row)
		return &item, nil
	}
	row, err := r.pq.GetItemByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("item %s: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get item %s: %w", id, err)
	}
	item := itemFromPgGetByIDRow(row)
	return &item, nil
}

func (r *ItemRepository) GetByPath(ctx context.Context, path string) (*librarymodel.Item, error) {
	if r.useSQLite() {
		row, err := r.sq.GetItemByPath(ctx, sql.NullString{String: path, Valid: path != ""})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("item path %q: %w", path, domain.ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("get item by path %q: %w", path, err)
		}
		item := itemFromSqliteModel(row)
		return &item, nil
	}
	row, err := r.pq.GetItemByPath(ctx, sql.NullString{String: path, Valid: path != ""})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("item path %q: %w", path, domain.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get item by path %q: %w", path, err)
	}
	item := itemFromPgByPathRow(row)
	return &item, nil
}

// LibrarySizeRow es el agregado de un solo SELECT — peso total
// (bytes) + numero de ficheros para una library_id. Util para el
// admin Dashboard / Libraries page sin tener que walkear el
// filesystem.

// SumItemSizesByLibrary devuelve un map library_id -> { bytes, files }
// con el peso ya agregado en la DB. Devuelve solo bibliotecas que
// tienen al menos un fichero con size>0 — el caller decide que mostrar
// para una biblioteca vacia (probablemente "0 B" / "—").
//
// Una unica query indexed por idx_items_library; coste ~ms incluso
// con cientos de miles de items. Cero filesystem I/O.
func (r *ItemRepository) SumItemSizesByLibrary(ctx context.Context) (map[string]librarymodel.LibrarySizeRow, error) {
	out := make(map[string]librarymodel.LibrarySizeRow)
	if r.useSQLite() {
		rows, err := r.sq.SumItemSizesByLibrary(ctx)
		if err != nil {
			return nil, fmt.Errorf("sum item sizes by library: %w", err)
		}
		for _, row := range rows {
			out[row.LibraryID] = librarymodel.LibrarySizeRow{
				LibraryID:  row.LibraryID,
				TotalBytes: row.TotalBytes,
				FileCount:  row.FileCount,
			}
		}
		return out, nil
	}
	rows, err := r.pq.SumItemSizesByLibrary(ctx)
	if err != nil {
		return nil, fmt.Errorf("sum item sizes by library: %w", err)
	}
	for _, row := range rows {
		out[row.LibraryID] = librarymodel.LibrarySizeRow{
			LibraryID:  row.LibraryID,
			TotalBytes: row.TotalBytes,
			FileCount:  row.FileCount,
		}
	}
	return out, nil
}

func (r *ItemRepository) Update(ctx context.Context, item *librarymodel.Item) error {
	var (
		n   int64
		err error
	)
	if r.useSQLite() {
		n, err = r.sq.UpdateItem(ctx, sqlc.UpdateItemParams{
			Title:           item.Title,
			SortTitle:       item.SortTitle,
			OriginalTitle:   nullableString(item.OriginalTitle),
			Year:            sql.NullInt64{Int64: int64(item.Year), Valid: true},
			Size:            sql.NullInt64{Int64: item.Size, Valid: true},
			DurationTicks:   sql.NullInt64{Int64: item.DurationTicks, Valid: true},
			Container:       nullableString(item.Container),
			Fingerprint:     nullableString(item.Fingerprint),
			SeasonNumber:    nullableIntPtr(item.SeasonNumber),
			EpisodeNumber:   nullableIntPtr(item.EpisodeNumber),
			CommunityRating: nullableFloat64Ptr(item.CommunityRating),
			ContentRating:   nullableString(item.ContentRating),
			PremiereDate:    nullableTimePtr(item.PremiereDate),
			UpdatedAt:       item.UpdatedAt,
			IsAvailable:     item.IsAvailable,
			ID:              item.ID,
		})
	} else {
		n, err = r.pq.UpdateItem(ctx, sqlc_pg.UpdateItemParams{
			Title:           item.Title,
			SortTitle:       item.SortTitle,
			OriginalTitle:   nullableString(item.OriginalTitle),
			Year:            sql.NullInt32{Int32: int32(item.Year), Valid: true},
			Size:            sql.NullInt64{Int64: item.Size, Valid: true},
			DurationTicks:   sql.NullInt64{Int64: item.DurationTicks, Valid: true},
			Container:       nullableString(item.Container),
			Fingerprint:     nullableString(item.Fingerprint),
			SeasonNumber:    nullableIntPtrInt32(item.SeasonNumber),
			EpisodeNumber:   nullableIntPtrInt32(item.EpisodeNumber),
			CommunityRating: nullableFloat64Ptr(item.CommunityRating),
			ContentRating:   nullableString(item.ContentRating),
			PremiereDate:    nullableTimePtr(item.PremiereDate),
			UpdatedAt:       item.UpdatedAt,
			IsAvailable:     item.IsAvailable,
			ID:              item.ID,
		})
	}
	if err != nil {
		return fmt.Errorf("update item: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("item %s: %w", item.ID, domain.ErrNotFound)
	}
	return nil
}

func (r *ItemRepository) Delete(ctx context.Context, id string) error {
	var (
		n   int64
		err error
	)
	if r.useSQLite() {
		n, err = r.sq.DeleteItem(ctx, id)
	} else {
		n, err = r.pq.DeleteItem(ctx, id)
	}
	if err != nil {
		return fmt.Errorf("delete item: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("item %s: %w", id, domain.ErrNotFound)
	}
	return nil
}

func (r *ItemRepository) DeleteByLibrary(ctx context.Context, libraryID string) error {
	var err error
	if r.useSQLite() {
		err = r.sq.DeleteItemsByLibrary(ctx, libraryID)
	} else {
		err = r.pq.DeleteItemsByLibrary(ctx, libraryID)
	}
	if err != nil {
		return fmt.Errorf("delete items by library: %w", err)
	}
	return nil
}

func (r *ItemRepository) CountByLibrary(ctx context.Context, libraryID string) (int, error) {
	var (
		cnt int64
		err error
	)
	if r.useSQLite() {
		cnt, err = r.sq.CountItemsByLibrary(ctx, libraryID)
	} else {
		cnt, err = r.pq.CountItemsByLibrary(ctx, libraryID)
	}
	if err != nil {
		return 0, fmt.Errorf("count items by library: %w", err)
	}
	return int(cnt), nil
}

// ChildCountsByParents returns a `parent_id → direct-child count` map
// in one round-trip. Used by the Children handler to dedupe duplicate
// season rows (same series + season_number) by preferring the one
// that actually has episodes attached. Raw SQL because sqlc has no
// shorthand for `IN (?, ?, ?)` with a dynamic length and we already
// keep `r.db` around for List/LatestItems.
//
// Returns an empty map for an empty input slice — caller doesn't need
// a length guard.
func (r *ItemRepository) ChildCountsByParents(ctx context.Context, parentIDs []string) (map[string]int, error) {
	out := make(map[string]int, len(parentIDs))
	if len(parentIDs) == 0 {
		return out, nil
	}
	placeholders := strings.Repeat("?,", len(parentIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(parentIDs))
	for i, id := range parentIDs {
		args[i] = id
	}
	q := rewritePlaceholders(r.driver(),
		"SELECT parent_id, COUNT(*) FROM items WHERE is_available AND parent_id IN ("+placeholders+") GROUP BY parent_id")
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("child counts: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var pid sql.NullString
		var n int
		if err := rows.Scan(&pid, &n); err != nil {
			return nil, fmt.Errorf("scan child count: %w", err)
		}
		if pid.Valid {
			out[pid.String] = n
		}
	}
	return out, rows.Err()
}

// AvailableLibraries: de esos ítems, los que siguen teniendo su fichero, con
// la biblioteca de cada uno. Los borrados y los que faltan no salen.
func (r *ItemRepository) AvailableLibraries(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(),
		"SELECT id, library_id FROM items WHERE is_available AND id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+")"), args...)
	if err != nil {
		return nil, fmt.Errorf("available libraries: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var id, lib string
		if err := rows.Scan(&id, &lib); err != nil {
			return nil, fmt.Errorf("scan available library: %w", err)
		}
		out[id] = lib
	}
	return out, rows.Err()
}

// SeriesEpisode: un episodio que se puede ver, y su serie.
type SeriesEpisode struct {
	ID, SeriesID  string
	DurationTicks int64
}

// SeriesEpisodes: los episodios de esas series en orden, sin los especiales
// de la temporada 0.
func (r *ItemRepository) SeriesEpisodes(ctx context.Context, seriesIDs []string) ([]SeriesEpisode, error) {
	var out []SeriesEpisode
	for chunk := range slices.Chunk(seriesIDs, bulkScheduleChunkSize) {
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver(),
			`SELECT e.id, s.parent_id, e.duration_ticks
			 FROM items s JOIN items e ON e.parent_id = s.id
			 WHERE s.parent_id IN (`+sqlPlaceholders(len(chunk))+`) AND s.type = 'season' AND s.season_number <> 0
			   AND e.type = 'episode' AND e.is_available
			 ORDER BY s.season_number, COALESCE(e.episode_number, 0), e.id`), args...)
		if err != nil {
			return nil, fmt.Errorf("series episodes: %w", err)
		}
		defer rows.Close() //nolint:errcheck
		for rows.Next() {
			var e SeriesEpisode
			if err := rows.Scan(&e.ID, &e.SeriesID, &e.DurationTicks); err != nil {
				return nil, fmt.Errorf("scan series episode: %w", err)
			}
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("series episodes: %w", err)
		}
	}
	return out, nil
}

func (r *ItemRepository) GetChildren(ctx context.Context, parentID string) ([]*librarymodel.Item, error) {
	if r.useSQLite() {
		rows, err := r.sq.GetItemChildren(ctx, sql.NullString{String: parentID, Valid: parentID != ""})
		if err != nil {
			return nil, fmt.Errorf("get children: %w", err)
		}
		return itemsFromSqliteChildrenRows(rows), nil
	}
	rows, err := r.pq.GetItemChildren(ctx, sql.NullString{String: parentID, Valid: parentID != ""})
	if err != nil {
		return nil, fmt.Errorf("get children: %w", err)
	}
	return itemsFromPgChildrenRows(rows), nil
}
