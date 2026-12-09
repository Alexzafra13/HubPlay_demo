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
