package db_test

import (
	"context"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

// Una fila por título: guardar otra vez la pisa (en una serie, el
// episodio que toca); la lista va de lo último visto a lo primero.
func TestOnlineProgressRepository_GuardaPisaYOrdena(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	u := "u-1"
	testutil.Exec(t, database, `
		INSERT INTO users (id, username, display_name, password_hash, role, is_active, created_at)
		VALUES (?, ?, ?, ?, 'user', TRUE, ?)
	`, u, "ana", "Ana", "$2a$10$fakehash", t0)
	repo := db.NewOnlineProgressRepository(testutil.Driver(), database)

	rows := []db.OnlineProgressRow{
		{UserID: u, Type: "movie", TitleID: "tt1", Title: "Peli", Position: 600, Duration: 6000, UpdatedAt: t0},
		{UserID: u, Type: "series", TitleID: "tt2", EpisodeID: "tt2:1:1", Title: "Serie", Position: 30, Duration: 2400, UpdatedAt: t0.Add(time.Minute)},
		{UserID: u, Type: "series", TitleID: "tt2", EpisodeID: "tt2:1:2", EpisodeLabel: "T1 · E2", Title: "Serie", BingeGroup: "torrentio|1080p", UpdatedAt: t0.Add(2 * time.Minute)},
	}
	for _, r := range rows {
		if err := repo.Upsert(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.List(ctx, u, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].EpisodeID != "tt2:1:2" || got[0].BingeGroup != "torrentio|1080p" || got[1].TitleID != "tt1" || got[1].Position != 600 {
		t.Errorf("lista: %+v", got)
	}
	one, err := repo.Get(ctx, u, "movie", "tt1")
	if err != nil || one == nil || one.Duration != 6000 {
		t.Fatalf("get: %+v %v", one, err)
	}
	if err := repo.Delete(ctx, u, "movie", "tt1"); err != nil {
		t.Fatal(err)
	}
	if one, _ := repo.Get(ctx, u, "movie", "tt1"); one != nil {
		t.Error("no se borró")
	}
}
