package iptv

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hubplay/internal/domain"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

func TestParseM3U_CabecerasDelCanal(t *testing.T) {
	pl, err := ParseM3U(strings.NewReader(`#EXTM3U
#EXTINF:-1 http-referrer="https://web.tv/",Atributos
#EXTVLCOPT:http-user-agent=App/1.0 (TV; 4K)
http://x/1.m3u8
#EXTINF:-1,Kodi
http://x/2.m3u8|User-Agent=Kodi%2F20+tv&Referer=https%3A%2F%2Fkodi.tv%2F
#EXTINF:-1,Con salto de línea
http://x/3.m3u8|User-Agent=a%0D%0AX-Otra: 1
#EXTINF:-1,Normal
http://x/4.m3u8
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []M3UChannel{
		{StreamURL: "http://x/1.m3u8", Headers: StreamHeaders{"App/1.0 (TV; 4K)", "https://web.tv/"}},
		{StreamURL: "http://x/2.m3u8", Headers: StreamHeaders{"Kodi/20+tv", "https://kodi.tv/"}},
		{StreamURL: "http://x/3.m3u8"},
		{StreamURL: "http://x/4.m3u8"},
	}
	for i, w := range want {
		if got := pl.Channels[i]; got.StreamURL != w.StreamURL || got.Headers != w.Headers {
			t.Errorf("canal %d = %q %+v, want %q %+v", i, got.StreamURL, got.Headers, w.StreamURL, w.Headers)
		}
	}
}

// Un servidor que solo abre a su app: 403 al resto.
func pickyServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "App/1.0" || (r.URL.Path != "/lista.m3u" &&
			(r.Referer() != "https://web.tv/ver" || r.Header.Get("Origin") != "https://web.tv")) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1 http-referrer=\"https://web.tv/ver\",Uno\nhttp://"+r.Host+"/1.m3u8\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCabeceras_ListaProxyYComprobacion(t *testing.T) {
	srv := pickyServer(t)
	lib := &librarymodel.Library{ID: "m", SourceType: librarymodel.SourceM3U, M3UURL: srv.URL + "/lista.m3u"}
	svc, repos := newSourceSvc(t, lib)
	ctx := context.Background()
	if _, err := svc.RefreshM3U(ctx, "m"); err == nil {
		t.Fatal("sin el User-Agent de la biblioteca debería fallar")
	}
	lib.SourceUserAgent = "App/1.0"
	if err := repos.Libraries.Update(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if res := svc.PreflightSource(ctx, lib); res.Status != PreflightOK {
		t.Errorf("probar conexión = %+v", res)
	}
	// Dos veces: canal nuevo y canal ya existente.
	for range 2 {
		if _, err := svc.RefreshM3U(ctx, "m"); err != nil {
			t.Fatal(err)
		}
	}
	chs, _ := repos.Channels.ListByLibrary(ctx, "m", true)
	ch, err := repos.Channels.GetByID(ctx, chs[0].ID)
	if err != nil || ch.UserAgent != "App/1.0" || ch.Referrer != "https://web.tv/ver" {
		t.Fatalf("canal = %+v, %v", ch, err)
	}

	proxy := NewStreamProxy(slog.New(slog.NewTextHandler(io.Discard, nil)))
	proxy.SetAllowPrivateUpstreams(true)
	hctx := WithStreamHeaders(ctx, StreamHeaders{ch.UserAgent, ch.Referrer})
	resp, _, err := proxy.fetchUpstream(hctx, ch.StreamURL)
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	_ = resp.Body.Close()

	if sum := NewProber(srv.Client(), svc).ProbeChannels(ctx, []*iptvmodel.Channel{ch}); sum.OK != 1 {
		t.Errorf("comprobación = %+v", sum)
	}
}

func TestTransmux_PasaLasCabecerasAFFmpeg(t *testing.T) {
	argvOut := filepath.Join(t.TempDir(), "argv")
	t.Setenv("FAKE_FFMPEG_ARGV_OUT", argvOut)
	m := newTestManager(t, "ok", 0)
	t.Cleanup(m.Shutdown)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := m.GetOrStart(WithStreamHeaders(ctx, StreamHeaders{"App/1.0", "https://web.tv/"}), "c1", "http://up.example/x.ts"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(argvOut)
	argv := strings.Join(strings.Fields(string(raw)), " ")
	if !strings.Contains(argv, "-user_agent App/1.0") || !strings.Contains(argv, "-referer https://web.tv/ -i http://up.example/x.ts") {
		t.Errorf("argv = %s", argv)
	}
}

func TestPlaylistFile(t *testing.T) {
	lib := &librarymodel.Library{ID: "f", SourceType: librarymodel.SourceM3UFile}
	svc, repos := newSourceSvc(t, lib)
	ctx := context.Background()
	if _, err := svc.RefreshM3U(ctx, "f"); err == nil || !strings.Contains(err.Error(), "falta el archivo") {
		t.Errorf("sin archivo: err = %v", err)
	}

	const list = "#EXTM3U\n#EXTINF:-1,Uno\nhttp://x/1.m3u8\n#EXTINF:-1,Dos\nhttp://x/2.m3u8\n"
	if n, err := svc.SavePlaylistFile(ctx, "f", strings.NewReader(list)); err != nil || n != 2 {
		t.Fatalf("guardar = %d, %v", n, err)
	}
	// Un archivo que no es una lista no pisa la buena.
	for _, bad := range []string{"<html>", "hola", "#EXTM3U\n"} {
		if _, err := svc.SavePlaylistFile(ctx, "f", strings.NewReader(bad)); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: err = %v, want ErrValidation", bad, err)
		}
	}
	if n, err := svc.RefreshM3U(ctx, "f"); err != nil || n != 2 {
		t.Fatalf("importar = %d, %v", n, err)
	}

	// Al pasar a otra fuente se borra: lleva la clave en las URLs.
	lib.SourceType, lib.M3UURL = librarymodel.SourceM3U, "http://x/lista.m3u"
	if err := repos.Libraries.Update(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.Libraries.Playlist(ctx, "f"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("la lista sigue guardada: %v", err)
	}
	if _, err := svc.SavePlaylistFile(ctx, "f", strings.NewReader(list)); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("biblioteca con URL: err = %v, want ErrConflict", err)
	}
}
