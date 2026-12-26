package db

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	librarymodel "hubplay/internal/library/model"
)

func (r *ItemRepository) List(ctx context.Context, filter librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
	if filter.Limit <= 0 {
		filter.Limit = 20
	}
	if filter.Limit > 100 {
		filter.Limit = 100
	}
	return r.list(ctx, filter)
}

// list: con Limit 0, todos y sin contar el total.
func (r *ItemRepository) list(ctx context.Context, filter librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
	if filter.SortBy == "" {
		filter.SortBy = "sort_title"
	}
	if filter.SortOrder == "" {
		filter.SortOrder = "asc"
	}

	// Validate sort to prevent injection
	validSorts := map[string]bool{"sort_title": true, "added_at": true, "year": true, "episode_number": true}
	if !validSorts[filter.SortBy] {
		filter.SortBy = "sort_title"
	}
	if filter.SortOrder != "asc" && filter.SortOrder != "desc" {
		filter.SortOrder = "asc"
	}

	conds := []string{"1=1"}
	if filter.OnlyAvailable {
		conds = append(conds, "is_available")
	}
	args := []any{}

	if filter.LibraryID != "" {
		conds = append(conds, "library_id = ?")
		args = append(args, filter.LibraryID)
	}
	// Per-caller library allow-list: restricts cross-library list /
	// search to the caller's granted libraries. Empty = no restriction.
	if len(filter.LibraryIDs) > 0 {
		conds = append(conds, "library_id IN ("+sqlPlaceholders(len(filter.LibraryIDs))+")")
		for _, v := range filter.LibraryIDs {
			args = append(args, v)
		}
	}
	if filter.ParentID != "" {
		conds = append(conds, "parent_id = ?")
		args = append(args, filter.ParentID)
	} else if filter.Type == "" {
		conds = append(conds, "parent_id IS NULL")
	}
	if filter.Type != "" {
		conds = append(conds, "type = ?")
		args = append(args, filter.Type)
	}

	// Búsqueda full-text: SQLite usa FTS5, Postgres usa tsvector.
	if filter.Query != "" {
		if r.useSQLite() {
			if fts := toFTS5Prefix(filter.Query); fts != "" {
				conds = append(conds, "rowid IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?)")
				args = append(args, fts)
			} else {
				// Solo puntuación: no hay nada que buscar (igual que el
				// tsquery vacío de Postgres, que no casa con nada).
				conds = append(conds, "0 = 1")
			}
		} else {
			conds = append(conds, "search_vector @@ to_tsquery('simple', ?)")
			args = append(args, toTSQueryPrefix(filter.Query))
		}
	}

	// Género normalizado via item_value_map.
	if filter.Genre != "" {
		conds = append(conds, "id IN (SELECT item_id FROM item_value_map WHERE value_id = ?)")
		args = append(args, GenreValueID(filter.Genre))
	}
	// Rango de año — items sin year (NULL) no se ocultan.
	if filter.YearFrom > 0 {
		conds = append(conds, "year IS NOT NULL AND year >= ?")
		args = append(args, filter.YearFrom)
	}
	if filter.YearTo > 0 {
		conds = append(conds, "year IS NOT NULL AND year <= ?")
		args = append(args, filter.YearTo)
	}
	if filter.MinRating > 0 {
		conds = append(conds, "community_rating IS NOT NULL AND community_rating >= ?")
		args = append(args, filter.MinRating)
	}
	if len(filter.AllowedContentRatings) > 0 {
		// IN (?,?,?) sobre la allow-list; items sin content_rating
		// se excluyen cuando el caller tiene un cap activo.
		conds = append(conds, "content_rating IS NOT NULL AND content_rating IN ("+sqlPlaceholders(len(filter.AllowedContentRatings))+")")
		for _, v := range filter.AllowedContentRatings {
			args = append(args, v)
		}
	}

	where := "WHERE " + strings.Join(conds, " AND ")
	driver := r.driver()

	var total int
	if filter.Cursor == "" && filter.Limit > 0 {
		countSQL := rewritePlaceholders(driver, "SELECT COUNT(*) FROM items "+where)
		if err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("count items: %w", err)
		}
	}

	if filter.Cursor != "" {
		var cursorSort any
		var cursorID string
		cursorSQL := rewritePlaceholders(driver,
			fmt.Sprintf(`SELECT %s, id FROM items WHERE id = ?`, filter.SortBy))
		err := r.db.QueryRowContext(ctx, cursorSQL, filter.Cursor).Scan(&cursorSort, &cursorID)
		if err == nil {
			op := ">"
			if filter.SortOrder == "desc" {
				op = "<"
			}
			where += fmt.Sprintf(" AND (%s %s ? OR (%s = ? AND id > ?))",
				filter.SortBy, op, filter.SortBy)
			args = append(args, cursorSort, cursorSort, cursorID)
		}
	}

	querySQL := fmt.Sprintf(
		`SELECT id, library_id, parent_id, type, title, sort_title, original_title,
		        year, path, size, duration_ticks, container, season_number, episode_number,
		        community_rating, added_at, updated_at, is_available
		 FROM items %s ORDER BY %s %s, id ASC`,
		where, filter.SortBy, filter.SortOrder,
	)
	if filter.Limit > 0 {
		offset := filter.Offset
		if filter.Cursor != "" {
			offset = 0
		}
		querySQL += " LIMIT ? OFFSET ?"
		args = append(args, filter.Limit, offset)
	}

	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(driver, querySQL), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list items: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var items []*librarymodel.Item
	for rows.Next() {
		item := &librarymodel.Item{}
		var n itemNullables
		if err := rows.Scan(listScanDests(item, &n)...); err != nil {
			return nil, 0, fmt.Errorf("scan item: %w", err)
		}
		n.applyList(item)
		items = append(items, item)
	}
	return items, total, rows.Err()
}

// toFTS5Prefix convierte texto libre en una consulta FTS5 segura para
// `items_fts MATCH ?`. La entrada cruda no vale: `,`, `"`, `(`, `-`, `:`,
// `^`, `+` o palabras como `AND`/`NOT` son sintaxis de FTS5 y provocan un
// error SQL (→ 500; caso real: "Toc, toc"). Troceamos como el tokenizador
// `unicode61` de la tabla (letras, números y marcas forman token; todo lo
// demás separa), entrecomillamos cada token para que nunca se lea como
// operador y marcamos el último como prefijo para la búsqueda mientras se
// escribe: `"toc" "toc"*`. Devuelve "" si no queda ningún token.
func toFTS5Prefix(q string) string {
	tokens := strings.FieldsFunc(q, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	if len(tokens) == 0 {
		return ""
	}
	var b strings.Builder
	for i, t := range tokens {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('"')
		b.WriteString(t)
		b.WriteByte('"')
	}
	b.WriteByte('*')
	return b.String()
}

// toTSQueryPrefix turns a free-text search into a Postgres tsquery
// suitable for `to_tsquery('simple', ?)`. Splits on whitespace, strips
// any character `to_tsquery`'s parser would reject (`& | ! ( ) : * <`
// plus a few more), joins surviving tokens with `&`, and tags the
// final token with `:*` so search-as-you-type matches prefix.
//
// We pre-sanitise rather than trust the parser because raw user input
// like "harry+potter (2001)" would otherwise raise a syntax error. An
// empty / fully-stripped query becomes `""` which `to_tsquery` accepts
// and matches nothing — the right semantic for "the user typed only
// punctuation".
func toTSQueryPrefix(q string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return ""
	}
	parts := strings.Fields(q)
	tokens := make([]string, 0, len(parts))
	for _, p := range parts {
		clean := strings.Map(func(r rune) rune {
			switch r {
			case '&', '|', '!', '(', ')', ':', '*', '<', '>', '\'', '"', '\\', '/', '%', '?', '$', '@', '#':
				return -1
			}
			return r
		}, p)
		if clean != "" {
			tokens = append(tokens, clean)
		}
	}
	if len(tokens) == 0 {
		return ""
	}
	tokens[len(tokens)-1] += ":*"
	return strings.Join(tokens, " & ")
}

// ListAll devuelve todos los items del filtro. Para trabajos de fondo que
// recorren una biblioteca.
func (r *ItemRepository) ListAll(ctx context.Context, filter librarymodel.ItemFilter) ([]*librarymodel.Item, error) {
	filter.Limit, filter.Offset, filter.Cursor = 0, 0, ""
	items, _, err := r.list(ctx, filter)
	return items, err
}
