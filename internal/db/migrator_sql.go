package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// tableColumns returns the column names of `table` as declared in
// the source schema. Uses the SQLite PRAGMA so we get the rows
// even for tables with zero contents.
func tableColumns(ctx context.Context, source *sql.Tx, table string) ([]string, error) {
	rows, err := source.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

// targetColumnTypes returns col → pg data type (e.g. "boolean",
// "timestamp with time zone", "bytea"). Used to drive normalizeValue.
func targetColumnTypes(ctx context.Context, conn *sql.Tx, table string) (map[string]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT column_name, data_type
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck
	m := make(map[string]string)
	for rows.Next() {
		var c, t string
		if err := rows.Scan(&c, &t); err != nil {
			return nil, err
		}
		m[c] = t
	}
	return m, rows.Err()
}

// normalizeValue coerces a SQLite-shaped value into something pgx
// accepts. The bulk of values pass through unchanged — pgx handles
// int64, float64, string, []byte natively — but two cases bite hard:
//
//   - BOOLEAN: SQLite stores it as INTEGER (0/1). Postgres rejects an
//     integer→boolean implicit cast on INSERT. Convert.
//   - TIMESTAMPTZ: modernc.org/sqlite returns these as time.Time when
//     the schema declares them so, but BIGINT columns named
//     "*_at_unix" come back as int64 and need no conversion. Identity.
//
// JSON / BYTEA pass through as []byte unchanged — pgx encodes them
// correctly without hints.
func normalizeValue(v any, pgType string) any {
	switch pgType {
	case "boolean":
		switch n := v.(type) {
		case int64:
			return n != 0
		case bool:
			return n
		case nil:
			return nil
		}
	case "timestamp with time zone", "timestamp without time zone", "date":
		if s, ok := v.(string); ok && s != "" {
			return parseSQLiteTime(s)
		}
	}
	return v
}

// parseSQLiteTime accepts the modernc.org/sqlite text-time formats
// and returns a time.Time pgx can encode. SQLite returns timestamps
// in several layouts depending on how they were inserted; we try
// each from most-specific to least.
//
// On failure, the original string is returned: postgres will reject
// it loudly and the operator gets a clear error pointing at the row.
func parseSQLiteTime(s string) any {
	// modernc canonical: "2026-01-15 12:34:56.123456789 +0000 UTC"
	layouts := []string{
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999 -0700",
		"2006-01-02 15:04:05.999999999-07:00", // _time_format=sqlite
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return s
}

// buildInsertSQL returns `INSERT INTO t (a, b, c) VALUES ($1, $2, $3)`.
func buildInsertSQL(table string, cols []string) string {
	placeholders := make([]string, len(cols))
	for i := range cols {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}
	return fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		quoteIdent(table),
		strings.Join(quoteIdents(cols), ", "),
		strings.Join(placeholders, ", "))
}

// syncSequences runs setval() for every sequence that's tied to a
// table column via pg_get_serial_sequence. Without this, a future
// INSERT that omits the SERIAL column produces a duplicate-key error
// because the sequence still points at 1 while the table holds rows
// at id=N.
//
// Most of HubPlay's primary keys are TEXT (uuid-like) so this is a
// no-op for them; the few SERIAL / IDENTITY columns (federation_rate_limit_state,
// activity_log, webhook_log) need the reset.
func syncSequences(ctx context.Context, conn *sql.Tx, tables []string) error {
	for _, t := range tables {
		// pg_get_serial_sequence returns NULL for non-serial columns;
		// the COALESCE→CASE pattern emits a NULL when there's no
		// sequence so the outer loop skips it.
		seqRows, err := conn.QueryContext(ctx, `
			SELECT a.attname, pg_get_serial_sequence($1, a.attname)
			FROM pg_attribute a
			JOIN pg_class c ON c.oid = a.attrelid
			WHERE c.relname = $1
			  AND a.attnum > 0
			  AND NOT a.attisdropped`, t)
		if err != nil {
			return err
		}
		var cols []struct{ col, seq string }
		for seqRows.Next() {
			var col string
			var seq sql.NullString
			if err := seqRows.Scan(&col, &seq); err != nil {
				_ = seqRows.Close()
				return err
			}
			if seq.Valid && seq.String != "" {
				cols = append(cols, struct{ col, seq string }{col, seq.String})
			}
		}
		_ = seqRows.Close()
		if err := seqRows.Err(); err != nil {
			return err
		}
		for _, c := range cols {
			// Two-step probe: read the max from the table (NULL if
			// empty) and only call setval when there's something to
			// align to. Calling setval with 0 raises out-of-bounds
			// on Postgres ≥ 14 (sequences default to MINVALUE=1),
			// and we don't need to touch the sequence when the
			// table is empty — the default starts at 1 already.
			var maxVal sql.NullInt64
			if err := conn.QueryRowContext(ctx,
				"SELECT MAX("+quoteIdent(c.col)+") FROM "+quoteIdent(t)).Scan(&maxVal); err != nil {
				return fmt.Errorf("read max for %s.%s: %w", t, c.col, err)
			}
			if !maxVal.Valid || maxVal.Int64 < 1 {
				continue
			}
			q := fmt.Sprintf("SELECT setval(%s, %d)", pgQuoteLiteral(c.seq), maxVal.Int64)
			if _, err := conn.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("setval %s: %w", c.seq, err)
			}
		}
	}
	return nil
}

// quoteIdent double-quotes a SQL identifier and escapes embedded
// quotes — same shape pgx uses internally. The identifier passes
// through information_schema (controlled values), so the escape is a
// defence-in-depth measure rather than against attacker-controlled
// input.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func quoteIdents(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = quoteIdent(c)
	}
	return out
}

// pgQuoteLiteral single-quotes a string literal for inline SQL. Used
// only for sequence names (controlled values from pg_get_serial_sequence).
func pgQuoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func filterOut(items []string, drop string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		if s != drop {
			out = append(out, s)
		}
	}
	return out
}
