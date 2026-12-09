package config

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// hubplay.example.yaml es la referencia del operador: tiene que cargar
// y nombrar cada clave de Config (aunque sea comentada).
func TestExampleConfigCoversEveryKey(t *testing.T) {
	const path = "../../hubplay.example.yaml"
	if _, err := Load(path); err != nil {
		t.Fatalf("example config does not load: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)

	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] {
			return
		}
		seen[typ] = true
		for f := range typ.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "" || name == "-" {
				continue
			}
			if !regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `:`).MatchString(text) {
				t.Errorf("hubplay.example.yaml no menciona %q (%s.%s)", name, typ.Name(), f.Name)
			}
			walk(f.Type)
		}
	}
	walk(reflect.TypeFor[Config]())
}
