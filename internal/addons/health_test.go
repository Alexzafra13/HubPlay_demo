package addons

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Por qué no responde: un certificado falso (la operadora cortando
// Cloudflare en horario de fútbol) no es lo mismo que un 5xx o un 429.
func TestFailReason(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler()) // certificado que nadie avala
	t.Cleanup(tlsSrv.Close)
	status := func(code int) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for want, u := range map[string]string{
		FailTLS:         tlsSrv.URL,
		FailServer:      status(502),
		FailRateLimited: status(429),
		FailNetwork:     closed.URL,
	} {
		c, err := NewClient(u+"/manifest.json", plainFetcher)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Manifest(context.Background())
		if got := failReason(err); got != want {
			t.Errorf("%s: %s (%v)", want, got, err)
		}
	}
}

// Caído: no se le pregunta cada segundo (30 s, 1 min, 5 min) y, si ya se
// tenía su manifest, se sigue usando; al pedir fuentes se dice cuál falla
// y por qué, y Admin → Fuentes enseña el último OK y el último error.
func TestManifest_EsperaYSigueConElUltimoBueno(t *testing.T) {
	var down atomic.Bool
	var manifestHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			manifestHits.Add(1)
		}
		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/manifest.json":
			_, _ = w.Write([]byte(`{"id":"t","name":"Torrentio","resources":["stream"],"types":["movie"]}`))
		default:
			_, _ = w.Write([]byte(`{"streams":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	u := srv.URL + "/manifest.json"
	s := newTestService([]string{u}, &memStore{})
	clock := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	ctx := context.Background()

	if r, _ := s.StreamsReport(ctx, "movie", "tt1", false); len(r.Failed) != 0 {
		t.Fatalf("respondía: %+v", r.Failed)
	}
	down.Store(true)
	clock = clock.Add(manifestTTL + time.Second) // caduca el manifest y cae el add-on
	r, _ := s.StreamsReport(ctx, "movie", "tt1", false)
	if len(r.Failed) != 1 || r.Failed[0].Addon != "Torrentio" || r.Failed[0].Reason != FailServer {
		t.Fatalf("con el manifest de antes se pregunta y se dice por qué: %+v", r.Failed)
	}
	hits := manifestHits.Load()
	for _, step := range []time.Duration{10 * time.Second, 10 * time.Second} { // dentro de los 30 s
		clock = clock.Add(step)
		_, _ = s.Addons(ctx)
	}
	if manifestHits.Load() != hits {
		t.Fatalf("se volvió a pedir antes de 30 s: %d", manifestHits.Load()-hits)
	}
	for _, wait := range []time.Duration{30 * time.Second, time.Minute, 5 * time.Minute} {
		clock = clock.Add(wait + time.Second)
		before := manifestHits.Load()
		if got, _ := s.Addons(ctx); len(got) != 1 {
			t.Fatalf("sin el último manifest bueno: %v", got)
		}
		if manifestHits.Load() != before+1 {
			t.Fatalf("tras %v: %d peticiones", wait, manifestHits.Load()-before)
		}
	}

	src, _ := s.Sources(ctx)
	h := src[0].Health
	if !h.Failing || h.Reason != FailServer || h.LastOK == nil || h.LastErrAt == nil || !h.LastErrAt.After(*h.LastOK) {
		t.Fatalf("estado: %+v", h)
	}
	down.Store(false)
	clock = clock.Add(6 * time.Minute)
	_, _ = s.Addons(ctx)
	if src, _ := s.Sources(ctx); src[0].Health.Failing {
		t.Error("volvió y sigue como caído")
	}
}

// Uno que nunca respondió: sale por su host, con el motivo.
func TestStreamsReport_CaidoSinManifest(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	r, err := s.StreamsReport(context.Background(), "movie", "tt1", false)
	if err != nil || len(r.Failed) != 1 || r.Failed[0].Reason != FailTLS || r.Failed[0].Addon != srv.Listener.Addr().String() {
		t.Fatalf("%+v %v", r.Failed, err)
	}
}
