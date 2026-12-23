package db_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// seedAdmin crea un admin, que ve todas las bibliotecas.
func seedAdmin(t *testing.T, database *sql.DB) string {
	t.Helper()
	if err := db.NewUserRepository(testutil.Driver(), database).Create(context.Background(), &authmodel.User{
		ID: "admin", Username: "admin", PasswordHash: "x", Role: "admin", CreatedAt: time.Now(), IsActive: true,
	}); err != nil {
		t.Fatal(err)
	}
	return "admin"
}

// visibilityFixture: la familia tiene la biblioteca "casa" y no "secreta".
// "nino" es un perfil de "familia" con tope PG-13.
func visibilityFixture(t *testing.T) *db.Repositories {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	seedAdmin(t, database)
	for _, u := range []authmodel.User{{ID: "familia"}, {ID: "nino", ParentUserID: "familia"}, {ID: "ajeno"}} {
		u.Username, u.PasswordHash, u.Role, u.CreatedAt, u.IsActive = u.ID, "x", "user", now, true
		must(repos.Users.Create(ctx, &u))
	}
	must(repos.Users.SetMaxContentRating(ctx, "nino", "PG-13"))
	for _, lib := range []string{"casa", "secreta"} {
		must(repos.Libraries.Create(ctx, &librarymodel.Library{
			ID: lib, Name: lib, ContentType: "movies", CreatedAt: now, UpdatedAt: now,
		}))
	}
	must(repos.Libraries.GrantAccess(ctx, "familia", "casa"))
	for _, it := range []librarymodel.Item{
		{ID: "peli-pg", LibraryID: "casa", Type: "movie", ContentRating: "PG"},
		{ID: "peli-r", LibraryID: "casa", Type: "movie", ContentRating: "R"},
		{ID: "sin-clasificar", LibraryID: "casa", Type: "movie"},
		{ID: "peli-secreta", LibraryID: "secreta", Type: "movie", ContentRating: "G"},
		{ID: "infantil", LibraryID: "casa", Type: "series", ContentRating: "TV-Y"},
		{ID: "infantil-1", LibraryID: "casa", Type: "season", ParentID: "infantil"},
		{ID: "infantil-1x1", LibraryID: "casa", Type: "episode", ParentID: "infantil-1"},
		{ID: "adultos", LibraryID: "casa", Type: "series", ContentRating: "TV-MA"},
		{ID: "adultos-1", LibraryID: "casa", Type: "season", ParentID: "adultos"},
		{ID: "adultos-1x1", LibraryID: "casa", Type: "episode", ParentID: "adultos-1"},
	} {
		it.Title, it.SortTitle, it.DurationTicks = it.ID, it.ID, 1000
		it.AddedAt, it.UpdatedAt, it.IsAvailable = now, now, true
		must(repos.Items.Create(ctx, &it))
	}
	return repos
}

var (
	allItems = []string{"adultos", "adultos-1", "adultos-1x1", "infantil", "infantil-1", "infantil-1x1",
		"peli-pg", "peli-r", "peli-secreta", "sin-clasificar"}
	familyItems = slices.DeleteFunc(slices.Clone(allItems), func(id string) bool { return id == "peli-secreta" })
	kidItems    = []string{"infantil", "infantil-1", "infantil-1x1", "peli-pg"}
)

func TestVisibleItems(t *testing.T) {
	repos := visibilityFixture(t)
	for user, want := range map[string][]string{
		"admin": allItems, "familia": familyItems, "nino": kidItems, "ajeno": nil, "": nil,
	} {
		visible, err := repos.Libraries.VisibleItems(context.Background(), user, allItems)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for id := range visible {
			got = append(got, id)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q ve %v, quiero %v", user, got, want)
		}
	}
}

// La consulta y librarymodel.AllowedRating tienen que decidir lo mismo.
func TestVisibleItems_MismaEdadQueAllowedRating(t *testing.T) {
	repos, ctx := visibilityFixture(t), context.Background()
	ratings := append(librarymodel.AllowedRatingsAtMost("NC-17"), "", "FSK-16")
	var ids []string
	for _, rating := range ratings {
		id := "edad-" + rating
		ids = append(ids, id)
		if err := repos.Items.Create(ctx, &librarymodel.Item{
			ID: id, LibraryID: "casa", Type: "movie", Title: id, SortTitle: id, ContentRating: rating,
			AddedAt: time.Now(), UpdatedAt: time.Now(), IsAvailable: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, limit := range ratings {
		if err := repos.Users.SetMaxContentRating(ctx, "nino", limit); err != nil {
			t.Fatal(err)
		}
		visible, err := repos.Libraries.VisibleItems(ctx, "nino", ids)
		if err != nil {
			t.Fatal(err)
		}
		for i, rating := range ratings {
			if want := librarymodel.AllowedRating(rating, limit); visible[ids[i]] != want {
				t.Errorf("%q con tope %q: %v, quiero %v", rating, limit, !want, want)
			}
		}
	}
}

// Lo que se empezó o marcó antes de perder el acceso (o de poner el tope)
// no puede seguir saliendo en los raíles.
func TestRailes_SoloLoVisible(t *testing.T) {
	repos, ctx := visibilityFixture(t), context.Background()
	leaves := []string{"adultos-1x1", "infantil-1x1", "peli-pg", "peli-r", "peli-secreta", "sin-clasificar"}
	for _, user := range []string{"familia", "nino", "ajeno"} {
		for _, id := range leaves {
			if _, err := repos.UserData.UpdateProgress(ctx, user, id, 500, false); err != nil {
				t.Fatal(err)
			}
			if err := repos.UserData.SetFavorite(ctx, user, id, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	for user, want := range map[string][]string{
		"familia": {"adultos-1x1", "infantil-1x1", "peli-pg", "peli-r", "sin-clasificar"},
		"nino":    {"infantil-1x1", "peli-pg"},
		"ajeno":   nil,
	} {
		watching, err := repos.UserData.ContinueWatching(ctx, user, 20)
		if err != nil {
			t.Fatal(err)
		}
		favorites, err := repos.UserData.Favorites(ctx, user, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		var gotWatching, gotFavorites []string
		for _, it := range watching {
			gotWatching = append(gotWatching, it.ItemID)
		}
		for _, it := range favorites {
			gotFavorites = append(gotFavorites, it.ItemID)
		}
		slices.Sort(gotWatching)
		slices.Sort(gotFavorites)
		if !slices.Equal(gotWatching, want) {
			t.Errorf("Seguir viendo de %s = %v, quiero %v", user, gotWatching, want)
		}
		if !slices.Equal(gotFavorites, want) {
			t.Errorf("favoritos de %s = %v, quiero %v", user, gotFavorites, want)
		}
	}
}

func TestNextUp_SinAccesoNoSale(t *testing.T) {
	repos := db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	ctx := context.Background()
	seedNextUp(t, repos)
	if err := repos.UserData.MarkPlayed(ctx, "u1", "serie-1x1"); err != nil {
		t.Fatal(err)
	}
	if err := repos.Libraries.RevokeAccess(ctx, "u1", "lib"); err != nil {
		t.Fatal(err)
	}
	items, err := repos.UserData.NextUp(ctx, "u1", 10)
	if err != nil || len(items) != 0 {
		t.Errorf("sin acceso a la biblioteca: %d items, err %v", len(items), err)
	}
}

// Sagas, estudios y filmografías juntan títulos de todas las bibliotecas.
func TestCatalogoCruzado_SoloLoVisible(t *testing.T) {
	repos, ctx := visibilityFixture(t), context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	saga, err := repos.Collections.EnsureCollection(ctx, 1, "Saga", "", "", "")
	must(err)
	studio, err := repos.Studios.EnsureStudio(ctx, "Estudio", "", nil)
	must(err)
	person, _, err := repos.People.EnsureByName(ctx, "Alguien", "actor")
	must(err)
	for _, id := range []string{"peli-pg", "peli-r", "peli-secreta"} {
		must(repos.Metadata.Upsert(ctx, &librarymodel.Metadata{ItemID: id}))
		must(repos.Collections.SetItemCollection(ctx, id, saga))
		must(repos.Studios.SetItemStudio(ctx, id, studio))
		must(repos.People.ReplaceItemPeople(ctx, id, []librarymodel.ItemPersonCredit{{PersonID: person, Role: "actor"}}))
	}
	for user, want := range map[string]int{"admin": 3, "familia": 2, "nino": 1, "ajeno": 0} {
		sagaItems, err := repos.Collections.ListItemsForCollection(ctx, saga, user)
		must(err)
		studioItems, err := repos.Studios.ListItemsForStudio(ctx, studio, user)
		must(err)
		films, err := repos.People.ListFilmographyByPerson(ctx, person, user)
		must(err)
		if len(sagaItems) != want || len(studioItems) != want || len(films) != want {
			t.Errorf("%s: saga %d, estudio %d, filmografía %d; quiero %d",
				user, len(sagaItems), len(studioItems), len(films), want)
		}
		sagas, err := repos.Collections.List(ctx, user)
		must(err)
		studios, err := repos.Studios.List(ctx, user)
		must(err)
		if want == 0 {
			if len(sagas) != 0 || len(studios) != 0 {
				t.Errorf("%s ve %d sagas y %d estudios sin títulos suyos", user, len(sagas), len(studios))
			}
		} else if len(sagas) != 1 || int(sagas[0].ItemCount) != want || len(studios) != 1 || int(studios[0].ItemCount) != want {
			t.Errorf("%s: listas de sagas %+v y estudios %+v, quiero un título de recuento %d", user, sagas, studios, want)
		}
	}
}
