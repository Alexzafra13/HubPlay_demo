package me

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hubplay/internal/auth"
	"hubplay/internal/event"
	"hubplay/internal/testutil"
)

// newSSETestServerWithRole monta el handler SSE con claims inyectados en
// el contexto (como haría el middleware de auth) para el rol dado.
func newSSETestServerWithRole(t *testing.T, role string) (*event.Bus, *httptest.Server) {
	t.Helper()
	bus := event.NewBus(testutil.NopLogger())
	h := NewEventHandler(bus, nil, testutil.NopLogger())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithClaims(r.Context(), &auth.Claims{UserID: "u1", Username: "u", Role: role})
		h.Stream(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	return bus, srv
}

func openSSE(t *testing.T, url string) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		cancel()
		t.Fatalf("connect: %v", err)
	}
	return func() {
		cancel()
		_ = resp.Body.Close()
	}
}

// TestEventHandler_TorrentDownloadEvents_AdminOnly: los eventos de descarga
// de torrent revelan qué se está bajando y en la API REST son admin-only
// (GET /torrent/downloads); el SSE debe aplicar el mismo límite.
func TestEventHandler_TorrentDownloadEvents_AdminOnly(t *testing.T) {
	t.Run("user no se suscribe a TorrentDownload", func(t *testing.T) {
		bus, srv := newSSETestServerWithRole(t, "user")
		closeConn := openSSE(t, srv.URL)
		defer closeConn()
		waitForHandlerCount(t, bus, event.ItemAdded, 1)
		if n := bus.HandlerCount(event.TorrentDownload); n != 0 {
			t.Errorf("non-admin must not subscribe to TorrentDownload, got %d handlers", n)
		}
	})
	t.Run("admin sí", func(t *testing.T) {
		bus, srv := newSSETestServerWithRole(t, "admin")
		closeConn := openSSE(t, srv.URL)
		defer closeConn()
		waitForHandlerCount(t, bus, event.TorrentDownload, 1)
	})
}

// La web abre una sola conexión: por /events llegan también los avisos
// propios, y nunca los de otra persona.
func TestEventHandler_Stream_LlevaLosPropios(t *testing.T) {
	bus, srv := newSSETestServerWithRole(t, "user") // user_id u1
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	waitForHandlerCount(t, bus, event.UploadDone, 1)
	waitForHandlerCount(t, bus, event.ProgressUpdated, 1)

	bus.Publish(event.Event{Type: event.ProgressUpdated, Data: map[string]any{"user_id": "u2", "item_id": "ajeno"}})
	bus.Publish(event.Event{Type: event.UploadDone, Data: map[string]any{"user_id": "u1", "id": "propio"}})
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if strings.Contains(sc.Text(), "ajeno") {
			t.Fatal("llegó el aviso de otra persona")
		}
		if strings.Contains(sc.Text(), "propio") {
			return
		}
	}
	t.Fatalf("no llegó el aviso propio: %v", sc.Err())
}
