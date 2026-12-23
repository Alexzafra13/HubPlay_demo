package addons

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hubplay/internal/imaging"
)

// plainFetcher llega a httptest (loopback), que SafeFetcher bloquea.
func plainFetcher(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		// Como imaging.SafeGet: el código y su Retry-After.
		ra, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return nil, &imaging.StatusError{Code: resp.StatusCode, RetryAfter: time.Duration(ra) * time.Second}
	}
	return io.ReadAll(resp.Body)
}

// fakeAddon sirve rutas fijas y apunta qué se pidió.
func fakeAddon(t *testing.T, routes map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	var hits []string
	var mu sync.Mutex // las filas piden catálogos a la vez
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.URL.EscapedPath())
		mu.Unlock()
		body, ok := routes[r.URL.EscapedPath()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://v3-cinemeta.strem.io/manifest.json":         "https://v3-cinemeta.strem.io",
		"https://addon.example/eyJjb25mIjoxfQ/manifest.json": "https://addon.example/eyJjb25mIjoxfQ",
		" https://a.example/manifest.json?x=1 ":              "https://a.example",
	}
	for in, want := range cases {
		got, err := BaseURL(in)
		if err != nil || got != want {
			t.Errorf("BaseURL(%q) = %q, %v; quería %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://a.example/manifest.json", "https://a.example/", "https:///manifest.json", "magnet:?xt=urn"} {
		if _, err := BaseURL(bad); err == nil {
			t.Errorf("BaseURL(%q) debería fallar", bad)
		}
	}
}

func TestManifest_RecursosEnLasDosFormas(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"org.test","name":"Test","types":["movie","series"],"idPrefixes":["tt"],
			"resources":["catalog",{"name":"stream","types":["movie"],"idPrefixes":["tt"]}],
			"catalogs":[{"type":"movie","id":"top","name":"Popular"},{"type":"movie","id":"year","extra":[{"name":"genre","isRequired":true}]}]}`,
	})
	c, err := NewClient(srv.URL+"/manifest.json", plainFetcher)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !m.Serves("stream", "movie", "tt123") {
		t.Error("debería servir streams de películas tt")
	}
	if m.Serves("stream", "series", "tt123") {
		t.Error("el recurso stream solo es para movie")
	}
	if m.Serves("stream", "movie", "kitsu:1") {
		t.Error("el prefijo de id no casa")
	}
	if !m.Serves("catalog", "series", "tt9") {
		t.Error("catalog a secas usa los tipos del manifest")
	}
	if m.Catalogs[0].RequiresExtra() || !m.Catalogs[1].RequiresExtra() {
		t.Error("RequiresExtra mal")
	}
}

func TestManifest_RechazaLoQueNoEsUnAddon(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{"/manifest.json": `{"hola":"mundo"}`})
	c, _ := NewClient(srv.URL+"/manifest.json", plainFetcher)
	if _, err := c.Manifest(context.Background()); err == nil {
		t.Fatal("un JSON sin id ni resources no es un add-on")
	}
}

func TestCatalogMetaStreams_Rutas(t *testing.T) {
	srv, hits := fakeAddon(t, map[string]string{
		"/catalog/movie/top.json":                      `{"metas":[{"imdb_id":"tt1","type":"movie","name":"Uno"},{"id":"tmdb:5","imdb_id":"tt5","type":"movie","name":"De TMDb"},{"id":"tmdb:6","type":"movie","name":"Sin IMDb"}]}`,
		"/catalog/movie/top/genre=Action&skip=50.json": `{"metas":[]}`,
		"/meta/series/tt2.json":                        `{"meta":{"id":"tt2","type":"series","name":"Dos","videos":[{"id":"tt2:1:1","season":1,"episode":1}]}}`,
		"/stream/series/tt2:1:1.json":                  `{"streams":[{"url":"https://cdn.example/a.mp4","name":"A"},{"infoHash":"abc"}]}`,
	})
	c, _ := NewClient(srv.URL+"/manifest.json", plainFetcher)
	ctx := context.Background()

	metas, err := c.Catalog(ctx, "movie", "top", nil)
	if err != nil || len(metas) != 3 || metas[0].ID != "tt1" {
		t.Fatalf("catalog: %v %+v (el id cae al imdb_id)", err, metas)
	}
	if metas[1].ID != "tt5" || metas[2].ID != "tmdb:6" {
		t.Fatalf("con imdb_id manda IMDb (las fuentes lo entienden); sin él, el suyo: %+v", metas[1:])
	}
	if _, err := c.Catalog(ctx, "movie", "top", url.Values{"genre": {"Action"}, "skip": {"50"}}); err != nil {
		t.Fatalf("catalog con extra: %v (rutas pedidas %v)", err, *hits)
	}
	meta, err := c.Meta(ctx, "series", "tt2")
	if err != nil || len(meta.Videos) != 1 || meta.Videos[0].ID != "tt2:1:1" {
		t.Fatalf("meta: %v %+v", err, meta)
	}
	streams, err := c.Streams(ctx, "series", "tt2:1:1")
	if err != nil || len(streams) != 2 {
		t.Fatalf("streams: %v %+v", err, streams)
	}
	if !streams[0].Playable() || streams[1].Playable() {
		t.Error("solo el enlace http es reproducible; el magnet no")
	}
}

func TestSafeFetcher_NoLlegaALaRedLocal(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{"/manifest.json": `{"id":"x","resources":["catalog"]}`})
	c, _ := NewClient(srv.URL+"/manifest.json", SafeFetcher(timeoutForTests))
	if _, err := c.Manifest(context.Background()); err == nil {
		t.Fatal("un add-on en loopback no debería alcanzarse")
	}
}

const timeoutForTests = 2 * time.Second

func TestErrores_NoSueltanLaConfiguracionDeLaRuta(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close() // conexión rechazada: net/http devuelve un *url.Error con la URL entera

	c, err := NewClient(base+"/apikey=SECRETO123/manifest.json", plainFetcher)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Manifest(context.Background())
	if err == nil {
		t.Fatal("quería error")
	}
	if strings.Contains(err.Error(), "SECRETO123") {
		t.Fatalf("el error suelta la configuración: %v", err)
	}
}
