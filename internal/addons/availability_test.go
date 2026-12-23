package addons

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAvailability_RecuerdaYSoloOcultaConDosNoSeparados(t *testing.T) {
	a, hits := fakeAddon(t, map[string]string{
		"/manifest.json":              `{"id":"a","name":"A","resources":["stream"],"types":["movie","series"],"idPrefixes":["tt"]}`,
		"/stream/movie/tt1.json":      `{"streams":[{"name":"torrent","infoHash":"abc"},{"url":"https://cdn.example/p.mp4"}]}`,
		"/stream/movie/tt2.json":      `{"streams":[{"name":"torrent","infoHash":"abc"}]}`,
		"/stream/series/tt3:1:1.json": `{"streams":[{"url":"https://cdn.example/e.mp4"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	ctx := context.Background()
	s.avail.once.Do(func() {}) // sin workers: el test comprueba a mano
	base := time.Now()
	clock := base
	s.now = func() time.Time { return clock }

	if _, known := s.Availability("movie", "tt1"); known {
		t.Fatal("la primera vez no se sabe")
	}
	for _, c := range [][2]string{{"movie", "tt1"}, {"movie", "tt2"}, {"series", "tt3"}} {
		s.checkAvailability(ctx, c[0], c[1])
	}
	for id, want := range map[string]bool{"movie|tt1": true, "series|tt3": true} {
		typ, tid, _ := strings.Cut(id, "|")
		if has, known := s.Availability(typ, tid); !known || has != want {
			t.Errorf("%s: has=%v known=%v, quería %v", id, has, known, want)
		}
	}
	// Un "no" solo no oculta: se repite pasado availRetry.
	if _, known := s.Availability("movie", "tt2"); known {
		t.Fatal("un primer no no debería ocultar")
	}
	clock = base.Add(availRetry + time.Minute)
	if _, known := s.Availability("movie", "tt2"); known || !s.avail.pending["movie|tt2"] {
		t.Fatal("pasado el rato debería volver a encolarse")
	}
	s.checkAvailability(ctx, "movie", "tt2")
	if has, known := s.Availability("movie", "tt2"); !known || has {
		t.Fatalf("con dos no se oculta: has=%v known=%v", has, known)
	}
	n := len(*hits)
	s.Availability("movie", "tt1")
	if len(*hits) != n {
		t.Fatal("debería salir de la caché")
	}

	// El "no" caduca antes que el "sí": se vuelve a comprobar, pero
	// mientras sigue oculto.
	clock = base.Add(2 * time.Hour)
	if has, known := s.Availability("movie", "tt2"); !known || has || !s.avail.pending["movie|tt2"] {
		t.Error("el no caducado sigue valiendo mientras se repite")
	}
	if has, known := s.Availability("movie", "tt1"); !known || !has {
		t.Error("el sí sigue valiendo")
	}

	// Un add-on que siempre falla no tapa al resto; si fallan todos, no
	// se sabe.
	caido, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"c","name":"C","resources":["stream"],"types":["movie"]}`,
	})
	s2 := newTestService([]string{a.URL + "/manifest.json", caido.URL + "/manifest.json"}, &memStore{})
	s2.checkAvailability(ctx, "movie", "tt2")
	s2.checkAvailability(ctx, "movie", "tt2")
	if has, known := s2.Availability("movie", "tt2"); !known || has {
		t.Errorf("el caído no debería impedir el no: has=%v known=%v", has, known)
	}
	s4 := newTestService([]string{caido.URL + "/manifest.json"}, &memStore{})
	s4.checkAvailability(ctx, "movie", "tt2")
	s4.checkAvailability(ctx, "movie", "tt2")
	if _, known := s4.Availability("movie", "tt2"); known {
		t.Error("si fallan todos no se sabe")
	}

	// Sin add-ons de fuentes no se apunta nada (Inicio no se vacía).
	cine, _ := fakeAddon(t, map[string]string{"/manifest.json": `{"id":"cinemeta","name":"Cinemeta","resources":["catalog","meta"]}`})
	s3 := newTestService([]string{cine.URL + "/manifest.json"}, &memStore{})
	s3.checkAvailability(ctx, "movie", "tt2")
	if _, known := s3.Availability("movie", "tt2"); known {
		t.Error("sin add-ons de fuentes no debería apuntarse")
	}

	// Un id que ningún add-on de fuentes sirve (el "tmdb:no-content" que
	// da el add-on de TMDb al fallar) no tiene fuente.
	s.checkAvailability(ctx, "movie", "tmdb:no-content")
	clock = clock.Add(availRetry + time.Minute)
	s.checkAvailability(ctx, "movie", "tmdb:no-content")
	if has, known := s.Availability("movie", "tmdb:no-content"); !known || has {
		t.Errorf("id que nadie sirve: has=%v known=%v", has, known)
	}
}

// PenguPlay sin sesión da "https://pengu.uk/signin.mp4" para todo: eso no
// es una fuente, ni para Inicio ni para el reproductor.
func TestAvailability_UnEnlaceQueSaleEnTodosLosTitulosEsRelleno(t *testing.T) {
	relleno := `{"name":"PenguPlay","title":"You must sign in","url":"https://pengu.example/signin.mp4"}`
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json":         `{"id":"a","name":"A","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[` + relleno + `]}`,
		"/stream/movie/tt2.json": `{"streams":[` + relleno + `]}`,
		"/stream/movie/tt3.json": `{"streams":[` + relleno + `,{"url":"https://cdn.example/tt3.mp4"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	s.avail.once.Do(func() {})
	ctx := context.Background()

	s.checkAvailability(ctx, "movie", "tt1")
	s.checkAvailability(ctx, "movie", "tt2")
	s.checkAvailability(ctx, "movie", "tt2")
	if has, known := s.Availability("movie", "tt2"); !known || has {
		t.Errorf("tt2 solo tiene el relleno: has=%v known=%v", has, known)
	}
	if _, known := s.Availability("movie", "tt1"); known {
		t.Error("el sí de tt1 salió del relleno: debe volver a comprobarse")
	}
	got, err := s.Streams(ctx, "movie", "tt3")
	if err != nil || len(got) != 1 {
		t.Fatalf("el reproductor no debe probar el relleno: %+v %v", got, err)
	}
}

// Con "solo castellano", lo que solo está en inglés no se oculta de
// Inicio (con la regla estricta se habría ido casi todo): sale marcado
// "otro idioma". Lo mismo si se ve al abrir la ficha de un episodio.
func TestAvailability_OtroIdiomaNoSeOculta(t *testing.T) {
	a, _ := fakeAddon(t, map[string]string{
		"/manifest.json":              `{"id":"a","name":"A","resources":["stream"],"types":["movie","series"]}`,
		"/stream/movie/tt1.json":      `{"streams":[{"name":"1080p","title":"Peli English","url":"https://cdn.example/en.mkv"}]}`,
		"/stream/movie/tt2.json":      `{"streams":[{"name":"1080p","title":"Peli Castellano","url":"https://cdn.example/es.mkv"}]}`,
		"/stream/series/tt3:1:2.json": `{"streams":[{"name":"1080p","title":"S01E02 English","url":"https://cdn.example/e2.mkv"}]}`,
	})
	s := newTestService([]string{a.URL + "/manifest.json"}, &memStore{})
	s.langs = []string{"spa"}
	ctx := context.Background()
	s.checkAvailability(ctx, "movie", "tt1")
	s.checkAvailability(ctx, "movie", "tt2")
	if has, known := s.Availability("movie", "tt1"); !has || !known || !s.OtherLanguageOnly("movie", "tt1") {
		t.Errorf("solo inglés: has=%v known=%v otro=%v", has, known, s.OtherLanguageOnly("movie", "tt1"))
	}
	if s.OtherLanguageOnly("movie", "tt2") {
		t.Error("la de castellano marcada como otro idioma")
	}
	if _, err := s.StreamsReport(ctx, "series", "tt3:1:2", false); err != nil {
		t.Fatal(err)
	}
	if !s.OtherLanguageOnly("series", "tt3") {
		t.Error("la ficha del episodio no apuntó la serie")
	}
}
