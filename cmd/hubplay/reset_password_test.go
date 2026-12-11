package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

// writeConfig deja un config con BD SQLite en dir y devuelve su ruta.
func writeConfig(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "hubplay.yaml")
	yaml := "database:\n  driver: sqlite\n  path: " + filepath.Join(dir, "hubplay.db") + "\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResetPassword(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeConfig(t, dir)

	database, repos, err := openDatabase(databaseConfig{Driver: db.DriverSQLite, Path: filepath.Join(dir, "hubplay.db")}, testutil.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	old, _ := bcrypt.GenerateFromPassword([]byte("olvidada-123"), bcrypt.MinCost)
	ctx := context.Background()
	if err := repos.Users.Create(ctx, &authmodel.User{
		ID: "u1", Username: "admin", DisplayName: "admin", PasswordHash: string(old),
		Role: "admin", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	_ = database.Close()

	var out bytes.Buffer
	if code := runResetPassword([]string{"--config", cfgPath, "admin"}, "hubplay.yaml", &out, &out); code != 0 {
		t.Fatalf("código %d: %s", code, out.String())
	}
	line := strings.SplitN(out.String(), "\n", 2)[0]
	plain := line[strings.LastIndex(line, " ")+1:]

	database, repos, err = openDatabase(databaseConfig{Driver: db.DriverSQLite, Path: filepath.Join(dir, "hubplay.db")}, testutil.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close() //nolint:errcheck
	u, err := repos.Users.GetByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(plain)) != nil {
		t.Fatalf("la clave impresa %q no entra", plain)
	}
	if !u.PasswordChangeRequired {
		t.Fatal("debería obligar a cambiarla al entrar")
	}
}

func TestResetPasswordErrores(t *testing.T) {
	t.Run("sin config no crea una BD vacía", func(t *testing.T) {
		dir := t.TempDir()
		var out bytes.Buffer
		if code := runResetPassword([]string{"admin"}, filepath.Join(dir, "hubplay.yaml"), &out, &out); code != 1 {
			t.Fatalf("código %d, quería 1", code)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Fatalf("no debería crear nada, hay %d ficheros", len(entries))
		}
	})

	t.Run("con config pero sin la BD tampoco la crea", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := writeConfig(t, dir)
		var out bytes.Buffer
		if code := runResetPassword([]string{"--config", cfgPath, "admin"}, "", &out, &out); code != 1 {
			t.Fatalf("código %d, quería 1", code)
		}
		if _, err := os.Stat(filepath.Join(dir, "hubplay.db")); !os.IsNotExist(err) {
			t.Fatal("no debería crear hubplay.db")
		}
	})

	t.Run("usuario que no existe", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := writeConfig(t, dir)
		database, _, err := openDatabase(databaseConfig{Driver: db.DriverSQLite, Path: filepath.Join(dir, "hubplay.db")}, testutil.NopLogger())
		if err != nil {
			t.Fatal(err)
		}
		_ = database.Close()
		var out bytes.Buffer
		if code := runResetPassword([]string{"--config", cfgPath, "nadie"}, "", &out, &out); code != 1 || !strings.Contains(out.String(), `no existe el usuario "nadie"`) {
			t.Fatalf("código %d, salida %q", code, out.String())
		}
	})

	t.Run("sin usuario enseña el uso", func(t *testing.T) {
		var out bytes.Buffer
		if code := runResetPassword(nil, "hubplay.yaml", &out, &out); code != 2 || !strings.Contains(out.String(), "uso:") {
			t.Fatalf("código %d, salida %q", code, out.String())
		}
	})
}
