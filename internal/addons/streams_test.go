package addons

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStreams_OrdenPorAddonSoloHTTPYUnoCaidoNoTapa(t *testing.T) {
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[
			{"name":"1080p","title":"Peli.mkv\n💾 2 GB","url":"https://cdn.example/apikey=X/p.mkv","behaviorHints":{"notWebReady":true}},
			{"name":"torrent","infoHash":"abc"},
			{"name":"720p","url":"https://cdn.example/p.mp4"}]}`,
	})
	b, _ := fakeAddon(t, map[string]string{
		"/manifest.json":         `{"id":"b","name":"B","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[{"name":"B","url":"http://otra.example/p.mp4"}]}`,
	})
	caido, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"c","name":"C","resources":["stream"],"types":["movie"]}`,
	})
	s := newTestService(nil, &memStore{})
	s.builtin = []string{caido.URL + "/manifest.json", a.URL + "/manifest.json", b.URL + "/manifest.json"}

	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("quería 3 fuentes HTTP (sin el magnet), hay %+v", got)
	}
	if got[0].Addon != "A" || got[0].Label != "1080p · Peli.mkv" || got[0].WebReady {
		t.Errorf("primera: %+v", got[0])
	}
	if got[1].Label != "720p" || !got[1].WebReady || got[2].Addon != "B" {
		t.Errorf("orden por add-on: %+v", got)
	}
	for _, c := range got {
		if strings.Contains(c.Key, "apikey") || len(c.Key) != 32 {
			t.Errorf("la clave no lleva la URL: %q", c.Key)
		}
	}
}

// rangeServer sirve body con rangos, como un CDN.
func rangeServer(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "p.mp4", time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSource_LeeYSaltaPorRangos(t *testing.T) {
	body := []byte(strings.Repeat("0123456789", 1000))
	srv := rangeServer(t, body)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	key := s.registerStream(Stream{URL: srv.URL + "/p.mp4"})

	src, err := s.Source(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if src.Length() != int64(len(body)) || src.FileName() != "p.mp4" || src.InfoHash() != key {
		t.Fatalf("fuente: len=%d name=%q", src.Length(), src.FileName())
	}
	r := src.Reader()
	defer r.Close() //nolint:errcheck
	if _, err := r.Seek(9995, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	tail, err := io.ReadAll(r)
	if err != nil || string(tail) != "56789" {
		t.Fatalf("tras el salto: %q %v", tail, err)
	}
	if _, err := r.Seek(-10, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if _, err := io.ReadFull(r, buf); err != nil || string(buf) != "012" {
		t.Fatalf("SeekEnd: %q %v", buf, err)
	}

	if _, err := s.Source(context.Background(), "ffffffffffffffffffffffffffffffff"); !errors.Is(err, ErrNoStream) {
		t.Fatalf("clave no entregada: %v", err)
	}
}

// Un origen sin rangos (la mayoría de las fuentes que se descartaban) se
// lee de corrido desde el principio; no se puede saltar.
func TestSource_SinRangosSeLeeDeCorrido(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("todo de golpe"))
	}))
	t.Cleanup(srv.Close)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	src, err := s.Source(context.Background(), s.registerStream(Stream{URL: srv.URL + "/x"}))
	if err != nil {
		t.Fatal(err)
	}
	if !src.Sequential() {
		t.Fatal("debería marcarse de corrido")
	}
	r := src.Reader()
	defer r.Close() //nolint:errcheck
	b, err := io.ReadAll(r)
	if err != nil || string(b) != "todo de golpe" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := r.Seek(3, io.SeekStart); err == nil {
		t.Fatal("no se puede saltar")
	}
}

func TestStreamClient_NoLlegaALaRedLocal(t *testing.T) {
	srv := rangeServer(t, []byte("secreto"))
	s := newTestService(nil, &memStore{}) // cliente de producción
	_, err := s.Source(context.Background(), s.registerStream(Stream{URL: srv.URL + "/p"}))
	if err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("una fuente en loopback debe bloquearse al conectar: %v", err)
	}
}

func TestStreamLangs(t *testing.T) {
	cases := []struct {
		st   Stream
		want string
	}{
		{Stream{Name: "4KHDHub 1080p", Title: "[HubDrive] Inception (2010) 1080p [Hindi DDP 5.1 + English DDP 5.1]\nHindi, English"}, "hin,eng"},
		{Stream{Name: "1080p", Title: "Origen.2010.CASTELLANO.mkv"}, "spa"},
		{Stream{Title: "🇪🇸 / 🇬🇧 MULTI"}, "spa,eng,mul"},
		{Stream{Title: "Inception.2010.1080p.BluRay.x264", BehaviorHints: &BehaviorHints{Filename: "Inception.ESP.mkv"}}, "spa"},
		// Palabras enteras: "Respawn" no es "esp", ni "Hingis" hindi.
		{Stream{Title: "Respawn Hingis 2160p"}, ""},
	}
	for _, c := range cases {
		if got := strings.Join(streamLangs(c.st), ","); got != c.want {
			t.Errorf("%q: %q, quería %q", c.st.Title, got, c.want)
		}
	}
}

// Textos reales de Torrentio: el idioma de los subtítulos contaba como audio y
// se perdía el rato de prepararla para acabar oyéndola en inglés.
func TestLangMatch_SubtitulosNoSonAudio(t *testing.T) {
	for title, want := range map[string]string{
		"Metropolis 1927 - 2010 - 1080p ENG SUBS ESP BY NEMO.mkv\n👤 4\n🇬🇧 / 🇪🇸":     "eng",
		"Metropolis 1927 1080p DEU SUBS ENG ESP POR BY NEMO.mkv\n🇬🇧 / 🇵🇹 / 🇪🇸 / 🇩🇪": "ger",
		"Nosferatu (1922) Cine mudo [HDrip-XviD-AC3-VOS-ESP]\n🇪🇸":                   "",
		"Metropolis 1927 - 480p ENG MULTISUBS BY NEMO.mkv\nMulti Subs / 🇬🇧 / 🇪🇸":    "eng",
		"Peli 2026 1080p VOSE\n🇪🇸":            "",
		"Peli 2026 1080p WEB-DL Spanish Subs": "",
		"La noche de los muertos vivientes [BluRay 1080p][AC3 2.0 Castellano AC3 2.0-Ingles+Subs][ES-EN]\n🇬🇧 / 🇪🇸": "spa,eng",
		"Peli 1080p Castellano Subs":                                  "spa",
		"Charada (1963) [HDrip-AC3][Spanish]\n🇪🇸":                     "spa",
		"Metropolis (1927) DVDRip\n👤 0 💾 1.36 GB ⚙️ MejorTorrent\n🇪🇸": "spa",
	} {
		st := Stream{Title: title}
		if got := strings.Join(audioLangs(st), ","); got != want {
			t.Errorf("%q: %q, quería %q", title, got, want)
		}
		if got := langMatch(st, []string{"spa"}) != ""; got != strings.Contains(want, "spa") {
			t.Errorf("%q: en español = %v", title, got)
		}
	}
}

// Las fuentes que nadie usa en streamsTTL se olvidan al llenarse el mapa;
// las que se siguen usando no.
func TestRegisterStream_OlvidaLasViejas(t *testing.T) {
	s := newTestService(nil, &memStore{})
	now := time.Unix(1_700_000_000, 0)
	s.now = func() time.Time { return now }
	vieja := s.registerStream(Stream{URL: "https://a/vieja.mkv"})
	usada := s.registerStream(Stream{URL: "https://a/usada.mkv"})
	now = now.Add(5 * time.Hour)
	s.mu.Lock()
	s.stream(usada) // se está reproduciendo
	s.mu.Unlock()
	now = now.Add(2 * time.Hour)
	for i := len(s.streams); i < streamsMax; i++ {
		s.registerStream(Stream{URL: "https://a/" + strconv.Itoa(i)})
	}
	if _, ok := s.streams[vieja]; !ok {
		t.Fatal("aún cabía: no se purga")
	}
	s.registerStream(Stream{URL: "https://a/una-más"})
	if _, ok := s.streams[vieja]; ok {
		t.Fatal("la vieja sigue")
	}
	if _, ok := s.streams[usada]; !ok {
		t.Fatal("la usada hace 2 h se ha purgado")
	}
}

// Una fuente que falla no se vuelve a pedir en un rato (el reproductor la
// pedía 3 veces seguidas, ~1 s cada una) y el motivo es el de verdad: un
// 429 no es "sin soporte de rangos".
func TestSource_RecuerdaLasQueFallanConSuMotivo(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	key := s.registerStream(Stream{URL: srv.URL + "/x"})
	for i := 0; i < 3; i++ {
		_, err := s.Source(context.Background(), key)
		if err == nil || !strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "rangos") {
			t.Fatalf("intento %d: %v", i, err)
		}
	}
	if hits != 1 {
		t.Fatalf("la fuente caída se pidió %d veces", hits)
	}
}

// El mismo enlace dado varias veces (otra etiqueta, otro add-on) es una
// sola fuente: el reproductor probaba la misma caída 3 veces.
func TestStreams_SinFuentesRepetidas(t *testing.T) {
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["stream"],"types":["movie"],"idPrefixes":["tt"]}`,
		"/stream/movie/tt1.json": `{"streams":[{"name":"1080p","url":"https://cdn.example/p.mkv"},
		  {"name":"1080p HDR","url":"https://cdn.example/p.mkv"},{"name":"720p","url":"https://cdn.example/q.mkv"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Label != "1080p" || got[1].Label != "720p" {
		t.Fatalf("fuentes: %+v", got)
	}
}

// Un 400 del origen sin más no se podía investigar: el error dice el host
// (no la URL, que lleva claves) y las primeras palabras de su respuesta.
func TestSource_ErrorConHostYMotivo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("<h1>Invalid\\ntoken</h1>"))
	}))
	t.Cleanup(srv.Close)
	s := newTestService(nil, &memStore{})
	s.httpClient = http.DefaultClient
	_, err := s.Source(context.Background(), s.registerStream(Stream{URL: srv.URL + "/v/secreto123"}))
	if err == nil || !strings.Contains(err.Error(), strings.TrimPrefix(srv.URL, "http://")) ||
		!strings.Contains(err.Error(), "Invalid") || strings.Contains(err.Error(), "secreto123") {
		t.Fatalf("%v", err)
	}
}

// Cada fuente lleva su release (bingeGroup) para seguir con la misma en
// el siguiente episodio.
func TestStreams_LlevaLaRelease(t *testing.T) {
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json":              `{"id":"a","name":"A","resources":["stream"],"types":["series"]}`,
		"/stream/series/tt1:1:1.json": `{"streams":[{"name":"1080p","url":"https://cdn.example/e1.mkv","behaviorHints":{"bingeGroup":"torrentio|1080p|Castellano"}}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	got, err := s.Streams(context.Background(), "series", "tt1:1:1")
	if err != nil || len(got) != 1 || got[0].BingeGroup != "torrentio|1080p|Castellano" {
		t.Fatalf("%+v %v", got, err)
	}
}

// Un episodio con torrents y el motor apagado salía "ninguna fuente": el
// informe dice cuántas dio el add-on y por qué no se ofrece cada una, y
// en otros idiomas salen las que quitaba el idioma.
func TestStreamsReport_DicePorQueNoHay(t *testing.T) {
	hash := func(c string) string { return strings.Repeat(c, 40) }
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["stream"],"types":["series"]}`,
		"/stream/series/tt1:1:2.json": `{"streams":[
			{"name":"Torrentio","title":"S01E02 1080p 👤 200 🇪🇸","infoHash":"` + hash("a") + `"},
			{"name":"Torrentio","title":"S01E02 1080p 👤 90","infoHash":"` + hash("b") + `"},
			{"name":"[RD download]","title":"S01E02 Castellano","url":"https://cdn.example/x.mkv"},
			{"name":"Web","title":"S01E02 English","url":"https://cdn.example/en.mkv"},
			{"name":"Web","title":"S01E02 Castellano","url":"https://cdn.example/es.mkv"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	s.langs = []string{"spa"}
	r, err := s.StreamsReport(context.Background(), "series", "tt1:1:2", false)
	if err != nil || r.Found != 5 || len(r.Candidates) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	want := map[string]int{DropTorrents: 1, DropLanguage: 2, DropNotCached: 1}
	for k, v := range want {
		if r.Dropped[k] != v {
			t.Errorf("%s: %d, quiero %d (%v)", k, r.Dropped[k], v, r.Dropped)
		}
	}
	r, _ = s.StreamsReport(context.Background(), "series", "tt1:1:2", true)
	if len(r.Candidates) != 2 || r.Dropped[DropLanguage] != 0 {
		t.Fatalf("en otros idiomas: %+v", r)
	}
}

// Una fuente muerta (sin pares) no se vuelve a ofrecer un rato, tampoco
// en otros idiomas: la web la reintentaba una y otra vez.
func TestStreamsReport_SinLasMuertas(t *testing.T) {
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["stream"],"types":["series"]}`,
		"/stream/series/tt1:1:1.json": `{"streams":[
			{"name":"Web","title":"S01E01 ESP","url":"https://cdn.example/es.mkv"},
			{"name":"Web","title":"S01E01 English","url":"https://cdn.example/en.mkv"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	s.langs = []string{"spa"}
	r, _ := s.StreamsReport(context.Background(), "series", "tt1:1:1", false)
	if len(r.Candidates) != 1 {
		t.Fatalf("%+v", r)
	}
	s.MarkDead(r.Candidates[0].Key, errors.New("sin pares"))
	r, _ = s.StreamsReport(context.Background(), "series", "tt1:1:1", false)
	if len(r.Candidates) != 0 || r.Dropped[DropDead] != 1 {
		t.Fatalf("la muerta sigue: %+v", r)
	}
	r, _ = s.StreamsReport(context.Background(), "series", "tt1:1:1", true)
	if len(r.Candidates) != 1 || r.Candidates[0].Label != "Web · S01E01 English" {
		t.Fatalf("en otros idiomas: %+v", r.Candidates)
	}
}

// Para elegir qué descargar: el peso (del add-on o de su texto) y los
// pares de cada fuente.
func TestStreams_PesoYPares(t *testing.T) {
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[
			{"name":"Web","title":"1080p","url":"https://cdn.example/a.mkv","behaviorHints":{"videoSize":1500000000}},
			{"name":"Web","title":"720p 👤 42 💾 1.5 GB","url":"https://cdn.example/b.mkv"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	got, err := s.Streams(context.Background(), "movie", "tt1")
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Size != 1500000000 || got[1].Size != 3<<29 || got[1].Seeders != 42 || got[0].Seeders != 0 {
		t.Errorf("%+v", got)
	}
}
