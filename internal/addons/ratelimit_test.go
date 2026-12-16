package addons

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// limitingAddon: un add-on de fuentes que responde 429 a partir de la
// petición número okFirst+1.
func limitingAddon(t *testing.T, okFirst int32) (url string, streamHits *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			_, _ = w.Write([]byte(`{"id":"tio","name":"Torrentio","resources":["stream"],"types":["movie"]}`))
			return
		}
		if hits.Add(1) > okFirst {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"streams":[{"name":"720p","url":"https://cdn.example/` + strings.TrimPrefix(r.URL.Path, "/stream/movie/") + `"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/manifest.json", &hits
}

// Abrir un título recién comprobado (la búsqueda) no vuelve a preguntar
// al add-on.
func TestStreams_ReusaLoComprobado(t *testing.T) {
	u, hits := limitingAddon(t, 100)
	s := newTestService([]string{u}, &memStore{})
	s.CheckNow(context.Background(), [][2]string{{"movie", "tt1"}})
	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("preguntó %d veces", n)
	}
}

// Un 429 pausa el add-on lo que dice Retry-After: no se le vuelve a
// preguntar, no cuenta como "sin fuente" y la web lo sabe.
func TestRateLimit_PausaYNoEsSinFuente(t *testing.T) {
	u, hits := limitingAddon(t, 0)
	s := newTestService([]string{u}, &memStore{})
	ctx := context.Background()

	s.CheckNow(ctx, [][2]string{{"movie", "tt1"}, {"movie", "tt2"}, {"movie", "tt3"}})
	if n := hits.Load(); n != 1 {
		t.Errorf("tras el 429 siguió preguntando: %d", n)
	}
	if s.Checked("movie", "tt1") || s.Checked("movie", "tt2") {
		t.Error("un 429 se apuntó como comprobado (sin fuente)")
	}
	got, err := s.Streams(ctx, "movie", "tt1")
	if err != nil || len(got) != 0 || hits.Load() != 1 {
		t.Fatalf("en pausa no se pregunta: %+v %v %d", got, err, hits.Load())
	}
	lim := s.Limited()
	if len(lim) != 1 || lim[0].Addon != "Torrentio" || lim[0].RetryIn != 30 {
		t.Fatalf("limited: %+v", lim)
	}

	// Pasada la pausa se vuelve a preguntar.
	s.now = func() time.Time { return time.Now().Add(31 * time.Second) }
	if _, err := s.Streams(ctx, "movie", "tt1"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Errorf("tras la pausa no preguntó: %d", hits.Load())
	}
}

// Las comprobaciones de fondo a un mismo add-on van de una en una y con
// pausa; lo que pide quien va a ver algo no espera a esa cola.
func TestRateLimit_ComprobacionesConPausa(t *testing.T) {
	u, _ := limitingAddon(t, 100)
	s := newTestService([]string{u}, &memStore{})
	s.checkGap = 150 * time.Millisecond
	start := time.Now()
	s.CheckNow(context.Background(), [][2]string{{"movie", "a"}, {"movie", "b"}, {"movie", "c"}})
	if d := time.Since(start); d < 300*time.Millisecond {
		t.Errorf("3 comprobaciones en %s: sin pausa", d)
	}
	start = time.Now()
	if _, err := s.Streams(context.Background(), "movie", "d"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("la del usuario esperó %s", d)
	}
}

func TestRateLimitedError(t *testing.T) {
	err := error(&RateLimitedError{Addon: "T", Until: time.Now()})
	if !errors.Is(err, ErrRateLimited) {
		t.Error("no es ErrRateLimited")
	}
}
