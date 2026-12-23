package db_test

// Regression tests for M3U re-import (ReplaceForLibrary). The import
// used to delete every channel and re-insert with fresh ids, which
// CASCADE-wiped user_channel_order, library_channel_order,
// user_channel_favorites and epg_programs on every refresh: users
// lost their custom order the moment the scheduler refreshed the
// playlist.

import (
	"context"
	"testing"
	"time"

	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

func setupReimport(t *testing.T) (*db.Repositories, string) {
	t.Helper()
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	now := time.Now()
	if err := repos.Libraries.Create(context.Background(), &librarymodel.Library{
		ID: "lib-iptv", Name: "Live TV", ContentType: "livetv",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, database, `
		INSERT INTO users (id, username, display_name, password_hash, role, is_active, created_at)
		VALUES (?, ?, ?, ?, 'user', TRUE, ?)
	`, "u-1", "ana", "Ana", "$2a$10$fakehash", now)
	return repos, "lib-iptv"
}

// importChannel builds a channel the way the M3U importer does: a
// fresh random-looking id the repo is expected to replace on match.
func importChannel(freshID, name, url, tvgID string, number int) *iptvmodel.Channel {
	return &iptvmodel.Channel{
		ID: freshID, LibraryID: "lib-iptv", Name: name, Number: number,
		StreamURL: url, TvgID: tvgID, IsActive: true, AddedAt: time.Now(),
	}
}

func TestReplaceForLibrary_PreservesOverlaysAcrossRefresh(t *testing.T) {
	repos, libID := setupReimport(t)
	ctx := context.Background()

	first := []*iptvmodel.Channel{
		importChannel("gen-1", "La 1", "http://s/la1", "la1.es", 1),
		importChannel("gen-2", "La 2", "http://s/la2", "la2.es", 2),
		importChannel("gen-3", "Antena 3", "http://s/a3", "a3.es", 3),
	}
	if err := repos.Channels.ReplaceForLibrary(ctx, libID, first); err != nil {
		t.Fatal(err)
	}

	// User + admin curation, a favourite, an admin-disabled channel
	// and one EPG programme, all hanging off channel ids.
	if err := repos.ChannelOrder.Upsert(ctx, "u-1", iptvmodel.UserChannelOrderEntry{ChannelID: "gen-3", Position: 1, Hidden: false}); err != nil {
		t.Fatal(err)
	}
	if err := repos.ChannelOrder.Upsert(ctx, "u-1", iptvmodel.UserChannelOrderEntry{ChannelID: "gen-2", Position: 99, Hidden: true}); err != nil {
		t.Fatal(err)
	}
	if err := repos.LibraryChannelOrder.Upsert(ctx, libID, iptvmodel.LibraryChannelOrderEntry{ChannelID: "gen-1", Position: 7, Hidden: false}); err != nil {
		t.Fatal(err)
	}
	if err := repos.ChannelFavorites.Add(ctx, "u-1", "gen-1"); err != nil {
		t.Fatal(err)
	}
	if err := repos.Channels.SetActive(ctx, "gen-2", false); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := repos.EPGPrograms.ReplaceForChannel(ctx, "gen-1", []*iptvmodel.EPGProgram{
		{ID: "p-1", ChannelID: "gen-1", Title: "Telediario", StartTime: now, EndTime: now.Add(time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}

	// Refresh: same streams with new generated ids, a renamed channel,
	// one channel gone and a brand new one.
	second := []*iptvmodel.Channel{
		importChannel("gen-a", "La 1 HD", "http://s/la1", "la1.es", 1),
		importChannel("gen-b", "La 2", "http://s/la2", "la2.es", 2),
		importChannel("gen-c", "Cuatro", "http://s/cuatro", "cuatro.es", 3),
	}
	if err := repos.Channels.ReplaceForLibrary(ctx, libID, second); err != nil {
		t.Fatal(err)
	}

	if second[0].ID != "gen-1" || second[1].ID != "gen-2" {
		t.Fatalf("matched channels must keep their id, got %q %q", second[0].ID, second[1].ID)
	}
	if second[2].ID != "gen-c" {
		t.Fatalf("new channel keeps its generated id, got %q", second[2].ID)
	}

	got, err := repos.Channels.GetByID(ctx, "gen-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "La 1 HD" {
		t.Errorf("playlist fields must refresh, name = %q", got.Name)
	}
	if ch, _ := repos.Channels.GetByID(ctx, "gen-2"); ch == nil || ch.IsActive {
		t.Errorf("admin-disabled channel must stay disabled after refresh: %+v", ch)
	}
	if _, err := repos.Channels.GetByID(ctx, "gen-3"); err == nil {
		t.Error("channel that left the playlist must be deleted")
	}

	userOrder, err := repos.ChannelOrder.List(ctx, "u-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(userOrder) != 1 || userOrder[0].ChannelID != "gen-2" || userOrder[0].Position != 99 || !userOrder[0].Hidden {
		t.Errorf("user order for surviving channels must persist, got %+v", userOrder)
	}
	libOrder, err := repos.LibraryChannelOrder.List(ctx, libID)
	if err != nil {
		t.Fatal(err)
	}
	if len(libOrder) != 1 || libOrder[0].ChannelID != "gen-1" || libOrder[0].Position != 7 {
		t.Errorf("admin order must persist, got %+v", libOrder)
	}
	if fav, _ := repos.ChannelFavorites.Contains(ctx, "u-1", "gen-1"); !fav {
		t.Error("favourite must persist")
	}
	progs, err := repos.EPGPrograms.Schedule(ctx, "gen-1", now.Add(-time.Minute), now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(progs) != 1 {
		t.Errorf("EPG programmes must survive a playlist refresh, got %d", len(progs))
	}
}

func TestReplaceForLibrary_MatchesByNameWhenURLRotates(t *testing.T) {
	repos, libID := setupReimport(t)
	ctx := context.Background()

	if err := repos.Channels.ReplaceForLibrary(ctx, libID, []*iptvmodel.Channel{
		importChannel("gen-1", "La 1", "http://s/la1?token=old", "la1.es", 1),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repos.ChannelOrder.Upsert(ctx, "u-1", iptvmodel.UserChannelOrderEntry{ChannelID: "gen-1", Position: 5, Hidden: false}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Channels.RecordProbeFailure(ctx, "gen-1", "boom"); err != nil {
		t.Fatal(err)
	}

	rotated := []*iptvmodel.Channel{
		importChannel("gen-x", "La 1", "http://s/la1?token=new", "la1.es", 1),
	}
	if err := repos.Channels.ReplaceForLibrary(ctx, libID, rotated); err != nil {
		t.Fatal(err)
	}
	if rotated[0].ID != "gen-1" {
		t.Fatalf("rotated URL with same name+tvg_id must keep id, got %q", rotated[0].ID)
	}
	ch, err := repos.Channels.GetByID(ctx, "gen-1")
	if err != nil {
		t.Fatal(err)
	}
	if ch.StreamURL != "http://s/la1?token=new" {
		t.Errorf("stream_url must update, got %q", ch.StreamURL)
	}
	unhealthy, err := repos.Channels.ListUnhealthyByLibrary(ctx, libID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(unhealthy) != 0 {
		t.Errorf("probe history of the old URL must be reset, got %d unhealthy", len(unhealthy))
	}
	order, _ := repos.ChannelOrder.List(ctx, "u-1")
	if len(order) != 1 || order[0].Position != 5 {
		t.Errorf("user order must survive URL rotation, got %+v", order)
	}
}

func TestReplaceForLibrary_DuplicateStreamURLs(t *testing.T) {
	repos, libID := setupReimport(t)
	ctx := context.Background()

	if err := repos.Channels.ReplaceForLibrary(ctx, libID, []*iptvmodel.Channel{
		importChannel("gen-1", "A", "http://s/dup", "", 1),
		importChannel("gen-2", "B", "http://s/dup", "", 2),
	}); err != nil {
		t.Fatal(err)
	}
	again := []*iptvmodel.Channel{
		importChannel("gen-x", "A", "http://s/dup", "", 1),
		importChannel("gen-y", "B", "http://s/dup", "", 2),
		importChannel("gen-z", "C", "http://s/dup", "", 3),
	}
	if err := repos.Channels.ReplaceForLibrary(ctx, libID, again); err != nil {
		t.Fatal(err)
	}
	if again[0].ID != "gen-1" || again[1].ID != "gen-2" || again[2].ID != "gen-z" {
		t.Errorf("duplicates must pair in playlist order, got %q %q %q", again[0].ID, again[1].ID, again[2].ID)
	}
	all, _ := repos.Channels.ListByLibrary(ctx, libID, false)
	if len(all) != 3 {
		t.Errorf("expected 3 channels, got %d", len(all))
	}
}
