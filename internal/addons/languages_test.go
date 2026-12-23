package addons

import (
	"context"
	"strings"
	"testing"

	"hubplay/internal/domain"
)

type memLangStore map[string]string

func (m memLangStore) Get(_ context.Context, k string) (string, error) {
	v, ok := m[k]
	if !ok {
		return "", domain.ErrNotFound
	}
	return v, nil
}
func (m memLangStore) Set(_ context.Context, k, v string) error { m[k] = v; return nil }

// "Solo castellano": no salen las fuentes en otro idioma, ni las que solo
// dicen "multi" o llevan 🇪🇸 entre muchas banderas (eran subtítulos: al
// prepararlas sonaban en inglés); la que resultó no tenerlo al
// prepararla, tampoco. Se recuerda al reiniciar.
func TestLanguages_SoloLosElegidos(t *testing.T) {
	srv, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["stream"],"types":["movie"]}`,
		"/stream/movie/tt1.json": `{"streams":[
			{"name":"1080p","title":"Peli Castellano","url":"https://cdn.example/es.mkv"},
			{"name":"1080p","title":"Peli English","url":"https://cdn.example/en.mkv"},
			{"name":"720p","title":"Peli MULTI","url":"https://cdn.example/multi.mkv"},
			{"name":"1080p","title":"Peli CAKES | 🇬🇧 / 🇯🇵 / 🇷🇺 / 🇮🇹 / 🇵🇹 / 🇪🇸 / 🇰🇷 / 🇨🇳 / 🇫🇷","url":"https://cdn.example/subs.mkv"},
			{"name":"720p","title":"Peli 🇪🇸 / 🇬🇧","url":"https://cdn.example/miente.mkv"}]}`,
	})
	store := memLangStore{}
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})
	s.UseLanguages(context.Background(), store)
	if _, err := s.SetLanguages(context.Background(), []string{"spa"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Streams(context.Background(), "movie", "tt1")
	if len(got) != 2 || got[0].Label != "1080p · Peli Castellano" || got[1].Label != "720p · Peli 🇪🇸 / 🇬🇧" {
		t.Fatalf("quería castellano y la dual con 🇪🇸: %+v", got)
	}
	s.WrongLanguage(got[1].Key) // al prepararla: solo inglés
	got, _ = s.Streams(context.Background(), "movie", "tt1")
	if len(got) != 1 {
		t.Fatalf("la que mintió sigue saliendo: %+v", got)
	}

	again := newTestService(nil, &memStore{})
	again.UseLanguages(context.Background(), store)
	if l := again.Languages(); len(l) != 1 || l[0] != "spa" {
		t.Errorf("no se recordó: %v", l)
	}
	if _, err := s.SetLanguages(context.Background(), []string{"klingon"}); err == nil {
		t.Error("idioma no admitido aceptado")
	}
}

// El texto distingue castellano de latino: "Español Latino" y 🇲🇽 son
// latino; "Castellano", 🇪🇸 o los dos, castellano (y latino).
func TestStreamLangs_CastellanoYLatino(t *testing.T) {
	cases := map[string]string{
		"Peli 1080p Español Latino": "lat",
		"Peli 🇲🇽":                   "lat",
		"Peli Castellano":           "spa",
		"Peli 🇪🇸":                   "spa",
		"Peli Spanish":              "spa",
		"Peli Castellano + Latino":  "spa,lat",
		"Peli 🇪🇸 / 🇲🇽":              "spa,lat",
	}
	for title, want := range cases {
		if got := strings.Join(streamLangs(Stream{Title: title}), ","); got != want {
			t.Errorf("%q: %s want %s", title, got, want)
		}
	}
}
