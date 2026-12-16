package addons

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	s.checkAvailability(context.Background(), "movie", "tt1")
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
	s.avail.once.Do(func() {}) // sin la cola de fondo: se cuentan las peticiones
	ctx := context.Background()

	for _, id := range []string{"tt1", "tt2", "tt3"} {
		s.checkAvailability(ctx, "movie", id)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("tras el 429 siguió preguntando: %d", n)
	}
	if len(s.avail.known) != 0 {
		t.Errorf("un 429 se apuntó como comprobado (sin fuente): %v", s.avail.known)
	}
	got, err := s.Streams(ctx, "movie", "tt1")
	if err != nil || len(got) != 0 || hits.Load() != 1 {
		t.Fatalf("en pausa no se pregunta: %+v %v %d", got, err, hits.Load())
	}
	lim := s.Limited()
	if len(lim) != 1 || lim[0].Addon != "Torrentio" || lim[0].RetryIn != 30 {
		t.Fatalf("limited: %+v", lim)
	}
	if has, known := s.Availability("movie", "tt1"); has || known {
		t.Error("en pausa no se sabe nada, no es 'sin fuente'")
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
	for _, id := range []string{"a", "b", "c"} {
		s.checkAvailability(context.Background(), "movie", id)
	}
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

// Las comprobaciones de fondo tienen cupo por ventana: el resto del cupo
// de Torrentio queda para lo que se abre para ver.
func TestRateLimit_CupoDeComprobaciones(t *testing.T) {
	u, hits := limitingAddon(t, 1000)
	s := newTestService([]string{u}, &memStore{})
	base := time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return base }
	for i := range checkBudget + 5 {
		s.checkAvailability(context.Background(), "movie", "tt"+strconv.Itoa(i))
	}
	if n := int(hits.Load()); n != checkBudget {
		t.Fatalf("comprobó %d, el cupo es %d", n, checkBudget)
	}
	if _, err := s.Streams(context.Background(), "movie", "abrir"); err != nil || hits.Load() != int32(checkBudget+1) {
		t.Fatalf("lo que se abre no cuenta en el cupo: %v %d", err, hits.Load())
	}
	// Otra ventana, otro cupo.
	s.now = func() time.Time { return base.Add(limitWindow) }
	s.checkAvailability(context.Background(), "movie", "otra")
	if n := int(hits.Load()); n != checkBudget+2 {
		t.Errorf("en la ventana nueva no comprobó: %d", n)
	}
}

// Un 429 sin Retry-After (Torrentio) pausa hasta su siguiente ventana.
func TestRateLimit_SinRetryAfterHastaLaVentana(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			_, _ = w.Write([]byte(`{"id":"tio","name":"Torrentio","resources":["stream"],"types":["movie"]}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	at := time.Date(2026, 12, 16, 22, 3, 0, 0, time.UTC)
	s.now = func() time.Time { return at }
	_, _ = s.Streams(context.Background(), "movie", "tt1")
	if lim := s.Limited(); len(lim) != 1 || lim[0].RetryIn != 7*60+5 {
		t.Fatalf("pausa: %+v", lim)
	}
}

func TestRateLimitedError(t *testing.T) {
	err := error(&RateLimitedError{Addon: "T", Until: time.Now()})
	if !errors.Is(err, ErrRateLimited) {
		t.Error("no es ErrRateLimited")
	}
}
