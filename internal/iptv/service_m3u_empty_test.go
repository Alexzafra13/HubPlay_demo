package iptv

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	librarymodel "hubplay/internal/library/model"
)

// Una cuenta caducada suele contestar 200 con la lista vacía: el refresco
// borraba todos los canales, con sus favoritos y su orden.
func TestRefreshM3U_ListaVaciaNoBorraLosCanales(t *testing.T) {
	var empty atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if empty.Load() {
			_, _ = w.Write([]byte("#EXTM3U\n"))
			return
		}
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,La 1\nhttp://example.com/1.m3u8\n"))
	}))
	defer srv.Close()
	unblockLoopback(t)
	const libID = "lib-vacia"
	svc, repos := newSourceSvc(t, &librarymodel.Library{ID: libID, M3UURL: srv.URL})
	ctx := context.Background()
	if n, err := svc.RefreshM3U(ctx, libID); err != nil || n != 1 {
		t.Fatalf("primera importación: %d %v", n, err)
	}
	empty.Store(true)
	if _, err := svc.RefreshM3U(ctx, libID); err == nil {
		t.Error("una lista vacía debe dar error, no darse por buena")
	}
	left, err := repos.Channels.ListByLibrary(ctx, libID, false)
	if err != nil || len(left) != 1 {
		t.Fatalf("quedan %d canales (%v), quería 1", len(left), err)
	}
}

// Un filtro de idioma que no deja nada (o una lista que cambia de idioma)
// borraba igual todos los canales, y sin avisar.
func TestRefreshM3U_FiltradaEnteraNoBorraLosCanales(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1 tvg-language=\"Spanish\" tvg-country=\"ES\",La 1\nhttp://example.com/1.m3u8\n"))
	}))
	defer srv.Close()
	unblockLoopback(t)
	const libID = "lib-filtrada"
	lib := &librarymodel.Library{ID: libID, M3UURL: srv.URL}
	svc, repos := newSourceSvc(t, lib)
	ctx := context.Background()
	if n, err := svc.RefreshM3U(ctx, libID); err != nil || n != 1 {
		t.Fatalf("primera importación: %d %v", n, err)
	}
	lib.LanguageFilter = "fr"
	if err := repos.Libraries.Update(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshM3U(ctx, libID); !errors.Is(err, errAllFiltered) {
		t.Errorf("err = %v, want errAllFiltered", err)
	}
	if left, err := repos.Channels.ListByLibrary(ctx, libID, false); err != nil || len(left) != 1 {
		t.Fatalf("quedan %d canales (%v), quería 1", len(left), err)
	}
}
