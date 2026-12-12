package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

func TestStreamAddonRepository_OrdenDeAltaDuplicadoYBorrado(t *testing.T) {
	repo := db.NewStreamAddonRepository(testutil.Driver(), testutil.NewTestDB(t))
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i, u := range []string{"https://b.example/manifest.json", "https://a.example/manifest.json"} {
		if err := repo.Insert(ctx, db.StreamAddonRow{ManifestURL: u, Name: u, CreatedAt: now.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	err := repo.Insert(ctx, db.StreamAddonRow{ManifestURL: "https://a.example/manifest.json"})
	if !errors.Is(err, db.ErrStreamAddonExists) {
		t.Fatalf("duplicado: quería ErrStreamAddonExists, hay %v", err)
	}

	got, err := repo.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ManifestURL != "https://b.example/manifest.json" {
		t.Fatalf("orden de alta perdido: %+v", got)
	}

	if err := repo.Delete(ctx, "https://b.example/manifest.json"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, "https://nunca.example/manifest.json"); err != nil {
		t.Fatalf("borrar lo que no está no es error: %v", err)
	}
	got, _ = repo.List(ctx)
	if len(got) != 1 {
		t.Fatalf("quedan %d", len(got))
	}
}
