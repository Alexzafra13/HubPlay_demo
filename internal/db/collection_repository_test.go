package db_test

import (
	"context"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

func TestCollectionRepository_EnsureAndList(t *testing.T) {
	database := testutil.NewTestDB(t)
	libRepo := db.NewLibraryRepository(testutil.Driver(), database)
	itemRepo := db.NewItemRepository(testutil.Driver(), database)
	metaRepo := db.NewMetadataRepository(testutil.Driver(), database)
	colRepo := db.NewCollectionRepository(testutil.Driver(), database)
	seedLibraryForItems(t, libRepo)

	// Three movies in the X-Men collection (TMDb 748), one in Toy
	// Story (TMDb 10194). Each gets its own metadata row first so
	// the FK from metadata.collection_id has a target to point at.
	mcuMovies := []string{"item-xmen-1", "item-xmen-2", "item-xmen-3"}
	for _, id := range mcuMovies {
		if err := itemRepo.Create(context.Background(), newTestItem(id, "lib-1", id)); err != nil {
			t.Fatal(err)
		}
		if err := metaRepo.Upsert(context.Background(), &librarymodel.Metadata{ItemID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := itemRepo.Create(context.Background(), newTestItem("item-toystory", "lib-1", "ts")); err != nil {
		t.Fatal(err)
	}
	if err := metaRepo.Upsert(context.Background(), &librarymodel.Metadata{ItemID: "item-toystory"}); err != nil {
		t.Fatal(err)
	}

	xmenID, err := colRepo.EnsureCollection(context.Background(), 748, "X-Men librarymodel.Collection",
		"Mutants band together.", "https://image.tmdb.org/p.png", "https://image.tmdb.org/b.png")
	if err != nil {
		t.Fatalf("ensure xmen: %v", err)
	}
	if xmenID == "" {
		t.Fatal("expected non-empty collection id")
	}
	if xmenID != db.CollectionID(748) {
		t.Errorf("expected canonical id %q, got %q", db.CollectionID(748), xmenID)
	}
	for _, id := range mcuMovies {
		if err := colRepo.SetItemCollection(context.Background(), id, xmenID); err != nil {
			t.Fatalf("link %s: %v", id, err)
		}
	}

	tsID, err := colRepo.EnsureCollection(context.Background(), 10194, "Toy Story librarymodel.Collection", "", "", "")
	if err != nil {
		t.Fatalf("ensure ts: %v", err)
	}
	if err := colRepo.SetItemCollection(context.Background(), "item-toystory", tsID); err != nil {
		t.Fatal(err)
	}

	// Empty name â†’ ("", nil): scanner uses this to keep the link NULL
	// for movies without a TMDb collection match.
	got, err := colRepo.EnsureCollection(context.Background(), 0, "", "", "", "")
	if err != nil {
		t.Errorf("ensure no-match returned error: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty id for no-match, got %q", got)
	}

	// Idempotent: re-ensuring the same tmdb_id with a richer payload
	// keeps the existing row but refreshes overview / artwork (the
	// CASE clauses on the upsert preserve non-empty values rather
	// than overwriting with empty strings).
	repeated, err := colRepo.EnsureCollection(context.Background(), 748, "X-Men librarymodel.Collection",
		"Updated overview.", "https://image.tmdb.org/p2.png", "https://image.tmdb.org/b2.png")
	if err != nil {
		t.Fatalf("re-ensure: %v", err)
	}
	if repeated != xmenID {
		t.Errorf("expected stable id, got %q vs %q", repeated, xmenID)
	}
	xmen, err := colRepo.GetByID(context.Background(), xmenID)
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}
	if xmen == nil {
		t.Fatal("expected x-men collection to exist")
	}
	if xmen.Overview != "Updated overview." {
		t.Errorf("expected overview to refresh, got %q", xmen.Overview)
	}

	// List: both collections surface, ordered by member count desc.
	list, err := colRepo.List(context.Background(), seedAdmin(t, database))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 collections, got %d", len(list))
	}
	if list[0].Name != "X-Men librarymodel.Collection" || list[0].ItemCount != 3 {
		t.Errorf("expected X-Men first with 3 items, got %+v", list[0])
	}
	if list[1].Name != "Toy Story librarymodel.Collection" || list[1].ItemCount != 1 {
		t.Errorf("expected Toy Story second with 1 item, got %+v", list[1])
	}

	// La lista de la saga trae la sinopsis y el progreso de quien la
	// pide (como los episodios), no el de otro usuario.
	if err := metaRepo.Upsert(context.Background(), &librarymodel.Metadata{ItemID: "item-xmen-1", Overview: "Mutantes."}); err != nil {
		t.Fatal(err)
	}
	if err := colRepo.SetItemCollection(context.Background(), "item-xmen-1", xmenID); err != nil {
		t.Fatal(err)
	}
	users := db.NewUserRepository(testutil.Driver(), database)
	userData := db.NewUserDataRepository(testutil.Driver(), database)
	for _, u := range []string{"u-a", "u-b"} {
		if err := users.Create(context.Background(), &authmodel.User{ID: u, Username: u, PasswordHash: "h", Role: "admin", CreatedAt: time.Now(), IsActive: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := userData.UpdateProgress(context.Background(), "u-a", "item-xmen-1", 500, false); err != nil {
		t.Fatal(err)
	}
	if _, err := userData.UpdateProgress(context.Background(), "u-b", "item-xmen-2", 0, true); err != nil {
		t.Fatal(err)
	}
	items, err := colRepo.ListItemsForCollection(context.Background(), xmenID, "u-a")
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 movies in x-men, got %d", len(items))
	}
	byID := map[string]*librarymodel.CollectionItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	if x1 := byID["item-xmen-1"]; x1.Overview != "Mutantes." || x1.PositionTicks != 500 || x1.Completed {
		t.Errorf("xmen-1: %+v", x1)
	}
	if x2 := byID["item-xmen-2"]; x2.Completed {
		t.Errorf("el visto de otro usuario no cuenta: %+v", x2)
	}

	// Missing id â†’ (nil, nil) so the handler returns 404 cleanly.
	missing, err := colRepo.GetByID(context.Background(), "collection:99999999")
	if err != nil {
		t.Errorf("missing id returned error: %v", err)
	}
	if missing != nil {
		t.Errorf("expected nil for missing id, got %+v", missing)
	}
}
