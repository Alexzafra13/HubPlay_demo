package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// renamingProvider encuentra cualquier serie y la devuelve con el título
// en otro idioma, como hace TMDb con el idioma configurado.
type renamingProvider struct {
	stubProvider
	title string
}

func (p *renamingProvider) SearchMetadata(_ context.Context, _ provider.SearchQuery) ([]provider.SearchResult, error) {
	return []provider.SearchResult{{ExternalID: "71446"}}, nil
}

func (p *renamingProvider) FetchMetadata(_ context.Context, _ string, _ provider.ItemType) (*provider.MetadataResult, error) {
	return &provider.MetadataResult{Title: p.title, ExternalIDs: map[string]string{"tmdb": "71446"}}, nil
}

func TestScanLibrary_NewEpisodeKeepsSeriesRenamedByTMDb(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	s.providers = &renamingProvider{title: "La casa de papel"}

	root := t.TempDir()
	add := func(rel string) {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		createFile(t, full, rel)
	}
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}

	add("Money Heist/Season 01/Money.Heist.S01E01.mkv")
	if _, err := s.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatal(err)
	}
	// Llega un episodio nuevo de la misma carpeta.
	add("Money Heist/Season 01/Money.Heist.S01E02.mkv")
	if _, err := s.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	series, _, _ := itemRepo.List(context.Background(), librarymodel.ItemFilter{LibraryID: "lib-test", Type: "series", Limit: 10})
	if len(series) != 1 {
		titles := []string{}
		for _, sr := range series {
			titles = append(titles, sr.Title)
		}
		t.Fatalf("series = %v, want una sola", titles)
	}
}

func scanShows(t *testing.T, paths ...string) (*Scanner, []*librarymodel.Item, *librarymodel.Library) {
	t.Helper()
	s, items, _ := newTestScanner(t)
	s.providers = nil
	root := t.TempDir()
	for _, p := range paths {
		createFileMkdir(t, filepath.Join(root, p), p)
	}
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}
	if _, err := s.ScanLibrary(t.Context(), lib); err != nil {
		t.Fatal(err)
	}
	series, _, err := items.List(t.Context(), librarymodel.ItemFilter{LibraryID: "lib-test", Type: "series", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	return s, series, lib
}

// Una carpeta por temporada es una serie, no varias; el año sí distingue.
func TestScanLibrary_UnaCarpetaPorTemporada(t *testing.T) {
	_, series, _ := scanShows(t, "Loki S01 1080p/Loki.S01E01.mkv", "Loki.S02.720p/Loki.S02E01.mkv",
		"Galactica (1978)/S01E01.mkv", "Galactica (2004)/S01E01.mkv")
	if len(series) != 3 {
		for _, sr := range series {
			t.Log(sr.Title)
		}
		t.Errorf("%d series, quiero Loki y las dos Galactica", len(series))
	}
}

// Los episodios que una versión anterior dejó sueltos se colocan solos en
// el siguiente escaneo, sin perder por dónde se iba (el mismo item).
func TestScanLibrary_ColocaLosEpisodiosSueltos(t *testing.T) {
	s, _, lib := scanShows(t, "Aida/Aida T2E07.mkv")
	path := filepath.Join(lib.Paths[0], "Aida", "Aida T2E07.mkv")
	ep, err := s.items.GetByPath(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	ep.SeasonNumber, ep.EpisodeNumber = nil, nil
	if err := s.items.Update(t.Context(), ep); err != nil {
		t.Fatal(err)
	}
	if err := s.items.Move(t.Context(), ep.ID, path, ""); err != nil {
		t.Fatal(err)
	}

	s.providers = &stubProvider{}
	if _, err := s.ScanLibrary(t.Context(), lib); err != nil {
		t.Fatal(err)
	}
	got, err := s.items.GetByPath(t.Context(), path)
	if err != nil || got.ID != ep.ID || got.ParentID == "" || got.EpisodeNumber == nil || *got.EpisodeNumber != 7 {
		t.Errorf("sigue suelto: %+v (%v)", got, err)
	}
}
