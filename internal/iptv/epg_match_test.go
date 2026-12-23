package iptv

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// xmltvServer sirve una guía con un programa por canal, en emisión ahora y
// titulado "<título> en <id>".
func xmltvServer(t *testing.T, title string, ids ...string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		const layout = "20060102150405 +0000"
		now := time.Now().UTC()
		fmt.Fprint(w, `<tv>`)
		for _, id := range ids {
			fmt.Fprintf(w, `<channel id=%q><display-name>%s</display-name></channel>`, id, id)
		}
		for _, id := range ids {
			fmt.Fprintf(w, `<programme channel=%q start=%q stop=%q><title>%s en %s</title></programme>`,
				id, now.Add(-time.Hour).Format(layout), now.Add(time.Hour).Format(layout), title, id)
		}
		fmt.Fprint(w, `</tv>`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func seedGuideLibrary(t *testing.T, repos *db.Repositories, libID, epgURL string, chs ...*iptvmodel.Channel) {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{
		ID: libID, Name: libID, ContentType: "livetv", ScanMode: "manual",
		EPGURL: epgURL, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for _, ch := range chs {
		ch.LibraryID, ch.StreamURL = libID, "http://example/"+ch.ID
		ch.IsActive, ch.AddedAt = true, now
		if err := repos.Channels.Create(ctx, ch); err != nil {
			t.Fatal(err)
		}
	}
}

func titlesOf(t *testing.T, repos *db.Repositories, channelID string) []string {
	t.Helper()
	now := time.Now()
	programs, err := repos.EPGPrograms.Schedule(context.Background(), channelID, now.Add(-24*time.Hour), now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	titles := make([]string, 0, len(programs))
	for _, p := range programs {
		titles = append(titles, p.Title)
	}
	return titles
}

func wantTitles(t *testing.T, repos *db.Repositories, channelID string, want ...string) {
	t.Helper()
	if got := titlesOf(t, repos, channelID); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: programas = %v, want %v", channelID, got, want)
	}
}

// Dos listas con los mismos canales y la guía puesta en una: solo una de
// las dos copias de cada canal se llevaba la programación.
func TestRefreshEPG_ElMismoCanalEnDosBibliotecas(t *testing.T) {
	svc, repos, libID := newEPGTestService(t)
	seedGuideLibrary(t, repos, "otra", "", &iptvmodel.Channel{ID: "otra-la1", Name: "La 1", Number: 1, TvgID: "la1"})
	ctx := context.Background()
	if _, err := svc.AddEPGSource(ctx, libID, "", xmltvServer(t, "Telediario", "la1")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshEPG(ctx, libID); err != nil {
		t.Fatal(err)
	}
	wantTitles(t, repos, "ch-la1", "Telediario en la1")
	wantTitles(t, repos, "otra-la1", "Telediario en la1")
}

// Cada refresco cambiaba la guía de la otra biblioteca por la propia.
func TestRefreshEPG_NoPisaLaGuiaDeOtraBiblioteca(t *testing.T) {
	svc, repos, libID := newEPGTestService(t)
	seedGuideLibrary(t, repos, "otra", xmltvServer(t, "Suya", "la1"),
		&iptvmodel.Channel{ID: "otra-la1", Name: "La 1", Number: 1, TvgID: "la1"},
		&iptvmodel.Channel{ID: "otra-a3", Name: "Antena 3", Number: 2, TvgID: "a3"})
	ctx := context.Background()
	if _, err := svc.RefreshEPG(ctx, "otra"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddEPGSource(ctx, libID, "", xmltvServer(t, "Vecina", "la1", "a3")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshEPG(ctx, libID); err != nil {
		t.Fatal(err)
	}
	wantTitles(t, repos, "otra-la1", "Suya en la1")
	// Lo que su guía no cubre sí se lo da la vecina.
	wantTitles(t, repos, "otra-a3", "Vecina en a3")
}

// Una guía trae "La 1" y "La 1 HD" por separado: las dos casan con "La 1
// HD" y el canal se quedaba con las dos programaciones mezcladas.
func TestRefreshEPG_DosCanalesDeLaGuiaNoDuplicanProgramas(t *testing.T) {
	svc, repos, libID := newEPGTestService(t)
	ctx := context.Background()
	if _, err := svc.AddEPGSource(ctx, libID, "", xmltvServer(t, "Telediario", "La 1", "La 1 HD", "la1")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshEPG(ctx, libID); err != nil {
		t.Fatal(err)
	}
	// El tvg-id manda sobre los nombres, venga donde venga en la guía.
	wantTitles(t, repos, "ch-la1", "Telediario en la1")
}
