package iptv

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
)

// Los canales rtmp/rtsp/udp se importaban y no se podían ver nunca.
func TestRefreshM3U_SaltaLoQueNoSePuedeVer(t *testing.T) {
	const bad = "#EXTINF:-1,Radio\nrtmp://example.com/live\n#EXTINF:-1,Cam\nRTSP://example.com/cam\n" +
		"#EXTINF:-1,Multi\nudp://239.0.0.1:1234\n#EXTINF:-1,Multi 2\nrtp://239.0.0.1:1234\n"
	const good = "#EXTINF:-1,La 1\nHTTP://example.com/1.m3u8\n"
	var onlyBad atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		list := "#EXTM3U\n" + bad
		if !onlyBad.Load() {
			list += good
		}
		_, _ = w.Write([]byte(list))
	}))
	defer srv.Close()
	unblockLoopback(t)
	const libID = "lib-rtmp"
	svc, repos := newSourceSvc(t, &librarymodel.Library{ID: libID, M3UURL: srv.URL})
	bus := event.NewBus(slog.New(slog.NewTextHandler(io.Discard, nil)))
	got := make(chan event.Event, 1)
	defer bus.Subscribe(event.PlaylistRefreshed, func(e event.Event) { got <- e })()
	svc.SetEventBus(bus)
	ctx := context.Background()

	if n, err := svc.RefreshM3U(ctx, libID); err != nil || n != 1 {
		t.Fatalf("importados %d (%v), quería 1", n, err)
	}
	select {
	case e := <-got:
		if e.Data["unplayable"] != 4 {
			t.Errorf("evento = %+v, quería unplayable=4", e.Data)
		}
	case <-time.After(5 * time.Second):
		t.Error("no llegó el evento de lista importada")
	}

	// Si no queda ninguno, se dice por qué y no se borra lo que había.
	onlyBad.Store(true)
	if _, err := svc.RefreshM3U(ctx, libID); !errors.Is(err, errAllUnplayable) {
		t.Errorf("err = %v, want errAllUnplayable", err)
	}
	if left, err := repos.Channels.ListByLibrary(ctx, libID, false); err != nil || len(left) != 1 {
		t.Fatalf("quedan %d canales (%v), quería 1", len(left), err)
	}
}
