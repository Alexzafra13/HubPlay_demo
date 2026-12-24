package testutil

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	hubplay "hubplay"
	"hubplay/internal/db"

	"log/slog"
)

// envTestDriver: selecciona backend. Vacío/"sqlite" = file-per-test;
// "postgres" = DB-per-test contra HUBPLAY_TEST_POSTGRES_DSN. CI lo usa
// para correr toda la suite contra ambos backends en cada PR. En local:
//
//	docker run --rm -d --name pg -e POSTGRES_PASSWORD=test -p 5432:5432 postgres:16-alpine
//	HUBPLAY_TEST_DRIVER=postgres \
//	  HUBPLAY_TEST_POSTGRES_DSN="postgres://postgres:test@127.0.0.1:5432/postgres?sslmode=disable" \
//	  go test ./internal/db/...
const (
	envTestDriver      = "HUBPLAY_TEST_DRIVER"
	envTestPostgresDSN = "HUBPLAY_TEST_POSTGRES_DSN"
)

// NewTestDB: DB temporal aislada con todas las migraciones aplicadas.
// Limpieza automática al terminar el test. Backend según HUBPLAY_TEST_DRIVER
// (sqlite default = file-per-test; postgres = DB-per-test contra el cluster).
func NewTestDB(tb testing.TB) *sql.DB {
	tb.Helper()

	if os.Getenv(envTestDriver) == db.DriverPostgres {
		return newTestPostgresDB(tb)
	}
	return newTestSQLiteDB(tb)
}

// NewTestRepos: repos sobre una DB fresca con el driver que toque.
func NewTestRepos(tb testing.TB) *db.Repositories {
	tb.Helper()
	return db.NewRepositories(Driver(), NewTestDB(tb))
}

// Driver: backend que usará NewTestDB en este run. Default SQLite.
func Driver() string {
	if d := os.Getenv(envTestDriver); d == db.DriverPostgres {
		return db.DriverPostgres
	}
	return db.DriverSQLite
}

// Exec: SQL fixture traduciendo `?` → `$N` cuando el driver es Postgres,
// así un INSERT con `?` corre en ambas matrices sin cambios. Error → tb.Fatal
// directo (evita el `if err != nil { t.Fatal }` en cada fixture).
func Exec(tb testing.TB, database *sql.DB, query string, args ...any) {
	tb.Helper()
	q := db.RewritePlaceholders(Driver(), query)
	if _, err := database.ExecContext(context.Background(), q, args...); err != nil {
		tb.Fatalf("testutil.Exec: %v\nquery: %s", err, q)
	}
}

// SkipIfPostgres: salida limpia para tests sqlite-only (PRAGMA, `?` literal,
// helpers específicos). Centralizado para que migrar a dual-dialect quite
// el skip en un solo sitio.
func SkipIfPostgres(tb testing.TB, reason string) {
	tb.Helper()
	if Driver() == db.DriverPostgres {
		tb.Skipf("skipping under HUBPLAY_TEST_DRIVER=postgres: %s", reason)
	}
}

// Aplicar todas las migraciones cuesta unos 2 s con -race, y la suite abre
// cientos de bases: se migra una vez por proceso y cada test copia el fichero.
var sqliteTemplate = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "hubplay-template-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir) //nolint:errcheck
	path := filepath.Join(dir, "template.db")
	if err := migrated(db.DriverSQLite, path, hubplay.SQLiteMigrations); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// migrated abre la base, la migra y la cierra (en SQLite, cerrar vuelca el WAL).
func migrated(driver, dsn string, migrations fs.FS) error {
	database, err := db.Open(driver, dsn, slog.Default())
	if err != nil {
		return err
	}
	return errors.Join(db.Migrate(driver, database, migrations, slog.Default()), database.Close())
}

// newTestSQLiteDB: copia de la plantilla en t.TempDir, con los pragmas de db.Open.
func newTestSQLiteDB(tb testing.TB) *sql.DB {
	tb.Helper()

	template, err := sqliteTemplate()
	if err != nil {
		tb.Fatalf("sqlite template: %v", err)
	}
	dbPath := filepath.Join(tb.TempDir(), fmt.Sprintf("test_%d.db", os.Getpid()))
	if err := os.WriteFile(dbPath, template, 0o600); err != nil {
		tb.Fatalf("copying template: %v", err)
	}
	database, err := db.Open(db.DriverSQLite, dbPath, slog.Default())
	if err != nil {
		tb.Fatalf("opening test db: %v", err)
	}

	tb.Cleanup(func() { _ = database.Close() })
	return database
}

// ─── postgres test infrastructure ──────────────────────────────────

// Pool admin singleton: apunta a la DB del DSN ("postgres" típicamente).
// Sólo se usa para CREATE/DROP DB por test; nunca contiene datos de la app.
var (
	pgAdminOnce  sync.Once
	pgAdminDB    *sql.DB
	pgBaseURL    *url.URL
	pgAdminError error
	pgTestCount  atomic.Int64
)

func newTestPostgresDB(tb testing.TB) *sql.DB {
	tb.Helper()
	pgAdminOnce.Do(initPostgresAdmin)
	if pgAdminError != nil {
		tb.Fatalf("postgres test setup: %v", pgAdminError)
	}

	// PID + contador atómico evita colisiones entre binarios paralelos
	// (`go test ./...` corre cada paquete en su propio proceso).
	dbName := fmt.Sprintf("hubplay_test_%d_%d", os.Getpid(), pgTestCount.Add(1))

	template, err := postgresTemplate()
	if err != nil {
		tb.Fatalf("postgres template: %v", err)
	}
	if _, err := pgAdminDB.Exec(fmt.Sprintf(`CREATE DATABASE %q TEMPLATE %q`, dbName, template)); err != nil {
		tb.Fatalf("create test database %q: %v", dbName, err)
	}

	testDB, err := db.Open(db.DriverPostgres, postgresURL(dbName), slog.Default())
	if err != nil {
		_, _ = pgAdminDB.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %q`, dbName))
		tb.Fatalf("open test database %q: %v", dbName, err)
	}

	tb.Cleanup(func() {
		_ = testDB.Close()
		// WITH (FORCE) (pg 13+) corta backends huérfanos; sin esto un test
		// que filtre conexión bloquea el DROP y deja la DB residual.
		if _, err := pgAdminDB.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, dbName)); err != nil {
			tb.Logf("warning: drop test database %q: %v", dbName, err)
		}
	})

	return testDB
}

// postgresURL: el DSN de administración apuntando a otra base (conserva sslmode etc.).
func postgresURL(dbName string) string {
	u := *pgBaseURL
	u.Path = "/" + dbName // Path lleva el slash
	return u.String()
}

// postgresTemplate: base ya migrada que Postgres clona en cada test. La
// comparten todos los paquetes (cada uno es un proceso): el nombre lleva el
// hash de las migraciones y un cerrojo evita que dos la creen a la vez.
var postgresTemplate = sync.OnceValues(func() (string, error) {
	h := sha256.New()
	files, err := fs.Glob(hubplay.PostgresMigrations, "migrations/postgres/*.sql")
	if err != nil {
		return "", err
	}
	for _, f := range files {
		b, err := fs.ReadFile(hubplay.PostgresMigrations, f)
		if err != nil {
			return "", err
		}
		h.Write(b)
	}
	name := fmt.Sprintf("hubplay_template_%x", h.Sum(nil)[:8])

	ctx := context.Background()
	conn, err := pgAdminDB.Conn(ctx) // el cerrojo es de la conexión
	if err != nil {
		return "", err
	}
	defer conn.Close() //nolint:errcheck
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(72616)`); err != nil {
		return "", err
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock(72616)`) //nolint:errcheck

	var exists bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil || exists {
		return name, err
	}
	// Se renombra al final: una plantilla a medias nunca lleva el nombre bueno.
	building := name + "_building"
	for _, q := range []string{`DROP DATABASE IF EXISTS %q`, `CREATE DATABASE %q`} {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf(q, building)); err != nil {
			return "", err
		}
	}
	if err := migrated(db.DriverPostgres, postgresURL(building), hubplay.PostgresMigrations); err != nil {
		return "", err
	}
	_, err = conn.ExecContext(ctx, fmt.Sprintf(`ALTER DATABASE %q RENAME TO %q`, building, name))
	return name, err
})

// closePostgresAdmin cierra el singleton admin pool si está inicializado.
// Llamado desde RunWithGoleak antes de verificar leaks. No-op en runs
// SQLite (el singleton nunca se inicializa).
func closePostgresAdmin() {
	if pgAdminDB != nil {
		_ = pgAdminDB.Close()
		pgAdminDB = nil
	}
}

func initPostgresAdmin() {
	raw := os.Getenv(envTestPostgresDSN)
	if raw == "" {
		pgAdminError = errors.New("HUBPLAY_TEST_POSTGRES_DSN is required when HUBPLAY_TEST_DRIVER=postgres")
		return
	}
	u, err := url.Parse(raw)
	if err != nil {
		pgAdminError = fmt.Errorf("parse HUBPLAY_TEST_POSTGRES_DSN: %w", err)
		return
	}
	pgBaseURL = u
	pgAdminDB, pgAdminError = db.Open(db.DriverPostgres, raw, slog.Default())
}

func NopLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

func TestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}
