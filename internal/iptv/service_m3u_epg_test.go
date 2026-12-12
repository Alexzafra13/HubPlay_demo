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
	unblockLoopback(t)
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	ctx := context.Background()

	m3uSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:-1 tvg-id=\"La1.TV\",La 1\nhttp://upstream.example/la1.m3u8\n")
	}))
	defer m3uSrv.Close()
	epgHit := make(chan struct{}, 1)
	epgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case epgHit <- struct{}{}:
		default:
		}
		fmt.Fprint(w, `<?xml version="1.0"?><tv></tv>`)
	}))
	defer epgSrv.Close()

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

	if _, err := svc.RefreshM3U(ctx, "lib-epg"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-epgHit:
	case <-time.After(3 * time.Second):
		t.Fatal("no se bajó la guía tras importar los canales")
	}
}
