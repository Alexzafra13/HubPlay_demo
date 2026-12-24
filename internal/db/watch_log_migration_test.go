package db_test

import (
	"database/sql"
	"io/fs"
	"path"
	"path/filepath"
	"testing"
	"testing/fstest"

	hubplay "hubplay"
	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

// Al actualizar, el panel no puede empezar vacío: lo que ya se sabía de cada
// persona entra en el registro nuevo.
func TestWatchLogMigration_LlevaLoYaVisto(t *testing.T) {
	testutil.SkipIfPostgres(t, "migra una BD SQLite a medias")
	logger := testutil.NopLogger()
	all := hubplay.Migrations(db.DriverSQLite)
	before := fstest.MapFS{}
	files, err := fs.Glob(all, "migrations/sqlite/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if path.Base(f) >= "073" {
			continue
		}
		data, err := fs.ReadFile(all, f)
		if err != nil {
			t.Fatal(err)
		}
		before[f] = &fstest.MapFile{Data: data}
	}
	database, err := db.Open(db.DriverSQLite, filepath.Join(t.TempDir(), "x.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close() //nolint:errcheck
	if err := db.Migrate(db.DriverSQLite, database, before, logger); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, database, `INSERT INTO users (id, username, display_name, password_hash) VALUES ('ana', 'ana', 'Ana', 'x')`)
	testutil.Exec(t, database, `INSERT INTO libraries (id, name, content_type) VALUES ('l', 'L', 'movies')`)
	for _, id := range []string{"a-medias", "entera", "favorita"} {
		testutil.Exec(t, database, `INSERT INTO items (id, library_id, type, title, sort_title, duration_ticks) VALUES (?, 'l', 'movie', 'P', 'p', 36000000000)`, id)
	}
	testutil.Exec(t, database, `INSERT INTO user_data (user_id, item_id, position_ticks, completed, last_played_at) VALUES
		('ana', 'a-medias', 6000000000, 0, '2026-12-20 21:00:00 +0000 UTC'),
		('ana', 'entera', 0, 1, '2026-12-21 21:00:00 +0000 UTC'),
		('ana', 'favorita', 0, 0, NULL)`)
	if err := db.Migrate(db.DriverSQLite, database, all, logger); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	rows, err := database.Query(`SELECT day || ' ' || media_id, seconds FROM watch_log`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var k string
		var s sql.NullInt64
		if err := rows.Scan(&k, &s); err != nil {
			t.Fatal(err)
		}
		got[k] = int(s.Int64)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["2026-12-20 a-medias"] != 600 || got["2026-12-21 entera"] != 3600 {
		t.Errorf("registro = %v", got)
	}
}
