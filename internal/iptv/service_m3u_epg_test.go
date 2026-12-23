package iptv

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// Una biblioteca creada con guía (alta de admin) la baja justo después de
// los canales, sin esperar a la siguiente pasada del programador.
func TestRefreshM3U_BajaLaGuiaConfigurada(t *testing.T) {
	svc, epgHit := guideAfterImportSetup(t)
	if _, err := svc.RefreshM3U(context.Background(), "lib-epg"); err != nil {
		t.Fatal(err)
	}
	waitGuide(t, epgHit)
}

// El alta de admin (handler) importa con la biblioteca reservada
// (TryAcquireRefresh + RunRefreshM3U) y la suelta al acabar. La guía se
// lanzaba en segundo plano antes de soltarla: si arrancaba antes, veía
// "actualización en curso" y no se bajaba. En CI con Postgres pasaba.
func TestRunRefreshM3U_LaGuiaEsperaASoltarLaBiblioteca(t *testing.T) {
	svc, epgHit := guideAfterImportSetup(t)
	release, err := svc.TryAcquireRefresh("lib-epg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunRefreshM3U(context.Background(), "lib-epg"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // el handler aún registra la auditoría
	release()
	waitGuide(t, epgHit)
}

func waitGuide(t *testing.T, epgHit chan struct{}) {
	t.Helper()
	select {
	case <-epgHit:
	case <-time.After(3 * time.Second):
		t.Fatal("no se bajó la guía tras importar los canales")
	}
}

func guideAfterImportSetup(t *testing.T) (*Service, chan struct{}) {
	t.Helper()
	unblockLoopback(t)
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	ctx := context.Background()

	m3uSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:-1 tvg-id=\"La1.TV\",La 1\nhttp://upstream.example/la1.m3u8\n")
	}))
	t.Cleanup(m3uSrv.Close)
	epgHit := make(chan struct{}, 1)
	epgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case epgHit <- struct{}{}:
		default:
		}
		fmt.Fprint(w, `<?xml version="1.0"?><tv></tv>`)
	}))
	t.Cleanup(epgSrv.Close)

	now := time.Now()
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{
		ID: "lib-epg", Name: "L", ContentType: "livetv", ScanMode: "manual",
		M3UURL: m3uSrv.URL, EPGURL: epgSrv.URL, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(repos.Channels, repos.EPGPrograms, repos.Libraries,
		repos.ChannelFavorites, repos.ChannelOrder, repos.LibraryChannelOrder, repos.LibraryEPGSources, repos.ChannelOverrides, repos.ChannelLogoOverrides,
		repos.ChannelWatchHistory,
		slog.New(slog.NewTextHandler(new(discard), nil)))
	t.Cleanup(func() { svc.Shutdown() })
	return svc, epgHit
}
