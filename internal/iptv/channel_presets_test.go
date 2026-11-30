package iptv

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

func TestNormalizeMatchKey(t *testing.T) {
	cases := map[string]string{
		"La 1 (1080p) [Geo-blocked]": "la1",
		"La 1":                       "la1",
		"La 1 Canarias (720p)":       "la1canarias",
		"laSexta HD":                 "lasexta",
		"Mega (Spain) HD (1080p)":    "mega",
		"Clan GEO":                   "clan",
		"Antena 3 FHD":               "antena3",
		"Televisión Canaria":         "televisioncanaria",
		"À Punt":                     "apunt",
		"TRECE":                      "trece",
		"HD":                         "hd", // a lone quality word is kept
	}
	for in, want := range cases {
		if got := normalizeMatchKey(in); got != want {
			t.Errorf("normalizeMatchKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTvgMatchKey(t *testing.T) {
	cases := map[string]string{
		"La1.es@SD":   "la1",
		"La1.TV":      "la1",
		"24Horas.TV":  "24horas",
		"13.TV":       "13",
		"Mega.es@HD":  "mega",
		"":            "",
		"noDotNoFeed": "nodotnofeed",
	}
	for in, want := range cases {
		if got := tvgMatchKey(in); got != want {
			t.Errorf("tvgMatchKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every alias must already be in normalised form, otherwise it can
// never match anything.
func TestChannelOrderPresets_AliasesAreNormalised(t *testing.T) {
	seenCodes := map[string]bool{}
	for _, p := range ChannelOrderPresets() {
		if seenCodes[p.Code] {
			t.Errorf("duplicate preset code %q", p.Code)
		}
		seenCodes[p.Code] = true
		seenNum := map[int]bool{}
		for _, s := range p.Slots {
			if seenNum[s.Number] {
				t.Errorf("%s: duplicate slot number %d", p.Code, s.Number)
			}
			seenNum[s.Number] = true
			for _, a := range s.Aliases {
				if normalizeMatchKey(a) != a {
					t.Errorf("%s slot %d: alias %q is not normalised (%q)", p.Code, s.Number, a, normalizeMatchKey(a))
				}
			}
		}
	}
}

func ch(id, name, tvg string) *iptvmodel.Channel {
	return &iptvmodel.Channel{ID: id, Name: name, TvgID: tvg}
}

func TestPlanPresetOrder_Spain(t *testing.T) {
	preset, _ := findChannelOrderPreset("es")
	// Alphabetical, the way public playlists come.
	current := []*iptvmodel.Channel{
		ch("24h", "24 Horas (720p)", "24Horas.es@SD"),
		ch("a3", "Antena 3 HD", ""),
		ch("canal", "Canal Sur Andalucia (1080p)", ""),
		ch("cuatro", "Cuatro", ""),
		ch("la1can", "La 1 Canarias (720p)", "La1Canarias.es@SD"),
		ch("la1", "La 1 (1080p) [Geo-blocked]", "La1.es@SD"),
		ch("la2", "La 2", "La2.TV"),
		ch("mega", "Mega (Spain) (1080p)", "Mega.es@SD"),
		ch("megahd", "Mega (Spain) HD (1080p)", "Mega.es@HD"),
		ch("zzz", "Zeta Local TV", ""),
	}
	entries, res := planPresetOrder(preset, current)

	got := map[string]int{}
	for _, e := range entries {
		got[e.ChannelID] = e.Position
	}
	want := map[string]int{
		"la1": 1, "la2": 2, "a3": 3, "cuatro": 4,
		// 5 Telecinco and 6 laSexta are missing: slots stay empty.
		"canal": 7, "24h": 8, "mega": 13,
		// The rest keep their relative order after the last matched slot.
		"la1can": 14, "megahd": 15, "zzz": 16,
	}
	for id, pos := range want {
		if got[id] != pos {
			t.Errorf("%s: position %d, want %d", id, got[id], pos)
		}
	}
	for i := 1; i < len(entries); i++ {
		if entries[i-1].Position > entries[i].Position {
			t.Fatalf("entries not sorted by position: %+v", entries)
		}
	}
	if len(res.Matched) != 7 {
		t.Errorf("matched = %d, want 7: %+v", len(res.Matched), res.Matched)
	}
	missing := map[string]bool{}
	for _, m := range res.Missing {
		missing[m] = true
	}
	if !missing["Telecinco"] || !missing["laSexta"] {
		t.Errorf("missing should list Telecinco and laSexta: %v", res.Missing)
	}
}

func TestPlanPresetOrder_NoMatchKeepsOrder(t *testing.T) {
	preset, _ := findChannelOrderPreset("gb")
	current := []*iptvmodel.Channel{ch("b", "B", ""), ch("a", "A", "")}
	entries, res := planPresetOrder(preset, current)
	if len(res.Matched) != 0 || entries[0].ChannelID != "b" || entries[0].Position != 1 || entries[1].Position != 2 {
		t.Errorf("unexpected: %+v %+v", entries, res)
	}
}

func TestApplyChannelOrderPreset_PersistsAndKeepsHidden(t *testing.T) {
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	ctx := context.Background()
	now := time.Now()
	libID := "lib-es"
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{
		ID: libID, Name: "TDT", ContentType: "livetv", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Channels.ReplaceForLibrary(ctx, libID, []*iptvmodel.Channel{
		{ID: "c1", LibraryID: libID, Name: "Clan", Number: 1, StreamURL: "http://s/clan", IsActive: true, AddedAt: now},
		{ID: "c2", LibraryID: libID, Name: "La 2", Number: 2, StreamURL: "http://s/la2", IsActive: true, AddedAt: now},
		{ID: "c3", LibraryID: libID, Name: "La 1", Number: 3, StreamURL: "http://s/la1", IsActive: true, AddedAt: now},
		{ID: "c4", LibraryID: libID, Name: "Local", Number: 4, StreamURL: "http://s/local", IsActive: true, AddedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(repos.Channels, repos.EPGPrograms, repos.Libraries,
		repos.ChannelFavorites, repos.ChannelOrder, repos.LibraryChannelOrder, repos.LibraryEPGSources, repos.ChannelOverrides, repos.ChannelLogoOverrides,
		repos.ChannelWatchHistory,
		slog.New(slog.NewTextHandler(new(discard), nil)))

	if err := svc.SetLibraryChannelVisibility(ctx, libID, "c4", true); err != nil {
		t.Fatal(err)
	}

	// Unknown preset → validation error, nothing written.
	if _, err := svc.ApplyChannelOrderPreset(ctx, libID, "zz"); err == nil {
		t.Fatal("unknown preset must fail")
	}
	// No match → not applied, existing curation untouched.
	res, err := svc.ApplyChannelOrderPreset(ctx, libID, "gb")
	if err != nil || res.Applied {
		t.Fatalf("gb on a Spanish list must be a no-op: %+v %v", res, err)
	}

	res, err = svc.ApplyChannelOrderPreset(ctx, libID, "es")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || len(res.Matched) != 3 {
		t.Fatalf("expected 3 matches applied: %+v", res)
	}

	chans, rows, err := svc.GetChannelsForLibraryAdmin(ctx, libID, true)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	numbers := map[string]int{}
	for _, c := range chans {
		order = append(order, c.ID)
		numbers[c.ID] = c.Number
	}
	if numbers["c3"] != 1 || numbers["c2"] != 2 || numbers["c1"] != 9 || numbers["c4"] != 10 {
		t.Errorf("numbers = %v (order %v)", numbers, order)
	}
	hidden := false
	for _, r := range rows {
		if r.ChannelID == "c4" {
			hidden = r.Hidden
		}
	}
	if !hidden {
		t.Error("admin-hidden channel must stay hidden after applying a preset")
	}

	// Users see the preset numbering too (admin overlay, hidden stripped).
	visible, err := svc.GetChannelsForUser(ctx, libID, "u-nobody", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 3 || visible[0].ID != "c3" || visible[0].Number != 1 {
		t.Errorf("user-facing list: %+v", visible)
	}
}
