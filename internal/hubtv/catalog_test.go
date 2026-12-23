package hubtv

import (
	"context"
	"testing"
	"time"

	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

func intp(n int) *int { return &n }

func TestLibraryCatalog(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := context.Background()
	libs := db.NewLibraryRepository(testutil.Driver(), database)
	items := db.NewItemRepository(testutil.Driver(), database)
	values := db.NewItemValueRepository(testutil.Driver(), database)
	now := time.Now()
	if err := libs.Create(ctx, &librarymodel.Library{ID: "lib", Name: "L", ContentType: "movies", ScanMode: "auto",
		ScanInterval: "6h", CreatedAt: now, UpdatedAt: now, Paths: []string{"/m"}}); err != nil {
		t.Fatal(err)
	}
	hour := int64(time.Hour) / 100 // ticks de 100 ns
	mk := func(it librarymodel.Item) {
		it.LibraryID, it.SortTitle, it.AddedAt, it.UpdatedAt = "lib", it.Title, now, now
		if it.Path == "" {
			it.Path = "/m/" + it.ID
		}
		if err := items.Create(ctx, &it); err != nil {
			t.Fatal(err)
		}
		// La clasificación llega con la ficha de TMDb (Update), no al crear.
		if it.ContentRating != "" {
			if err := items.Update(ctx, &it); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk(librarymodel.Item{ID: "m1", Type: "movie", Title: "Una", DurationTicks: 2 * hour, IsAvailable: true, ContentRating: "PG"})
	mk(librarymodel.Item{ID: "m2", Type: "movie", Title: "Borrada", DurationTicks: 2 * hour, IsAvailable: false})
	mk(librarymodel.Item{ID: "m3", Type: "movie", Title: "Excluida", DurationTicks: 2 * hour, IsAvailable: true})
	mk(librarymodel.Item{ID: "m4", Type: "movie", Title: "Adultos", DurationTicks: 2 * hour, IsAvailable: true, ContentRating: "R"})
	mk(librarymodel.Item{ID: "s1", Type: "series", Title: "Serie", IsAvailable: true, Path: ""})
	mk(librarymodel.Item{ID: "s1-0", Type: "season", ParentID: "s1", Title: "Especiales", SeasonNumber: intp(0), IsAvailable: true})
	mk(librarymodel.Item{ID: "s1-1", Type: "season", ParentID: "s1", Title: "T1", SeasonNumber: intp(1), IsAvailable: true})
	mk(librarymodel.Item{ID: "s1-2", Type: "season", ParentID: "s1", Title: "T2", SeasonNumber: intp(2), IsAvailable: true})
	// Creados desordenados: el catálogo los ordena.
	mk(librarymodel.Item{ID: "e22", Type: "episode", ParentID: "s1-2", Title: "2x2", SeasonNumber: intp(2), EpisodeNumber: intp(2), DurationTicks: hour, IsAvailable: true})
	mk(librarymodel.Item{ID: "e12", Type: "episode", ParentID: "s1-1", Title: "1x2", SeasonNumber: intp(1), EpisodeNumber: intp(2), DurationTicks: hour, IsAvailable: true})
	mk(librarymodel.Item{ID: "e11", Type: "episode", ParentID: "s1-1", Title: "1x1", SeasonNumber: intp(1), EpisodeNumber: intp(1), DurationTicks: hour, IsAvailable: true})
	mk(librarymodel.Item{ID: "e21", Type: "episode", ParentID: "s1-2", Title: "2x1", SeasonNumber: intp(2), EpisodeNumber: intp(1), DurationTicks: hour, IsAvailable: true})
	mk(librarymodel.Item{ID: "e01", Type: "episode", ParentID: "s1-0", Title: "Especial", SeasonNumber: intp(0), EpisodeNumber: intp(1), DurationTicks: hour, IsAvailable: true})
	if err := values.SetGenres(ctx, "m1", []string{"Acción"}); err != nil {
		t.Fatal(err)
	}

	credits := db.NewMovieCreditsRepository(testutil.Driver(), database)
	if err := credits.Put(ctx, "m1", 1, 110*60*ticksPerSecond); err != nil {
		t.Fatal(err)
	}
	src := LibraryCatalog{Items: items, Collections: db.NewCollectionRepository(testutil.Driver(), database), Credits: credits}
	all, err := src.Catalog(ctx, Content{ExcludeIDs: []string{"m3"}})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(ms []Movie) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	if got := ids(all.Movies); len(got) != 2 || got[0] != "m4" && got[1] != "m4" {
		t.Errorf("películas: %v (ni la borrada ni la excluida)", got)
	}
	for _, m := range all.Movies {
		// m1 acaba al poco de empezar sus créditos; de m4 no se conocen.
		if want := map[string]time.Duration{"m1": 110*time.Minute + creditsShown, "m4": 2 * time.Hour}[m.ID]; m.Duration != want {
			t.Errorf("%s dura %v, quería %v", m.ID, m.Duration, want)
		}
	}
	if len(all.Series) != 1 {
		t.Fatalf("series: %+v", all.Series)
	}
	var eps []string
	for _, e := range all.Series[0].Episodes {
		eps = append(eps, e.ID)
	}
	if want := []string{"e11", "e12", "e21", "e22"}; len(eps) != 4 || eps[0] != want[0] || eps[1] != want[1] || eps[2] != want[2] || eps[3] != want[3] {
		t.Errorf("episodios en orden y sin especiales: %v", eps)
	}

	kids, _ := src.Catalog(ctx, Content{MaxContentRating: "PG"})
	if got := ids(kids.Movies); len(got) != 1 || got[0] != "m1" {
		t.Errorf("infantil: %v", got)
	}
	// Elegida a mano también respeta la edad.
	if picked, _ := src.Catalog(ctx, Content{ItemIDs: []string{"m4"}, MaxContentRating: "PG"}); len(picked.Movies) != 0 {
		t.Errorf("a mano para niños: %+v", picked.Movies)
	}
	byGenre, _ := src.Catalog(ctx, Content{Genres: []string{"Acción"}})
	if got := ids(byGenre.Movies); len(got) != 1 || got[0] != "m1" || len(byGenre.Series) != 0 {
		t.Errorf("por género: %v %v", got, byGenre.Series)
	}
	picked, _ := src.Catalog(ctx, Content{SeriesIDs: []string{"s1"}})
	if len(picked.Movies) != 0 || len(picked.Series) != 1 {
		t.Errorf("solo la serie: %+v", picked)
	}
	// m2 ya no tiene fichero; "nada", ni ficha.
	if got, err := src.Available(ctx, []string{"m1", "m2", "nada"}); err != nil || len(got) != 1 || got["m1"] != "lib" {
		t.Errorf("disponibles: %v %v", got, err)
	}
}

func TestAirTime(t *testing.T) {
	const min = 60 * ticksPerSecond
	for name, c := range map[string]struct {
		credits int64
		want    time.Duration
	}{
		"sin créditos conocidos": {0, 100 * time.Minute},
		"corta al empezar":       {93 * min, 93*time.Minute + creditsShown},
		"por nada no se corta":   {99*min + min/2, 100 * time.Minute},
	} {
		if got := airTime(100*min, c.credits); got != c.want {
			t.Errorf("%s: %v, quería %v", name, got, c.want)
		}
	}
}
