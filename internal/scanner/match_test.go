package scanner

import (
	"context"
	"testing"
	"time"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

func TestPickMatch(t *testing.T) {
	r := func(id, title, orig string, year int) provider.SearchResult {
		return provider.SearchResult{ExternalID: id, Title: title, OriginalTitle: orig, Year: year}
	}
	tests := []struct {
		name    string
		q       releaseName
		anyYear bool
		results []provider.SearchResult
		want    string // "" = ninguno convence
	}{
		{"el año decide entre remakes, aunque el remake sea más popular",
			releaseName{Title: "Aladdin", Year: 1992}, false,
			[]provider.SearchResult{r("2019", "Aladdín", "Aladdin", 2019), r("1992", "Aladdín", "Aladdin", 1992)}, "1992"},
		{"título en español del fichero y signos distintos",
			releaseName{Title: "Mision imposible Sentencia mortal Parte 1", Year: 2023}, false,
			[]provider.SearchResult{r("575264", "Misión: Imposible - Sentencia mortal parte uno", "Mission: Impossible - Dead Reckoning Part One", 2023)}, "575264"},
		{"fichero con el título original",
			releaseName{Title: "Mission Impossible", Year: 1996}, false,
			[]provider.SearchResult{r("954", "Misión: Imposible", "Mission: Impossible", 1996)}, "954"},
		{"mismas palabras en otro orden",
			releaseName{Title: "Fast & Furious 2", Year: 2003}, false,
			[]provider.SearchResult{r("584", "2 Fast 2 Furious", "2 Fast 2 Furious", 2003)}, "584"},
		{"un año de diferencia vale (estreno en otro país)",
			releaseName{Title: "1917", Year: 2020}, false,
			[]provider.SearchResult{r("530915", "1917", "1917", 2019)}, "530915"},
		{"título que no se parece: sin identificar",
			releaseName{Title: "Peli Rara", Year: 2010}, false,
			[]provider.SearchResult{r("1", "Otra Cosa Distinta", "Otra Cosa Distinta", 2010)}, ""},
		{"mismo título, año muy distinto: no es esa",
			releaseName{Title: "Dune", Year: 2021}, false,
			[]provider.SearchResult{r("841", "Dune", "Dune", 1984)}, ""},
		{"sin año fiable: el título exacto gana a la secuela del año cercano",
			releaseName{Title: "Toy Story", Year: 2020}, true,
			[]provider.SearchResult{r("301528", "Toy Story 4", "Toy Story 4", 2019), r("862", "Toy Story", "Toy Story", 1995)}, "862"},
		{"sin año en el fichero hace falta el título casi entero",
			releaseName{Title: "Breaking"}, false,
			[]provider.SearchResult{r("1396", "Breaking Bad", "Breaking Bad", 2008)}, ""},
		{"sin año en el fichero, título exacto",
			releaseName{Title: "Breaking Bad"}, false,
			[]provider.SearchResult{r("1396", "Breaking Bad", "Breaking Bad", 2008)}, "1396"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := pickMatch(tt.results, tt.q, tt.anyYear)
			if tt.want == "" {
				if ok {
					t.Errorf("eligió %+v, no debía", got)
				}
				return
			}
			if !ok || got.ExternalID != tt.want {
				t.Errorf("got %+v ok=%v, want %s", got, ok, tt.want)
			}
		})
	}
}

// remakeProvider: TMDb devuelve el remake (más popular) primero.
type remakeProvider struct {
	stubProvider
	fetched []string
}

func (p *remakeProvider) SearchMetadata(_ context.Context, _ provider.SearchQuery) ([]provider.SearchResult, error) {
	return []provider.SearchResult{
		{ExternalID: "420817", Title: "Aladdín", OriginalTitle: "Aladdin", Year: 2019},
		{ExternalID: "812", Title: "Aladdín", OriginalTitle: "Aladdin", Year: 1992},
	}, nil
}

func (p *remakeProvider) FetchMetadata(_ context.Context, id string, _ provider.ItemType) (*provider.MetadataResult, error) {
	p.fetched = append(p.fetched, id)
	return &provider.MetadataResult{Title: "Aladdín", ExternalIDs: map[string]string{"tmdb": id}}, nil
}

// Antes se cogía el primer resultado: "Aladdin (1992)" acababa siendo
// el remake de 2019.
func TestEnrichMetadata_EligeElAñoDelFichero(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	p := &remakeProvider{}
	s.providers = p
	now := time.Now()
	item := &librarymodel.Item{ID: "a1", LibraryID: "lib-test", Type: "movie", Title: "Aladdin [1992]",
		Path: "/media/Aladdin [1992].mkv", AddedAt: now, UpdatedAt: now, IsAvailable: true}
	if err := itemRepo.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	s.enrichMetadata(context.Background(), item)
	if len(p.fetched) != 1 || p.fetched[0] != "812" {
		t.Errorf("fetched %v, want la de 1992 (812)", p.fetched)
	}
}
