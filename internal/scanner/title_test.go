package scanner

import (
	"context"
	"os"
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

func TestParseReleaseName(t *testing.T) {
	tests := []struct {
		in    string
		title string
		year  int
		tmdb  string
	}{
		{"Dune.Part.Two.2024.1080p.WEB-DL", "Dune Part Two", 2024, ""},
		{"Blade.Runner.2049.2017.2160p", "Blade Runner 2049", 2017, ""},
		{"The Matrix (1999)", "The Matrix", 1999, ""},
		{"1917 (2019)", "1917", 2019, ""},
		{"Peli.Sin.Anio.1080p.BluRay.x265", "Peli Sin Anio", 0, ""},
		{"Dune (2021) [tmdbid-438631]", "Dune", 2021, "438631"},
		{"Breaking Bad {tmdb-1396}", "Breaking Bad", 0, "1396"},
		{"Charlotte's Web", "Charlotte's Web", 0, ""},
		{"movie", "movie", 0, ""},
	}
	for _, tt := range tests {
		got := parseReleaseName(tt.in)
		if got.Title != tt.title || got.Year != tt.year || got.TMDbID != tt.tmdb {
			t.Errorf("parseReleaseName(%q) = %+v, want %q/%d/%q", tt.in, got, tt.title, tt.year, tt.tmdb)
		}
	}
}

// idProvider no encuentra nada buscando; solo responde por id.
type idProvider struct {
	searchRecorder
	fetched []string
}

func (p *idProvider) FetchMetadata(_ context.Context, id string, _ provider.ItemType) (*provider.MetadataResult, error) {
	p.fetched = append(p.fetched, id)
	return &provider.MetadataResult{Title: "Dune: Parte uno", Year: 2021, ContentRating: "12", ExternalIDs: map[string]string{"tmdb": id}}, nil
}

func TestEnrichMetadata_UsesTMDbIDFromFolder(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	p := &idProvider{}
	s.providers = p

	dir := filepath.Join(t.TempDir(), "Dune (2021) [tmdbid-438631]")
	createFileMkdir(t, filepath.Join(dir, "Dune.mkv"), "x")
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "movies", Paths: []string{filepath.Dir(dir)}}
	if _, err := s.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	if len(p.fetched) != 1 || p.fetched[0] != "438631" || len(p.queries) != 0 {
		t.Errorf("fetched %v, queries %v: want fetch 438631 sin buscar", p.fetched, p.queries)
	}
	items, _, _ := itemRepo.List(context.Background(), librarymodel.ItemFilter{LibraryID: "lib-test", Limit: 10})
	if len(items) != 1 || items[0].Title != "Dune: Parte uno" {
		t.Errorf("items = %+v", items)
	}
}

func TestEnrichMetadata_FallsBackToFolderName(t *testing.T) {
	s, _, _ := newTestScanner(t)
	rec := &searchRecorder{}
	s.providers = rec

	dir := filepath.Join(t.TempDir(), "The Matrix (1999)")
	createFileMkdir(t, filepath.Join(dir, "movie.mkv"), "x")
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "movies", Paths: []string{filepath.Dir(dir)}}
	if _, err := s.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	var asked bool
	for _, q := range rec.queries {
		if q.Title == "The Matrix" && q.Year == 1999 {
			asked = true
		}
	}
	if !asked {
		t.Errorf("queries = %+v, want una con The Matrix/1999", rec.queries)
	}
}

func TestEnrichMetadata_SeriesFolderGetsCleanTitle(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	rec := &searchRecorder{}
	s.providers = rec

	root := t.TempDir()
	dir := filepath.Join(root, "Breaking Bad (2008)", "Season 01")
	createFileMkdir(t, filepath.Join(dir, "S01E01.mkv"), "x")
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}
	if _, err := s.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	if len(rec.queries) == 0 || rec.queries[0].Title != "Breaking Bad" || rec.queries[0].Year != 2008 {
		t.Errorf("queries = %+v, want Breaking Bad/2008", rec.queries)
	}
	series, _, _ := itemRepo.List(context.Background(), librarymodel.ItemFilter{LibraryID: "lib-test", Type: "series", Limit: 10})
	if len(series) != 1 || series[0].Title != "Breaking Bad" {
		t.Errorf("series = %+v", series)
	}
}

func createFileMkdir(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	createFile(t, path, content)
}

// Películas identificadas con una versión anterior se quedaron con el
// nombre del fichero ("Misión imposible (1996)") aunque tienen id de
// TMDb, imágenes y sinopsis: como ya tienen imágenes no se volvían a
// enriquecer. El escaneo pone el título de TMDb, una sola vez, y a las
// bloqueadas solo la edad, que no se edita a mano.
func TestEnrichIfMissing_TituloDelFicheroPasaAlDeTMDb(t *testing.T) {
	s, itemRepo, _ := newTestScanner(t)
	p := &idProvider{}
	s.providers = p
	ctx := context.Background()

	now := time.Now()
	mk := func(id, title string) *librarymodel.Item {
		it := &librarymodel.Item{ID: id, LibraryID: "lib-test", Type: "movie", Title: title, SortTitle: title,
			Path: "/media/" + title + ".mkv", AddedAt: now, UpdatedAt: now, IsAvailable: true}
		if err := itemRepo.Create(ctx, it); err != nil {
			t.Fatal(err)
		}
		if err := s.images.Create(ctx, &librarymodel.Image{ID: "img-" + id, ItemID: id, Type: "primary", Path: "/x.jpg", IsPrimary: true, AddedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := s.externalIDs.Upsert(ctx, &librarymodel.ExternalID{ItemID: id, Provider: "tmdb", ExternalID: "438631"}); err != nil {
			t.Fatal(err)
		}
		return it
	}
	raw := mk("m1", "Dune (2021) [BDRip 1080p]")
	locked := mk("m2", "Dune (2021)")
	if err := s.metaLocks.Lock(ctx, "m2"); err != nil {
		t.Fatal(err)
	}

	s.enrichIfMissing(ctx, raw)
	s.enrichIfMissing(ctx, locked)
	got, _ := itemRepo.GetByID(ctx, "m1")
	if got.Title != "Dune: Parte uno" || got.SortTitle != "dune: parte uno" {
		t.Errorf("título = %q / %q", got.Title, got.SortTitle)
	}
	if l, _ := itemRepo.GetByID(ctx, "m2"); l.Title != "Dune (2021)" {
		t.Errorf("con bloqueo no se toca: %q", l.Title)
	}
	for _, id := range []string{"m1", "m2"} {
		if it, _ := itemRepo.GetByID(ctx, id); it.ContentRating != "12" {
			t.Errorf("%s: edad = %q, want 12", id, it.ContentRating)
		}
	}
	if len(p.fetched) != 2 {
		t.Errorf("peticiones a TMDb = %v, want una por película", p.fetched)
	}
	// Ya no es el nombre del fichero: el siguiente escaneo no pregunta.
	s.enrichIfMissing(ctx, got)
	if len(p.fetched) != 2 {
		t.Errorf("segundo escaneo preguntó otra vez: %v", p.fetched)
	}
}
