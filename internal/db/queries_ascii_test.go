package db_test

import (
	"os"
	"path/filepath"
	"testing"
)

// sqlc 1.31 corta la consulta un carácter por cada byte no ASCII de sus
// comentarios (así se rompió el avatar en SQLite). Los .sql, solo ASCII.
func TestQueriesAreASCII(t *testing.T) {
	files, _ := filepath.Glob("queries*/*.sql")
	if len(files) == 0 {
		t.Fatal("no se encontraron ficheros .sql")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		line := 1
		for _, b := range data {
			if b == '\n' {
				line++
			}
			if b > 127 {
				t.Errorf("%s:%d: carácter no ASCII", f, line)
				break
			}
		}
	}
}
