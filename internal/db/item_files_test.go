package db_test

import (
	"context"
	"testing"

	librarymodel "hubplay/internal/library/model"
)

// Lo que ya no está en disco no sale ni cuenta en ningún sitio.
func TestMissingFilesAreNotCounted(t *testing.T) {
	repos := visibilityFixture(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	colID, err := repos.Collections.EnsureCollection(ctx, 1, "Saga", "", "", "")
	must(err)
	studioID, err := repos.Studios.EnsureStudio(ctx, "Estudio", "", nil)
	must(err)
	for _, id := range []string{"peli-pg", "peli-r"} {
		must(repos.Metadata.Upsert(ctx, &librarymodel.Metadata{ItemID: id}))
		must(repos.Collections.SetItemCollection(ctx, id, colID))
		must(repos.Studios.SetItemStudio(ctx, id, studioID))
		must(repos.ItemValues.SetGenres(ctx, id, []string{"Drama"}))
	}
	hide := func(id string) {
		t.Helper()
		it, err := repos.Items.GetByID(ctx, id)
		must(err)
		it.IsAvailable = false
		must(repos.Items.Update(ctx, it))
	}
	hide("peli-r")
	hide("adultos-1x1")

	if cols, err := repos.Collections.List(ctx, "admin"); err != nil || len(cols) != 1 || cols[0].ItemCount != 1 {
		t.Errorf("sagas = %+v, %v; want 1 película", cols, err)
	}
	if studios, err := repos.Studios.List(ctx, "admin"); err != nil || len(studios) != 1 || studios[0].ItemCount != 1 {
		t.Errorf("estudios = %+v, %v; want 1 título", studios, err)
	}
	if genres, err := repos.ItemValues.ListGenres(ctx, "movie"); err != nil || len(genres) != 1 || genres[0].Count != 1 {
		t.Errorf("géneros = %+v, %v; want 1", genres, err)
	}
	if n, err := repos.Items.CountByLibrary(ctx, "casa"); err != nil || n != 7 {
		t.Errorf("biblioteca = %d, %v; want 7 de 9", n, err)
	}
	if eps, err := repos.Items.GetChildren(ctx, "adultos-1"); err != nil || len(eps) != 0 {
		t.Errorf("episodios = %v, %v; want 0", eps, err)
	}
	if counts, err := repos.Items.ChildCountsByParents(ctx, []string{"adultos-1"}); err != nil || counts["adultos-1"] != 0 {
		t.Errorf("cuenta de episodios = %v, %v; want 0", counts, err)
	}
	if total, _, err := repos.UserData.SeriesEpisodeProgress(ctx, "admin", "adultos"); err != nil || total != 0 {
		t.Errorf("episodios por ver = %d, %v; want 0", total, err)
	}

	must(repos.Items.SyncShowAvailability(ctx, "casa"))
	for id, want := range map[string]bool{"adultos": false, "adultos-1": false, "infantil": true, "infantil-1": true} {
		if it, err := repos.Items.GetByID(ctx, id); err != nil || it.IsAvailable != want {
			t.Errorf("%s disponible = %v, %v; want %v", id, it.IsAvailable, err, want)
		}
	}
}

// Al unir dos series no se pierde el favorito de nadie ni sus temporadas.
func TestMerge(t *testing.T) {
	repos := visibilityFixture(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	users := []string{"admin", createTestUser(t, repos.Users, "luis").ID}
	must(repos.UserData.Upsert(ctx, &librarymodel.UserData{UserID: users[0], ItemID: "adultos", IsFavorite: true}))
	must(repos.UserData.Upsert(ctx, &librarymodel.UserData{UserID: users[0], ItemID: "infantil"}))
	must(repos.UserData.Upsert(ctx, &librarymodel.UserData{UserID: users[1], ItemID: "adultos", IsFavorite: true}))
	season, err := repos.Items.GetByID(ctx, "adultos-1")
	must(err)
	n := 7
	season.SeasonNumber = &n
	must(repos.Items.Update(ctx, season))

	must(repos.Items.Merge(ctx, "adultos", "infantil"))

	if _, err := repos.Items.GetByID(ctx, "adultos"); err == nil {
		t.Error("la repetida sigue")
	}
	if season, err := repos.Items.GetByID(ctx, "adultos-1"); err != nil || season.ParentID != "infantil" {
		t.Errorf("temporada: %+v %v", season, err)
	}
	for _, u := range users {
		if ud, err := repos.UserData.Get(ctx, u, "infantil"); err != nil || ud == nil || !ud.IsFavorite {
			t.Errorf("favorito de %s: %+v %v", u, ud, err)
		}
	}
}
