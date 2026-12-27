package scanner

import (
	"context"
	"slices"
	"strings"
	"testing"
	"unicode"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

type film struct {
	id, title, orig string
	year, minutes   int
}

// catalog busca como TMDb: todas las palabras tienen que estar en el título
// o en el original, y el año también vale con uno de diferencia (cuentan los
// estrenos de otros países). En orden de popularidad.
type catalog struct {
	stubProvider
	films    []film
	searches int
	alt      map[string][]string // id → títulos en otros países
}

func (c *catalog) AltTitles(_ context.Context, id string, _ provider.ItemType) ([]string, error) {
	return c.alt[id], nil
}

func (c *catalog) SearchMetadata(_ context.Context, q provider.SearchQuery) ([]provider.SearchResult, error) {
	c.searches++
	var out []provider.SearchResult
	for _, f := range c.films {
		if yearGap(q.Year, f.year) > 1 {
			continue
		}
		for _, t := range append([]string{f.title, f.orig}, c.alt[f.id]...) {
			// Como TMDb: "III" y "3" son palabras distintas.
			if words := func(s string) map[string]bool {
				return wordSet(strings.FieldsFunc(sortTitle(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
			}; containsAll(words(t), words(q.Title)) {
				out = append(out, provider.SearchResult{ExternalID: f.id, Title: f.title, OriginalTitle: f.orig, Year: f.year})
				break
			}
		}
	}
	return out, nil
}

func (c *catalog) FetchMetadata(_ context.Context, id string, _ provider.ItemType) (*provider.MetadataResult, error) {
	i := slices.IndexFunc(c.films, func(f film) bool { return f.id == id })
	if i < 0 {
		return nil, nil
	}
	f := c.films[i]
	return &provider.MetadataResult{Title: f.title, Year: f.year, RuntimeMinutes: f.minutes, ExternalIDs: map[string]string{"tmdb": id}}, nil
}

func (c *catalog) FindByIMDb(_ context.Context, imdb string, _ provider.ItemType) (string, error) {
	return map[string]string{"tt1160419": "dune-2021"}[imdb], nil
}

func newCatalog() *catalog {
	return &catalog{films: []film{
		{"aladdin-2019", "Aladdín", "Aladdin", 2019, 128}, {"aladdin-1992", "Aladdín", "Aladdin", 1992, 90},
		{"dune-2021", "Dune", "Dune", 2021, 155}, {"dune-1984", "Dune", "Dune", 1984, 137}, {"dune-2", "Dune: Parte dos", "Dune: Part Two", 2024, 166},
		{"gladiator", "Gladiator (El gladiador)", "Gladiator", 2000, 155}, {"gladiator-2", "Gladiator II", "Gladiator II", 2024, 148},
		{"rocky", "Rocky", "Rocky", 1976, 120}, {"rocky-2", "Rocky II", "Rocky II", 1979, 119},
		{"ww", "Wonder Woman", "Wonder Woman", 2017, 141}, {"ww84", "Wonder Woman 1984", "Wonder Woman 1984", 2020, 151},
		{"br", "Blade Runner", "Blade Runner", 1982, 117}, {"br2049", "Blade Runner 2049", "Blade Runner 2049", 2017, 164},
		{"padrino", "El padrino", "The Godfather", 1972, 175}, {"padrino-2", "El padrino: Parte II", "The Godfather Part II", 1974, 202},
		{"titanic", "Titanic", "Titanic", 1997, 194}, {"origen", "Origen", "Inception", 2010, 148},
		{"toy", "Toy Story", "Toy Story", 1995, 81}, {"toy-4", "Toy Story 4", "Toy Story 4", 2019, 100},
		{"nieve", "La sociedad de la nieve", "La sociedad de la nieve", 2023, 144}, {"rec-2", "[REC]²", "[REC] 2", 2009, 85},
		{"jungla", "Jungla de cristal", "Die Hard", 1988, 132},
		{"duro-1995", "Duro de matar", "Die Hard Dying", 1995, 90},
		{"corto", "Las aventuras de Bo Peep", "Lamp Life", 2020, 7},
		{"torrente", "Torrente, el brazo tonto de la ley", "Torrente, el brazo tonto de la ley", 1998, 97},
		{"torrente-2", "Torrente 2: Misión en Marbella", "Torrente 2: Misión en Marbella", 2001, 99},
		{"infinity", "Vengadores: Infinity War", "Avengers: Infinity War", 2018, 149},
		{"sw-1", "La guerra de las galaxias. Episodio I: La amenaza fantasma", "Star Wars: Episode I - The Phantom Menace", 1999, 136},
		{"12-monos", "12 monos", "Twelve Monkeys", 1995, 129},
		{"terminator-3", "Terminator 3: La rebelión de las máquinas", "Terminator 3: Rise of the Machines", 2003, 109},
		{"cars", "Cars", "Cars", 2006, 116}, {"2012", "2012", "2012", 2009, 158},
	}, alt: map[string][]string{"jungla": {"Duro de matar", "Piège de cristal"}, "origen": {"El origen"}, "corto": {"Toy Story: Lamp Life"}, "sw-1": {"Star Wars Episodio I La amenaza fantasma"}}}
}

// Nombres como los que se ven en una biblioteca de verdad. Un "" es mejor
// que otra película: se ve sin identificar y se arregla a mano.
func TestEnrichMetadata_NombresReales(t *testing.T) {
	for _, tt := range []struct {
		path    string
		minutes int
		want    string
	}{
		// La entrega, en cifras, en romanos o con palabras.
		{"/p/Gladiator 2.mkv", 0, "gladiator-2"},
		{"/p/Rocky 2 [BluRay 1080p][Castellano].mkv", 0, "rocky-2"},
		{"/p/El Padrino Parte 2.mkv", 0, "padrino-2"},
		{"/p/Dune Parte Dos 2024 [4K].mkv", 0, "dune-2"},
		{"/p/Toy Story 1.avi", 0, "toy"},
		{"/p/Toy Story (2020).mkv", 0, "toy"},
		{"/p/Cars 3.mkv", 0, ""},
		{"/p/Terminator III La rebelion de las maquinas.mkv", 0, "terminator-3"},
		{"/p/Terminator III.mkv", 0, "terminator-3"},
		// Un número del título que parece año.
		{"/p/Wonder.Woman.1984.1080p.mkv", 0, "ww84"},
		{"/p/Blade.Runner.2049.2160p.mkv", 0, "br2049"},
		{"/p/2012.2009.BDRip.mkv", 0, "2012"},
		{"/p/Titanic.1920x1080.mkv", 0, "titanic"},
		// El año está en la carpeta.
		{"/p/Dune (1984)/dune.mkv", 0, "dune-1984"},
		{"/p/Aladdin (1992)/Aladdin.mkv", 0, "aladdin-1992"},
		// Sin año en ningún sitio, la que dura lo mismo.
		{"/p/Aladdin.mkv", 91, "aladdin-1992"},
		{"/p/Aladdin.mkv", 127, "aladdin-2019"},
		{"/p/Aladdin.mkv", 0, "aladdin-2019"},
		// Lo que añaden las webs y las ediciones.
		{"/p/www.sitio.org - La Sociedad de la Nieve.mkv", 0, "nieve"},
		{"/p/La.Sociedad.de.la.Nieve.MicroHD.www.sitio.vg.mkv", 0, "nieve"},
		{"/p/Titanic Version Extendida.mkv", 0, "titanic"},
		{"/p/Titanic (Castellano) (1997).mkv", 0, "titanic"},
		{"/p/Origen - Inception (2010).mkv", 0, "origen"},
		{"/p/[REC] 2 (2009).mkv", 0, "rec-2"},
		// El título de otro país.
		{"/p/Duro de matar (1988).mkv", 0, "jungla"},
		{"/p/El Origen.mkv", 0, "origen"},
		// El orden en la saga no es del título.
		{"/p/Star Wars/01. Star Wars Episodio I, La amenaza fantasma [1999].mkv", 0, "sw-1"},
		{"/p/Torrente/02 Torrente 2.avi", 0, "torrente-2"},
		{"/p/Pixar/7 - Cars.mkv", 0, "cars"},
		{"/p/12 monos.mkv", 0, "12-monos"},
		{"/p/Torrente 2.avi", 0, "torrente-2"},
		{"/p/Los Vengadores Infinity War.mkv", 0, "infinity"},
		{"/p/peli {imdb-tt1160419}.mkv", 0, "dune-2021"},
	} {
		s, items, _ := newTestScanner(t)
		s.providers = newCatalog()
		title := titleFromPath(tt.path)
		item := &librarymodel.Item{ID: "m", LibraryID: "lib-test", Type: "movie", Title: title, SortTitle: title,
			Path: tt.path, DurationTicks: int64(tt.minutes) * 60 * 10_000_000, IsAvailable: true}
		if err := items.Create(t.Context(), item); err != nil {
			t.Fatal(err)
		}
		s.enrichMetadata(t.Context(), item)
		if got := s.tmdbID(t.Context(), "m"); got != tt.want {
			t.Errorf("%s (%d min): %q, quiero %q", tt.path, tt.minutes, got, tt.want)
		}
	}
}

// "Actualizar metadatos" buscaba por el título guardado, que era el de la
// película equivocada, y volvía a ella.
func TestRefreshItemMetadata_CorrigeLaMalIdentificada(t *testing.T) {
	s, items, _ := newTestScanner(t)
	c := newCatalog()
	s.providers = c
	item := &librarymodel.Item{ID: "m", LibraryID: "lib-test", Type: "movie", Title: "Gladiator", SortTitle: "gladiator", Year: 2000,
		Path: "/p/Gladiator 2.mkv", IsAvailable: true}
	if err := items.Create(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	if err := s.externalIDs.Upsert(t.Context(), &librarymodel.ExternalID{ItemID: "m", Provider: "tmdb", ExternalID: "gladiator"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshItemMetadata(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	if got, _ := items.GetByID(t.Context(), "m"); s.tmdbID(t.Context(), "m") != "gladiator-2" || got.Title != "Gladiator II" {
		t.Errorf("sigue como %q (%s)", got.Title, s.tmdbID(t.Context(), "m"))
	}

	// "Identificar" propone por el fichero, no por el título equivocado.
	res, err := s.SearchCandidates(t.Context(), "m", "", 0)
	if err != nil || len(res) != 1 || res[0].ExternalID != "gladiator-2" {
		t.Errorf("candidatos %+v (%v)", res, err)
	}
	// Con el año de la otra película no salía nada.
	if res, _ = s.SearchCandidates(t.Context(), "m", "Rocky II", 2000); len(res) != 1 {
		t.Errorf("con un año equivocado: %+v", res)
	}
}

func TestSearchName_SerieConLaTemporadaEnLaCarpeta(t *testing.T) {
	for in, want := range map[string]string{
		"Loki S01 1080p":                      "Loki",
		"La Casa de Papel - Temporada 1":      "La Casa de Papel",
		"Breaking Bad (Serie Completa)":       "Breaking Bad",
		"The 100":                             "The 100",
		"Los Serrano Temporadas 1-8 [DVDRip]": "Los Serrano",
	} {
		if got := searchName(&librarymodel.Item{Type: "series", Title: in}).Title; got != want {
			t.Errorf("%q: %q, quiero %q", in, got, want)
		}
	}
}

// Escrito a mano en "Identificar", el número vale de las dos formas.
func TestSearchCandidates_NumeroDeLaEntrega(t *testing.T) {
	s, items, _ := newTestScanner(t)
	s.providers = newCatalog()
	if err := items.Create(t.Context(), &librarymodel.Item{ID: "m", LibraryID: "lib-test", Type: "movie", Title: "x", SortTitle: "x"}); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"Terminator III": "terminator-3", "terminator 3": "terminator-3", "Gladiator 2": "gladiator-2", "Gladiator II": "gladiator-2",
	} {
		got, err := s.SearchCandidates(t.Context(), "m", query, 0)
		if err != nil || len(got) != 1 || got[0].ExternalID != want {
			t.Errorf("%s: %+v %v, quiero solo %s", query, got, err, want)
		}
	}
}
