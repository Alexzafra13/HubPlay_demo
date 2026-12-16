package addons

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hubplay/internal/domain"
)

const catalogManifest = `{"id":"cat","name":"Cat","resources":["catalog","meta"],"types":["movie","series"],"idPrefixes":["tt"],
 "catalogs":[{"type":"movie","id":"top"},{"type":"series","id":"top"},
             {"type":"movie","id":"year","extra":[{"name":"genre","isRequired":true}]}]}`

func TestRails_AlternaTiposPideElAnoYCachea(t *testing.T) {
	srv, hits := fakeAddon(t, map[string]string{
		"/manifest.json":                      catalogManifest,
		"/catalog/movie/top.json":             `{"metas":[{"id":"tt1","type":"movie","name":"P1","moviedb_id":550},{"id":"tt2","type":"movie","name":"P2"}]}`,
		"/catalog/series/top.json":            `{"metas":[{"imdb_id":"tt9","type":"series","name":"S1"},{"id":"tt1","type":"series","name":"repetida"}]}`,
		"/catalog/movie/year/genre=2026.json": `{"metas":[{"id":"tt5","type":"movie","name":"Nueva"}]}`,
	})
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	s.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
	ctx := context.Background()

	rails, err := s.Rails(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rails) != 2 || rails[0].ID != RailTrending || rails[1].ID != RailNew {
		t.Fatalf("filas: %+v (sin imdbRating no hay \"Lo más visto\")", rails)
	}
	var names []string
	for _, m := range rails[0].Items {
		names = append(names, m.Name)
	}
	if got := len(names); got != 3 || names[0] != "P1" || names[1] != "S1" || names[2] != "P2" {
		t.Fatalf("película/serie alternadas y sin repetir id: %v", names)
	}
	if rails[0].Items[1].ID != "tt9" {
		t.Fatalf("el id sale de imdb_id si falta: %+v", rails[0].Items[1])
	}
	if rails[0].Items[0].TMDbID != "550" {
		t.Fatalf("moviedb_id numérico: %q", rails[0].Items[0].TMDbID)
	}
	if rails[1].Items[0].Name != "Nueva" {
		t.Fatalf("Nuevos pide el año en curso: %+v", rails[1])
	}

	n := len(*hits)
	if _, err := s.Rails(ctx); err != nil {
		t.Fatal(err)
	}
	if len(*hits) != n {
		t.Fatalf("los catálogos deberían salir de la caché: %v", (*hits)[n:])
	}
}

func TestMeta_PrimerAddonQueLaSirve(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json":         catalogManifest,
		"/meta/movie/tt1.json":   `{"meta":{"id":"tt1","type":"movie","name":"P1","runtime":"2h"}}`,
		"/meta/movie/tt404.json": `{"meta":null}`,
	})
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	m, err := s.Meta(context.Background(), "movie", "tt1")
	if err != nil || m.Name != "P1" || m.Runtime != "2h" {
		t.Fatalf("meta: %+v %v", m, err)
	}
	if _, err := s.Meta(context.Background(), "movie", "tt404"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("sin ficha: quería not found, hay %v", err)
	}
	if _, err := s.Meta(context.Background(), "movie", "kitsu:1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("prefijo que nadie sirve: %v", err)
	}
}

func TestImagenes_SoloLasEntregadasYEnDisco(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 20)
	srv, hits := fakeAddon(t, map[string]string{"/p.png": png, "/no.png": "<html>"})
	s := NewService(nil, &memStore{}, plainFetcher, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	if _, err := s.ImagePath(ctx, "0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrNoImage) {
		t.Fatalf("una clave que no se entregó no se descarga: %v", err)
	}
	if _, err := s.ImagePath(ctx, "../../../../etc/passwd"); !errors.Is(err, ErrNoImage) {
		t.Fatalf("la clave no puede salirse del directorio: %v", err)
	}
	key := s.ImageKey(srv.URL + "/p.png")
	p, err := s.ImagePath(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != png {
		t.Fatal("no se guardó la imagen")
	}
	n := len(*hits)
	if _, err := s.ImagePath(ctx, key); err != nil || len(*hits) != n {
		t.Fatalf("la segunda vez sale del disco: %v", err)
	}
	if _, err := s.ImagePath(ctx, s.ImageKey(srv.URL+"/no.png")); !errors.Is(err, ErrNoImage) {
		t.Fatalf("lo que no es imagen no se sirve: %v", err)
	}
	if s.ImageKey("javascript:alert(1)") != "" {
		t.Fatal("solo http(s)")
	}
}

func TestPruneImages_BorraSoloLosPostersViejos(t *testing.T) {
	s := newTestService(nil, &memStore{})
	s.imageDir = t.TempDir()
	viejo := filepath.Join(s.imageDir, "0123456789abcdef0123456789abcdef")
	nuevo := filepath.Join(s.imageDir, "fedcba9876543210fedcba9876543210")
	ajeno := filepath.Join(s.imageDir, "no-es-un-poster.txt")
	for _, p := range []string{viejo, nuevo, ajeno} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hace := time.Now().Add(-31 * 24 * time.Hour)
	for _, p := range []string{viejo, ajeno} {
		if err := os.Chtimes(p, hace, hace); err != nil {
			t.Fatal(err)
		}
	}
	s.PruneImages()
	if _, err := os.Stat(viejo); !os.IsNotExist(err) {
		t.Error("el póster de hace un mes sigue")
	}
	for _, p := range []string{nuevo, ajeno} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s borrado", p)
		}
	}
}

// Un póster que el add-on ya no tiene se pedía en cada carga de la página.
func TestImagenes_LaQueFallaNoSeRepide(t *testing.T) {
	srv, hits := fakeAddon(t, map[string]string{"/no.png": "<html>"})
	s := NewService(nil, &memStore{}, plainFetcher, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	key := s.ImageKey(srv.URL + "/no.png")
	for i := 0; i < 3; i++ {
		if _, err := s.ImagePath(context.Background(), key); !errors.Is(err, ErrNoImage) {
			t.Fatal(err)
		}
	}
	if len(*hits) != 1 {
		t.Fatalf("se pidió %d veces", len(*hits))
	}
}
