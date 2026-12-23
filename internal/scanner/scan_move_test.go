package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

func rename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

func (r *artworkRig) scanOK(t *testing.T, lib *librarymodel.Library) *ScanResult {
	t.Helper()
	res, err := r.ScanLibrary(context.Background(), lib)
	if err != nil {
		t.Fatal(err)
	}
	if res.Errors != 0 {
		t.Fatalf("scan con %d errores", res.Errors)
	}
	return res
}

func (r *artworkRig) byType(t *testing.T, typ string) []*librarymodel.Item {
	t.Helper()
	items, err := r.items.ListAll(context.Background(), librarymodel.ItemFilter{LibraryID: "lib-test", Type: typ})
	if err != nil {
		t.Fatal(err)
	}
	return items
}

// Mover o renombrar un fichero creaba otro item: se perdía por dónde ibas y
// el viejo se quedaba en la biblioteca.
func TestScan_MovedMovieIsTheSameItem(t *testing.T) {
	r := newArtworkRig(t)
	root := t.TempDir()
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "movies", Paths: []string{root}}
	old := filepath.Join(root, "Dune (2021).mkv")
	createFile(t, old, "dune")
	r.tmdb.search = map[string]string{"Dune": "1"}
	r.tmdb.meta = map[string]provider.MetadataResult{"1": {Title: "Dune: Parte uno", Year: 2021, ContentRating: "12"}}
	r.scanOK(t, lib)
	before := r.byType(t, "movie")[0]

	moved := filepath.Join(root, "Dune (2021)", "Dune (2021) 1080p.mkv")
	rename(t, old, moved)
	r.tmdb.search = nil // el nombre dice lo mismo: no hace falta buscar
	res := r.scanOK(t, lib)

	after := r.byType(t, "movie")
	if len(after) != 1 || after[0].ID != before.ID {
		t.Fatalf("items = %+v, want solo %s", after, before.ID)
	}
	if after[0].Path != moved || !after[0].IsAvailable || after[0].Title != "Dune: Parte uno" {
		t.Errorf("item = %+v", after[0])
	}
	if res.Added != 0 || res.Removed != 0 || res.Updated != 1 {
		t.Errorf("result = %+v, want un actualizado", res)
	}
}

// Renombrar para corregir una película mal identificada la busca otra vez.
func TestScan_RenamedMovieIsIdentifiedAgain(t *testing.T) {
	r := newArtworkRig(t)
	root := t.TempDir()
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "movies", Paths: []string{root}}
	old := filepath.Join(root, "Dune (2021).mkv")
	createFile(t, old, "dune")
	r.tmdb.search = map[string]string{"Dune": "1"}
	r.tmdb.meta = map[string]provider.MetadataResult{"1": {Title: "Dune: Parte uno", Year: 2021}, "2": {Title: "Dune", Year: 1984}}
	r.scanOK(t, lib)
	id := r.byType(t, "movie")[0].ID

	rename(t, old, filepath.Join(root, "Dune (1984).mkv"))
	r.tmdb.search = map[string]string{"Dune": "2"}
	r.scanOK(t, lib)

	got := r.byType(t, "movie")
	if len(got) != 1 || got[0].ID != id || got[0].Title != "Dune" || got[0].Year != 1984 {
		t.Fatalf("items = %+v, want el mismo item como Dune (1984)", got)
	}
}

// Una copia no es un cambio de sitio: las dos siguen existiendo.
func TestScan_CopyIsAnotherItem(t *testing.T) {
	r := newArtworkRig(t)
	root := t.TempDir()
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "movies", Paths: []string{root}}
	createFile(t, filepath.Join(root, "a.mkv"), "same")
	r.scanOK(t, lib)
	createFile(t, filepath.Join(root, "b.mkv"), "same")
	r.scanOK(t, lib)
	if got := r.byType(t, "movie"); len(got) != 2 {
		t.Fatalf("items = %d, want 2", len(got))
	}
}

// Un episodio que cambia de temporada cuelga de la nueva, y la que se queda
// vacía deja de salir.
func TestScan_MovedEpisodeChangesSeason(t *testing.T) {
	r := newArtworkRig(t)
	root := t.TempDir()
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}
	old := filepath.Join(root, "Dark", "Season 01", "S01E01.mkv")
	createFileMkdir(t, old, "x")
	r.scanOK(t, lib)
	id := r.byType(t, "episode")[0].ID

	rename(t, old, filepath.Join(root, "Dark", "Season 02", "S02E03.mkv"))
	r.scanOK(t, lib)

	eps := r.byType(t, "episode")
	if len(eps) != 1 || eps[0].ID != id || *eps[0].SeasonNumber != 2 || *eps[0].EpisodeNumber != 3 {
		t.Fatalf("episodios = %+v", eps)
	}
	for _, season := range r.byType(t, "season") {
		if second := *season.SeasonNumber == 2; season.IsAvailable != second || (eps[0].ParentID == season.ID) != second {
			t.Errorf("temporada %d: disponible=%v", *season.SeasonNumber, season.IsAvailable)
		}
	}
}

// Borrar una serie del disco la dejaba en la biblioteca, vacía. Vuelve si
// vuelven sus ficheros.
func TestScan_SeriesWithoutEpisodesIsHidden(t *testing.T) {
	r := newArtworkRig(t)
	root := t.TempDir()
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}
	createFileMkdir(t, filepath.Join(root, "Lost", "Season 01", "S01E01.mkv"), "lost")
	createFileMkdir(t, filepath.Join(root, "Dark", "Season 01", "S01E01.mkv"), "dark")
	r.scanOK(t, lib)

	visible := func() (titles []string) {
		items, _, err := r.items.List(context.Background(), librarymodel.ItemFilter{LibraryID: "lib-test", OnlyAvailable: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			titles = append(titles, it.Title)
		}
		return titles
	}
	away := filepath.Join(t.TempDir(), "Lost")
	rename(t, filepath.Join(root, "Lost"), away)
	r.scanOK(t, lib)
	if got := visible(); len(got) != 1 || got[0] != "Dark" {
		t.Errorf("sin ficheros: %v, want solo Dark", got)
	}
	rename(t, away, filepath.Join(root, "Lost"))
	r.scanOK(t, lib)
	if got := visible(); len(got) != 2 {
		t.Errorf("al volver: %v, want las dos", got)
	}
}

// Si el escaneo falla antes de empezar, la web se quedaba con el aviso de
// "escaneando".
func TestScan_FailureStillAnnouncesTheEnd(t *testing.T) {
	r := newArtworkRig(t)
	done := make(chan struct{})
	defer r.bus.Subscribe(event.LibraryScanCompleted, func(event.Event) { close(done) })()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.ScanLibrary(ctx, &librarymodel.Library{ID: "lib-test"}); err == nil {
		t.Fatal("want error")
	}
	<-done
}
