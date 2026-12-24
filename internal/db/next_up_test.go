package db_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

func TestUserDataRepository_NextUp(t *testing.T) {
	repos := db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	ctx := context.Background()
	seedNextUp(t, repos)

	next := func() string {
		t.Helper()
		items, err := repos.UserData.NextUp(ctx, "u1", 10)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, i := range items {
			out += i.EpisodeID + " "
			if time.Since(i.LastPlayedAt) > time.Minute {
				t.Errorf("%s: visto por última vez %v", i.EpisodeID, i.LastPlayedAt)
			}
		}
		return out
	}

	if got := next(); got != "" {
		t.Errorf("sin nada visto: %q", got)
	}
	for _, step := range []struct{ watched, want string }{
		{"serie-1x1", "serie-1x2 "},
		{"serie-1x3", "serie-2x1 "}, // salta de temporada
		{"serie-2x2", ""},           // era el último
	} {
		if err := repos.UserData.MarkPlayed(ctx, "u1", step.watched); err != nil {
			t.Fatal(err)
		}
		if got := next(); got != step.want {
			t.Errorf("visto %s: siguiente = %q, quiero %q", step.watched, got, step.want)
		}
	}
}

// seedNextUp: usuario u1 y una serie con 1x1..1x3 y 2x1..2x2.
func seedNextUp(t *testing.T, repos *db.Repositories) {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	if err := repos.Users.Create(ctx, &authmodel.User{
		ID: "u1", Username: "u1", PasswordHash: "x", Role: "user", CreatedAt: now, IsActive: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{
		ID: "lib", Name: "Series", ContentType: "shows", ScanMode: "auto", ScanInterval: "6h",
		CreatedAt: now, UpdatedAt: now, Paths: []string{t.TempDir()},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Libraries.GrantAccess(ctx, "u1", "lib"); err != nil {
		t.Fatal(err)
	}
	add := func(id, typ, parent string, season, episode *int) {
		t.Helper()
		if err := repos.Items.Create(ctx, &librarymodel.Item{
			ID: id, LibraryID: "lib", ParentID: parent, Type: typ, Title: id, SortTitle: id,
			SeasonNumber: season, EpisodeNumber: episode, DurationTicks: 1000,
			AddedAt: now, UpdatedAt: now, IsAvailable: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("serie", "series", "", nil, nil)
	for s, episodes := range map[int]int{1: 3, 2: 2} {
		season := fmt.Sprintf("serie-%d", s)
		add(season, "season", "serie", &s, nil)
		for e := episodes; e >= 1; e-- {
			add(fmt.Sprintf("%sx%d", season, e), "episode", season, &s, &e)
		}
	}
}
