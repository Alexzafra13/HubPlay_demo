package scanner

import (
	"path/filepath"
	"testing"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// seedShow deja una serie como la dejaba una versión anterior: una por
// carpeta. Devuelve el id del episodio.
func seedShow(t *testing.T, s *Scanner, root, title, dir, tmdb string, season, episode int, added time.Time) string {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, dir, "S0"+string(rune('0'+season))+"E0"+string(rune('0'+episode))+".mkv")
	createFileMkdir(t, file, dir+file)
	item := func(id, typ, parent, path string) *librarymodel.Item {
		return &librarymodel.Item{ID: dir + id, LibraryID: "lib-test", ParentID: parent, Type: typ, Title: title + id,
			Path: path, AddedAt: added, UpdatedAt: added, IsAvailable: true}
	}
	series := item("", "series", "", "")
	must(s.items.Create(t.Context(), series))
	must(s.externalIDs.Upsert(t.Context(), &librarymodel.ExternalID{ItemID: dir, Provider: "tmdb", ExternalID: tmdb}))
	sn := item("/t", "season", dir, "")
	sn.SeasonNumber = &season
	must(s.items.Create(t.Context(), sn))
	ep := item("/e", "episode", dir+"/t", file)
	ep.SeasonNumber, ep.EpisodeNumber = &season, &episode
	must(s.items.Create(t.Context(), ep))
	return ep.ID
}

func TestScanLibrary_UneLasSeriesRepetidas(t *testing.T) {
	s, items, _ := newTestScanner(t)
	s.providers = nil
	root := t.TempDir()
	now := time.Now().Add(-time.Hour)

	first := seedShow(t, s, root, "Loki", "Loki S01", "84958", 1, 1, now)
	other := seedShow(t, s, root, "Loki.S02.720p", "Loki.S02.720p", "84958", 2, 1, now.Add(time.Minute))
	again := seedShow(t, s, root, "Loki S01 1080p", "Loki S01 1080p", "84958", 1, 2, now.Add(2*time.Minute))
	// Estas no: otro año, u otra serie con el mismo nombre.
	seedShow(t, s, root, "The Office", "The Office (2005)", "2316", 1, 1, now)
	seedShow(t, s, root, "The Office (2001)", "The Office (2001)", "2316", 1, 1, now)
	seedShow(t, s, root, "Shameless", "Shameless", "34307", 1, 1, now)
	seedShow(t, s, root, "Shameless S02", "Shameless S02", "1906", 2, 1, now)

	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}
	r, err := s.ScanLibrary(t.Context(), lib)
	if err != nil || r.Added != 0 || r.Errors != 0 {
		t.Fatalf("%+v %v", r, err)
	}

	seriesOf := func(episode string) (series string, season int) {
		ep, err := items.GetByID(t.Context(), episode)
		if err != nil {
			t.Fatal(err)
		}
		sn, err := items.GetByID(t.Context(), ep.ParentID)
		if err != nil {
			t.Fatal(err)
		}
		return sn.ParentID, *sn.SeasonNumber
	}
	for ep, season := range map[string]int{first: 1, other: 2, again: 1} {
		if id, n := seriesOf(ep); id != "Loki S01" || n != season {
			t.Errorf("%s en %q temporada %d", ep, id, n)
		}
	}
	series, err := items.ListAll(t.Context(), librarymodel.ItemFilter{LibraryID: "lib-test", Type: "series"})
	if err != nil || len(series) != 5 {
		t.Errorf("%d series, quiero 5 (%v)", len(series), err)
	}
	seasons, _ := items.ListAll(t.Context(), librarymodel.ItemFilter{ParentID: "Loki S01"})
	if len(seasons) != 2 {
		t.Errorf("%d temporadas de Loki, quiero 2", len(seasons))
	}
}
