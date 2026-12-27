package addons

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const ih1 = "d8d05ebec7303f05a7243986e8c7d0e201b0ac0d"
const ih2 = "c26f753911e2c24a82049368421423f3ab9d06d8"

// Torrentio sin debrid: solo torrents, con trackers y el fichero de un pack.
var torrentioJSON = `{"streams":[
	{"name":"Torrentio\n4k","title":"Peli 2160p\n👤 253 💾 95 GB","infoHash":"` + ih1 + `","fileIdx":2,
	 "behaviorHints":{"filename":"Peli.2160p.mkv"},
	 "sources":["tracker:udp://tracker.example:1337/announce","dht:` + ih1 + `"]},
	{"name":"Torrentio\n1080p","title":"Peli 1080p\n👤 1 💾 2 GB","infoHash":"` + ih2 + `"}]}`

func torrentioAddon(t *testing.T) string {
	t.Helper()
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json":               `{"id":"torrentio","name":"Torrentio","resources":["stream"],"types":["movie"],"idPrefixes":["tt"]}`,
		"/stream/movie/tt1.json":       torrentioJSON,
		"/stream/movie/tt0816692.json": torrentioJSON,
	})
	return srv.URL + "/manifest.json"
}

// Sin motor, los torrents no son fuentes; con él sí, detrás de los
// enlaces y sin los que no tienen con quién bajar.
func TestStreams_TorrentsConMotor(t *testing.T) {
	s := newTestService(nil, &memStore{})
	s.builtin = []string{torrentioAddon(t)}
	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil || len(got) != 0 {
		t.Fatalf("sin motor no hay fuentes: %+v %v", got, err)
	}

	s.SetTorrents(true)
	got, err = s.Streams(context.Background(), "movie", "tt1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Torrent {
		t.Fatalf("quería el torrent con seeders (no el de 1): %+v", got)
	}
	ref, ok := s.Torrent(got[0].Key)
	if !ok {
		t.Fatal("la clave no es de un torrent")
	}
	if ref.FileIdx != 2 || ref.FileName != "Peli.2160p.mkv" {
		t.Errorf("fichero del pack: %+v", ref)
	}
	m, err := url.Parse(ref.Magnet)
	if err != nil || m.Query().Get("xt") != "urn:btih:"+ih1 ||
		m.Query().Get("tr") != "udp://tracker.example:1337/announce" {
		t.Errorf("magnet sin el hash o los trackers: %s", ref.Magnet)
	}
	if _, err := s.Source(context.Background(), got[0].Key); err != ErrTorrent {
		t.Errorf("Source de un torrent: %v", err)
	}
}

// Cada episodio de un pack es otra fuente: con la misma clave se veía
// siempre el primero que se abrió.
func TestStreamID_EpisodiosDeUnPack(t *testing.T) {
	one, two := 1, 2
	a := Stream{InfoHash: ih1, FileIdx: &one}
	b := Stream{InfoHash: ih1, FileIdx: &two}
	if streamID(a) == streamID(b) {
		t.Error("dos ficheros del mismo torrent tienen la misma clave")
	}
}

// Con debrid: lo que el debrid aún no tiene da un vídeo de aviso; no se
// ofrece.
func TestStreams_DebridSoloLoQueYaTiene(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"torrentio","name":"Torrentio","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[
			{"name":"[RD download] Torrentio\n4k","url":"https://torrentio.example/resolve/realdebrid/KEY/a/1"},
			{"name":"[RD+] Torrentio\n1080p","url":"https://torrentio.example/resolve/realdebrid/KEY/b/1"}]}`,
	})
	s := newTestService(nil, &memStore{})
	s.builtin = []string{srv.URL + "/manifest.json"}
	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0].Label, "[RD+]") {
		t.Fatalf("quería solo la que está en caché: %+v", got)
	}
}

// Una fuente debrid que redirige a un vídeo de aviso de Torrentio
// ("downloading", "limits exceeded") falla: se pasa a la siguiente.
func TestSource_VideoDeAvisoFalla(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/resolve/") {
			http.Redirect(w, r, "/videos/downloading_v3.mp4", http.StatusFound)
			return
		}
		http.ServeContent(w, r, "aviso.mp4", time.Time{}, strings.NewReader("vídeo de aviso"))
	}))
	t.Cleanup(srv.Close)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	key := s.registerStream(Stream{URL: srv.URL + "/resolve/realdebrid/KEY/a/1"})
	_, err := s.Source(context.Background(), key)
	if err == nil || !strings.Contains(err.Error(), "downloading_v3.mp4") {
		t.Fatalf("quería el error del aviso: %v", err)
	}
	if strings.Contains(err.Error(), "KEY") {
		t.Errorf("el error lleva la clave del debrid: %v", err)
	}
}

// Ajustes dice qué da cada add-on: solo torrents, o enlaces de un debrid.
func TestSources_QueDaCadaAddon(t *testing.T) {
	debridSrv, _ := fakeAddon(t, map[string]string{
		"/manifest.json":               `{"id":"tio-rd","name":"Torrentio RD","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt0816692.json": `{"streams":[{"name":"[RD+] Torrentio","url":"https://rd.example/x"}]}`,
	})
	links, _ := fakeAddon(t, map[string]string{
		"/manifest.json":               `{"id":"l","name":"Links","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt0816692.json": `{"streams":[{"name":"720p","url":"https://cdn.example/p.mp4"}]}`,
	})
	s := newTestService(nil, &memStore{})
	s.builtin = []string{torrentioAddon(t), debridSrv.URL + "/manifest.json", links.URL + "/manifest.json"}
	got, err := s.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Kind != KindTorrents || got[1].Kind != KindDebrid || got[2].Kind != "" {
		t.Errorf("kinds: %q %q %q", got[0].Kind, got[1].Kind, got[2].Kind)
	}
	if got[0].TorrentEngine {
		t.Error("sin motor no puede decir que los ve")
	}
}

// Un add-on que no responde al mirar qué da no se vuelve a preguntar en
// cada apertura de Ajustes.
func TestKind_FalloSeRecuerda(t *testing.T) {
	srv, calls := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"x","name":"X","resources":["stream"],"types":["movie"]}`,
	})
	s := newTestService(nil, &memStore{})
	s.builtin = []string{srv.URL + "/manifest.json"}
	for range 2 {
		if _, err := s.Sources(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for _, c := range *calls {
		if strings.Contains(c, "/stream/") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("preguntó %d veces", n)
	}
}

// Las fuentes (Torrentio con debrid) también: sin User-Agent daban 403.
// El que pida el add-on (proxyHeaders) manda.
func TestStreamClient_UserAgent(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = append(got, r.UserAgent())
	}))
	t.Cleanup(srv.Close)
	c := &http.Client{Transport: userAgent{http.DefaultTransport}}
	for _, ua := range []string{"", "VLC/3"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if len(got) != 2 || got[0] != "HubPlay" || got[1] != "VLC/3" {
		t.Errorf("user agents: %v", got)
	}
}

// Los torrents van por seeders (los que tienen más gente arrancan y no se
// quedan sin pares) y los que no caben en el disco no se ofrecen.
func TestStreams_TorrentsPorSeedersYQueQuepan(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"t","name":"Torrentio","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[
			{"name":"4k","title":"Remux\n👤 900 💾 58.22 GB","infoHash":"` + ih1 + `"},
			{"name":"1080p","title":"A\n👤 12 💾 2.1 GB","infoHash":"` + ih2 + `"},
			{"name":"1080p","title":"B\n👤 300 💾 4 GB","infoHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`,
	})
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	s.SetTorrents(true)
	s.SetTorrentDisk(func() (int64, error) { return 25 << 30, nil })
	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.HasPrefix(got[0].Label, "1080p · B") || !strings.HasPrefix(got[1].Label, "1080p · A") {
		t.Fatalf("quería B (300) y A (12), sin el de 58 GB: %+v", got)
	}
}

// Con gente de sobra manda la calidad: la más compartida de un estreno es la
// grabada en el cine, y un 4K de 60 GB iba por delante del 1080p.
func TestStreams_OrdenDeLosTorrents(t *testing.T) {
	want := []string{"1080p a", "1080p b", "4k", "720p", "pocos", "cine"}
	seeds := map[string]int{"1080p a": 220, "1080p b": 90, "4k": 310, "720p": 500, "pocos": 5, "cine": 900}
	names := map[string]string{"4k": "Peli 2160p REMUX", "720p": "Peli 720p", "pocos": "Peli 1080p", "cine": "Peli 1080p HDCAM"}
	var streams []Stream
	for i, k := range []string{"cine", "720p", "4k", "1080p b", "pocos", "1080p a"} {
		streams = append(streams, Stream{
			Name: k, Title: fmt.Sprintf("%s\n👤 %d", cmp.Or(names[k], "Peli 1080p"), seeds[k]), InfoHash: fmt.Sprintf("%040d", i),
		})
	}
	body, _ := json.Marshal(map[string]any{"streams": streams})
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json":         `{"id":"t","name":"Torrentio","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": string(body),
	})
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	s.SetTorrents(true)
	res, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range res {
		name, _, _ := strings.Cut(c.Label, " · ")
		got = append(got, name)
	}
	if !slices.Equal(got, want) {
		t.Errorf("orden %v, quiero %v", got, want)
	}
}

// El tráiler de Cinemeta (el primero de YouTube) cuando TMDb no da otro;
// un id raro no llega al iframe.
func TestMeta_TrailerKey(t *testing.T) {
	m := Meta{Trailers: []Trailer{{Source: "x\"><script>", Type: "Trailer"}, {Source: "LY19rHKAaAg", Type: "Trailer"}}}
	if got := m.TrailerKey(); got != "LY19rHKAaAg" {
		t.Fatalf("%q", got)
	}
	if (Meta{}).TrailerKey() != "" {
		t.Error("sin tráiler")
	}
}
