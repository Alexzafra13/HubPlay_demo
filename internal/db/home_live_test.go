package db_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// Regresión: una guía con dos programas solapados "en emisión" para el
// mismo canal duplicaba el canal en el rail "En directo ahora". La app
// de TV usa el id de canal como key del LazyRow y Compose aborta el
// proceso ante una key repetida.
func TestHomeRepository_LiveNow_OneRowPerChannelWithOverlappingEPG(t *testing.T) {
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	ctx := context.Background()
	now := time.Now().UTC()

	if err := repos.Libraries.Create(ctx, &librarymodel.Library{
		ID: "lib-tv", Name: "Live TV", ContentType: "livetv",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create library: %v", err)
	}
	if err := repos.Users.Create(ctx, &authmodel.User{
		ID: "u-1", Username: "u1", DisplayName: "U1",
		PasswordHash: "x", Role: "admin", IsActive: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := repos.Libraries.GrantAccess(ctx, "u-1", "lib-tv"); err != nil {
		t.Fatalf("grant access: %v", err)
	}
	chRepo := db.NewChannelRepository(testutil.Driver(), database)
	for _, ch := range []struct{ id, name string }{{"ch-a", "Canal A"}, {"ch-b", "Canal B"}} {
		if err := chRepo.Create(ctx, &iptvmodel.Channel{
			ID: ch.id, LibraryID: "lib-tv", Name: ch.name, Number: 1,
			StreamURL: "http://stream.example.com/" + ch.id, TvgID: ch.id,
			IsActive: true, AddedAt: now,
		}); err != nil {
			t.Fatalf("create channel %s: %v", ch.id, err)
		}
	}

	insert := db.RewritePlaceholders(testutil.Driver(),
		`INSERT INTO epg_programs (id, channel_id, title, start_time, end_time) VALUES (?, ?, ?, ?, ?)`)
	programs := []struct {
		id, ch, title string
		start, end    time.Time
	}{
		// ch-a: dos programas solapados, ambos "en emisión" ahora.
		{"p-old", "ch-a", "Empezó antes", now.Add(-90 * time.Minute), now.Add(30 * time.Minute)},
		{"p-new", "ch-a", "Empezó después", now.Add(-10 * time.Minute), now.Add(50 * time.Minute)},
		// ch-b: sin programa actual (solo uno ya terminado).
		{"p-done", "ch-b", "Terminado", now.Add(-3 * time.Hour), now.Add(-2 * time.Hour)},
	}
	for _, p := range programs {
		if _, err := database.ExecContext(ctx, insert, p.id, p.ch, p.title, p.start, p.end); err != nil {
			t.Fatalf("seed program %s: %v", p.id, err)
		}
	}

	home := db.NewHomeRepository(testutil.Driver(), database)
	rows, err := home.LiveNow(ctx, "u-1", 10)
	if err != nil {
		t.Fatalf("LiveNow: %v", err)
	}

	seen := map[string]int{}
	for _, r := range rows {
		seen[r.ChannelID]++
	}
	if seen["ch-a"] != 1 || seen["ch-b"] != 1 || len(rows) != 2 {
		t.Fatalf("expected each channel exactly once, got %v (%d rows)", seen, len(rows))
	}
	for _, r := range rows {
		switch r.ChannelID {
		case "ch-a":
			if r.ProgramTitle != "Empezó después" {
				t.Errorf("ch-a program = %q, want the later-starting one", r.ProgramTitle)
			}
		case "ch-b":
			if r.ProgramTitle != "" || r.ProgramStart != nil {
				t.Errorf("ch-b should have no current program, got %q", r.ProgramTitle)
			}
		}
	}
	// El canal con programa va antes que el que no lo tiene.
	if rows[0].ChannelID != "ch-a" {
		t.Errorf("first row = %s, want ch-a (has_now DESC)", rows[0].ChannelID)
	}

	// Lo que uno ha visto hace poco va por delante de la guía.
	watch := func(user, day string) {
		t.Helper()
		if _, err := database.ExecContext(ctx, db.RewritePlaceholders(testutil.Driver(),
			`INSERT INTO watch_log (user_id, day, kind, media_id, seconds) VALUES (?, ?, 'channel', 'Canal B', 600)`), user, day); err != nil {
			t.Fatal(err)
		}
	}
	first := func() string {
		t.Helper()
		rows, err := home.LiveNow(ctx, "u-1", 10)
		if err != nil || len(rows) != 2 {
			t.Fatalf("LiveNow: %d filas, %v", len(rows), err)
		}
		return rows[0].ChannelID
	}
	watch("u-1", now.AddDate(0, 0, -60).Format(time.DateOnly))
	if got := first(); got != "ch-a" {
		t.Errorf("visto hace dos meses: primero %s, quiero ch-a", got)
	}
	watch("u-1", now.Format(time.DateOnly))
	if got := first(); got != "ch-b" {
		t.Errorf("visto hoy: primero %s, quiero ch-b", got)
	}
}

// Se piden 3 y hay más: un favorito sin guía va antes que lo que está en
// emisión, y lo que está en emisión, antes que un número más bajo sin guía.
func TestHomeRepository_LiveNow_OrdenConMasCanalesDeLosQueCaben(t *testing.T) {
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{ID: "tv", Name: "TV", ContentType: "livetv", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Users.Create(ctx, &authmodel.User{ID: "u", Username: "u", PasswordHash: "x", Role: "user", IsActive: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Libraries.GrantAccess(ctx, "u", "tv"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 9; i++ {
		id := fmt.Sprintf("c%d", i)
		if err := repos.Channels.Create(ctx, &iptvmodel.Channel{ID: id, LibraryID: "tv", Name: id, Number: i, StreamURL: "http://x/" + id, IsActive: true, AddedAt: now}); err != nil {
			t.Fatal(err)
		}
		if i == 6 || i == 8 {
			if err := repos.EPGPrograms.ReplaceForChannel(ctx, id, []*iptvmodel.EPGProgram{{ID: "p" + id, ChannelID: id, Title: "Ahora", StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := repos.ChannelFavorites.Add(ctx, "u", "c9"); err != nil {
		t.Fatal(err)
	}
	for limit, want := range map[int]string{3: "c9 c6 c8", 5: "c9 c6 c8 c1 c2"} {
		rows, err := repos.Home.LiveNow(ctx, "u", limit)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range rows {
			got = append(got, r.ChannelID)
		}
		if g := strings.Join(got, " "); g != want {
			t.Errorf("con límite %d: %q, quería %q", limit, g, want)
		}
	}
}
