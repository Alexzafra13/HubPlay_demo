package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// Un fichero anterior a su alta y del mismo tamaño no se vuelve a leer; si
// cambia la fecha o el tamaño, sí.
func TestScan_SoloLeeLoQuePuedeHaberCambiado(t *testing.T) {
	s, _, _ := newTestScanner(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "Dune (2021).mkv")
	lib := &librarymodel.Library{ID: "lib-test", Name: "Test", ContentType: "movies", Paths: []string{dir}}
	write := func(content string, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	old, later := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for _, c := range []struct {
		name, content string
		mod           time.Time
		added, update int
	}{
		{"nuevo", "aaaa", old, 1, 0},
		{"misma fecha y tamaño: no se lee", "bbbb", old, 0, 0},
		{"fecha nueva", "bbbb", later, 0, 1},
		{"otro tamaño con fecha vieja", "ccccc", old, 0, 1},
	} {
		write(c.content, c.mod)
		r, err := s.ScanLibrary(context.Background(), lib)
		if err != nil {
			t.Fatal(err)
		}
		if r.Added != c.added || r.Updated != c.update || r.Errors != 0 {
			t.Errorf("%s: %+v", c.name, *r)
		}
	}
}

func TestScan_EnlaceFueraDeLaBiblioteca(t *testing.T) {
	s, _, _ := newTestScanner(t)
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secreto.mkv")
	inside := filepath.Join(dir, "dentro.mkv")
	for _, p := range []string{outside, inside} {
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, "fuera.mkv")); err != nil {
		t.Skip("aquí no se pueden crear enlaces:", err)
	}
	if err := os.Symlink(inside, filepath.Join(dir, "otro.mkv")); err != nil {
		t.Fatal(err)
	}
	r, err := s.ScanLibrary(context.Background(), &librarymodel.Library{
		ID: "lib-test", Name: "Test", ContentType: "movies", Paths: []string{dir},
	})
	if err != nil || r.Added != 2 {
		t.Errorf("altas: %+v %v, quería las dos de dentro", r, err)
	}
}
