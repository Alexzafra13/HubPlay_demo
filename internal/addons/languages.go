package addons

import (
	"context"
	"slices"
	"strings"

	"hubplay/internal/domain"
)

// Idiomas de las fuentes: el admin elige cuáles quiere (p. ej. solo
// castellano) y lo demás no se ofrece. Se mira dos veces: por lo que dice
// el texto de la fuente al listar, y por las pistas reales del fichero al
// prepararla (el texto miente: "Español" en un fichero solo en inglés).

// LangStore: dónde se guarda la elección (app_settings).
type LangStore interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

const langsKey = "addons.languages"

// SourceLanguages: los que se pueden elegir (ISO 639-2, como streamLangs;
// "spa" es castellano y "lat" español latino).
var SourceLanguages = []string{"spa", "lat", "eng", "fre", "ita", "ger", "por", "jpn", "kor", "rus", "hin"}

// UseLanguages carga la elección guardada.
func (s *Service) UseLanguages(ctx context.Context, store LangStore) {
	v, _ := store.Get(ctx, langsKey) // sin fila: todas
	s.mu.Lock()
	s.langStore = store
	s.langs = parseLangs(v)
	s.mu.Unlock()
}

func parseLangs(v string) []string {
	out := []string{}
	for l := range strings.SplitSeq(v, ",") {
		if l = strings.TrimSpace(l); slices.Contains(SourceLanguages, l) && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// Languages: los idiomas elegidos; vacío, todos.
func (s *Service) Languages() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.langs)
}

// SetLanguages guarda la elección. Lo que no se sabía de qué idioma era
// se vuelve a mirar con la nueva.
func (s *Service) SetLanguages(ctx context.Context, langs []string) ([]string, error) {
	for _, l := range langs {
		if !slices.Contains(SourceLanguages, l) {
			return nil, domain.NewInvalidInput("INVALID_LANGUAGE", "idioma no admitido: "+l)
		}
	}
	clean := parseLangs(strings.Join(langs, ","))
	s.mu.Lock()
	store := s.langStore
	s.mu.Unlock()
	if store != nil {
		if err := store.Set(ctx, langsKey, strings.Join(clean, ",")); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.langs = clean
	clear(s.avail.known) // con otros idiomas cambia qué tiene fuente
	s.mu.Unlock()
	return clean, nil
}

// wantedLang: la fuente confirma alguno de los idiomas elegidos
// (langMatch). Con s.mu tomado.
func (s *Service) wantedLang(st Stream) bool {
	return len(s.langs) == 0 || langMatch(st, s.langs) != ""
}

// LanguagesFor: los que se exigen a esa fuente; a las propias, ninguno.
func (s *Service) LanguagesFor(key string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streams[key].st.own {
		return nil
	}
	return slices.Clone(s.langs)
}

// WrongLanguage: al prepararla, la fuente no tenía ninguno de los idiomas
// elegidos. No se vuelve a ofrecer.
func (s *Service) WrongLanguage(key string) {
	s.mu.Lock()
	s.wrongLang[key] = true
	s.mu.Unlock()
}
