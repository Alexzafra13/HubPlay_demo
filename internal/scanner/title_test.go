package scanner

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// searchRecorder guarda lo que el scanner pregunta a TMDb y no encuentra nada.
type searchRecorder struct {
	stubProvider
	queries []provider.SearchQuery
}

func (s *searchRecorder) SearchMetadata(_ context.Context, q provider.SearchQuery) ([]provider.SearchResult, error) {
	s.queries = append(s.queries, q)
	return nil, nil
}

func TestScanLibrary_MovieGetsCleanTitleFromReleaseName(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	rec := &searchRecorder{}
	s.providers = rec

	dir := t.TempDir()
	createFile(t, filepath.Join(dir, "Dune.Part.Two.2024.1080p.WEB-DL.mkv"), "x")
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "movies", Paths: []string{dir}}
	if _, err := s.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	items, _, _ := itemRepo.List(context.Background(), librarymodel.ItemFilter{LibraryID: "lib-test", Limit: 10})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	// Sin match en TMDb se ve el nombre limpio, no el del fichero.
	if items[0].Title != "Dune Part Two" || items[0].Year != 2024 {
		t.Errorf("title/year = %q/%d, want \"Dune Part Two\"/2024", items[0].Title, items[0].Year)
	}
	if len(rec.queries) == 0 || rec.queries[0].Title != "Dune Part Two" || rec.queries[0].Year != 2024 {
		t.Errorf("TMDb query = %+v, want Dune Part Two/2024", rec.queries)
	}
}

func TestEnrichMetadata_CleansRawTitleFromEarlierScan(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	rec := &searchRecorder{}
	s.providers = rec

	now := time.Now()
	item := &librarymodel.Item{
		ID: "m1", LibraryID: "lib-test", Type: "movie",
		Title: "Blade.Runner.2049.2017.2160p", Path: "/media/Blade.Runner.2049.2017.2160p.mkv",
		AddedAt: now, UpdatedAt: now, IsAvailable: true,
	}
	if err := itemRepo.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	s.enrichMetadata(context.Background(), item)

	got, _ := itemRepo.GetByID(context.Background(), "m1")
	if got.Title != "Blade Runner 2049" || got.Year != 2017 {
		t.Errorf("title/year = %q/%d, want \"Blade Runner 2049\"/2017", got.Title, got.Year)
	}

	// Ya limpio: se pregunta tal cual, sin partir "2049" como año.
	rec.queries = nil
	s.enrichMetadata(context.Background(), got)
	if len(rec.queries) == 0 || rec.queries[0].Title != "Blade Runner 2049" || rec.queries[0].Year != 2017 {
		t.Errorf("TMDb query = %+v, want Blade Runner 2049/2017", rec.queries)
	}
}

func TestEnrichMetadata_KeepsTitleThatIsNotTheFileName(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	s.providers = &searchRecorder{}

	now := time.Now()
	item := &librarymodel.Item{
		ID: "m2", LibraryID: "lib-test", Type: "movie",
		Title: "Mr. Smith Goes to Washington", Path: "/media/smith.mkv",
		AddedAt: now, UpdatedAt: now, IsAvailable: true,
	}
	if err := itemRepo.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	s.enrichMetadata(context.Background(), item)

	got, _ := itemRepo.GetByID(context.Background(), "m2")
	if got.Title != "Mr. Smith Goes to Washington" {
		t.Errorf("title = %q, no debía cambiar", got.Title)
	}
}
