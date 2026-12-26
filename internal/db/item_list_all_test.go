package db_test

import (
	"context"
	"fmt"
	"testing"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// List se queda en 100 por página; ListAll los trae todos y en orden.
func TestItemRepository_ListAll(t *testing.T) {
	repos := testutil.NewTestRepos(t)
	ctx := context.Background()
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{ID: "lib", Name: "L", ContentType: "movies"}); err != nil {
		t.Fatal(err)
	}
	for i := range 130 {
		id := fmt.Sprintf("m%03d", i)
		if err := repos.Items.Create(ctx, &librarymodel.Item{ID: id, LibraryID: "lib", Type: "movie", Title: id, SortTitle: id, Path: "/" + id, IsAvailable: true}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repos.Items.ListAll(ctx, librarymodel.ItemFilter{LibraryID: "lib", Type: "movie"})
	if err != nil || len(got) != 130 || got[0].ID != "m000" || got[129].ID != "m129" {
		t.Fatalf("%d items, %v", len(got), err)
	}
}
