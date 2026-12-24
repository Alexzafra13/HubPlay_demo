package addons

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// conCabeceras: el origen responde 403 sin el Referer y el User-Agent
// que pide el add-on, como muchas fuentes reales.
func conCabeceras(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://web.example/" || r.Header.Get("User-Agent") != "Navegador/1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

var hints = &BehaviorHints{ProxyHeaders: &ProxyHeaders{Request: map[string]string{
	"Referer": "https://web.example/", "User-Agent": "Navegador/1", "Range": "bytes=0-1",
}}}

func TestSource_EnviaLasCabecerasDelAddon(t *testing.T) {
	body := []byte(strings.Repeat("0123456789", 100))
	srv := conCabeceras(t, rangeServer(t, body).Config.Handler)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	src, err := s.Source(context.Background(), s.registerStream(Stream{URL: srv.URL + "/p.mkv", BehaviorHints: hints}))
	if err != nil {
		t.Fatal(err)
	}
	r := src.Reader()
	defer r.Close() //nolint:errcheck
	if _, err := r.Seek(995, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	// El Range del add-on no pisa el nuestro.
	if tail, err := io.ReadAll(r); err != nil || string(tail) != "56789" {
		t.Fatalf("lectura con cabeceras: %q %v", tail, err)
	}
}

func TestSource_M3U8EsHLS(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, "#EXTM3U\n")
	}))
	t.Cleanup(srv.Close)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient

	if _, err := s.Source(context.Background(), s.registerStream(Stream{URL: srv.URL + "/live/Index.M3U8?t=1"})); !errors.Is(err, ErrHLS) {
		t.Fatalf("por extensión: %v", err)
	}
	if hits != 0 {
		t.Fatalf("con la extensión basta, sin pedir nada: %d peticiones", hits)
	}
	key := s.registerStream(Stream{URL: srv.URL + "/play?id=7"})
	for range 2 {
		if _, err := s.Source(context.Background(), key); !errors.Is(err, ErrHLS) {
			t.Fatalf("por Content-Type: %v", err)
		}
	}
	if hits != 1 {
		t.Fatalf("la segunda vez no repite la prueba: %d peticiones", hits)
	}
}

func TestHLS_ReescribeLaListaYPasaCabecerasHastaElSegmento(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/m/master.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\r\n#EXT-X-STREAM-INF:BANDWIDTH=1\r\nhd/index.m3u8?tok=1\r\n")
	})
	mux.HandleFunc("/m/hd/index.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"/k/key.bin\"\n#EXTINF:4,\nseg0.ts\n")
	})
	mux.HandleFunc("/m/hd/seg0.ts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = io.WriteString(w, "SEGMENTO:"+r.Header.Get("Range"))
	})
	srv := conCabeceras(t, mux)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	key := s.registerStream(Stream{URL: srv.URL + "/m/master.m3u8", BehaviorHints: hints})
	ctx := context.Background()

	lines := func(ref string) []string {
		t.Helper()
		res, err := s.HLS(ctx, key, ref, "")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck
		b, _ := io.ReadAll(res.Body)
		if res.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
			t.Errorf("tipo de la lista: %q", res.Header.Get("Content-Type"))
		}
		if strings.Contains(string(b), srv.URL) || strings.Contains(string(b), "127.0.0.1") {
			t.Fatalf("la lista no puede llevar el origen (CSP y claves): %s", b)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	master := lines("index.m3u8")
	media := lines(master[2])
	keyRef := strings.TrimSuffix(strings.SplitN(media[1], `URI="`, 2)[1], `"`)
	if _, err := s.HLS(ctx, key, keyRef, ""); err == nil {
		t.Fatal("la clave no existe en el origen: debe dar error")
	}

	res, err := s.HLS(ctx, key, media[3], "bytes=0-99")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(b) != "SEGMENTO:bytes=0-99" || res.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatalf("segmento: %q %v", b, res.Header)
	}

	// Ni firma tocada ni referencia de otra fuente: no es un proxy abierto.
	otra := s.registerStream(Stream{URL: srv.URL + "/otra.m3u8"})
	enc, sig, _ := strings.Cut(media[3], ".")
	first := "A" // otra letra que la suya, o a veces la firma sería la buena
	if sig[0] == 'A' {
		first = "B"
	}
	for _, c := range []struct{ key, ref string }{
		{key, enc + "." + first + sig[1:]},
		{otra, media[3]},
		{key, "aHR0cDovLzEyNy4wLjAuMS8.AAAA"},
	} {
		if _, err := s.HLS(ctx, c.key, c.ref, ""); !errors.Is(err, ErrNoStream) {
			t.Errorf("referencia falsa %q: %v", c.ref, err)
		}
	}
}
