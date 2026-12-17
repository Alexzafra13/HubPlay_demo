package provider

import "testing"

// El tráiler en el idioma de la instalación gana al oficial en inglés; sin
// él, el inglés (antes, con language=es, TMDb no daba ninguno).
func TestPickTrailer_IdiomaPrimero(t *testing.T) {
	vids := []tmdbVideo{
		{Key: "en-official", Site: "YouTube", Type: "Trailer", Official: true, Lang: "en"},
		{Key: "es-trailer", Site: "YouTube", Type: "Trailer", Lang: "es"},
		{Key: "es-teaser", Site: "YouTube", Type: "Teaser", Official: true, Lang: "es"},
	}
	if got := pickTrailer(vids, "es-ES"); got == nil || got.Key != "es-teaser" {
		t.Fatalf("es: %+v", got)
	}
	if got := pickTrailer(vids[:1], "es-ES"); got == nil || got.Key != "en-official" {
		t.Fatalf("sin castellano, el inglés: %+v", got)
	}
	if got := pickTrailer(vids, "en"); got == nil || got.Key != "en-official" {
		t.Fatalf("en: %+v", got)
	}
}

func TestVideoLanguages(t *testing.T) {
	for in, want := range map[string]string{"es-ES": "es,en,null", "fr": "fr,en,null", "en-US": "en,null", "": "en,null"} {
		if got := videoLanguages(in); got != want {
			t.Errorf("%q: %s want %s", in, got, want)
		}
	}
}
