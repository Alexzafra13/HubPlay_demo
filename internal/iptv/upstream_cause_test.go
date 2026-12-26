package iptv

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCauseOfStderr(t *testing.T) {
	// Líneas copiadas de ffmpeg 6.1 contra un proveedor de mentira.
	cases := map[string]UpstreamCause{
		"": CauseUnknown,
		"[http @ 0x55] HTTP error 401 Unauthorized":                                 CauseRejected,
		"[http @ 0x55] HTTP error 403 Forbidden":                                    CauseRejected,
		"[http @ 0x55] HTTP error 458 ":                                             CauseRejected,
		"[http @ 0x55] HTTP error 404 Not Found":                                    CauseNotFound,
		"[http @ 0x55] HTTP error 410 Gone":                                         CauseNotFound,
		"[http @ 0x55] HTTP error 408 Request Timeout":                              CauseNoAnswer,
		"[http @ 0x55] HTTP error 503 Service Unavailable":                          CauseUnknown,
		"[tcp @ 0x55] Connection to tcp://127.0.0.1:9 failed: Connection refused":   CauseNoAnswer,
		"[tcp @ 0x55] Failed to resolve hostname x: Name or service not known":      CauseNoAnswer,
		"[in#0 @ 0x55] Error opening input: Connection timed out":                   CauseNoAnswer,
		"Could not find codec parameters for stream 0 (Video: hevc)":                CauseUnknown,
		"[http @ 0x55] HTTP error 503 Busy\n[http @ 0x55] HTTP error 403 Forbidden": CauseRejected,
	}
	for tail, want := range cases {
		if got := causeOfStderr(tail); got != want {
			t.Errorf("causeOfStderr(%q) = %d, quería %d", tail, got, want)
		}
	}
}

// Canal que pasa por ffmpeg: la causa llega hasta quien pide la lista.
func TestTransmux_FalloConCausa(t *testing.T) {
	for mode, want := range map[string]UpstreamCause{
		"http_403":     CauseRejected,
		"http_404":     CauseNotFound,
		"stderr_crash": CauseNoAnswer,
		"codec_crash":  CauseUnknown,
	} {
		t.Run(mode, func(t *testing.T) {
			m := newTestManager(t, mode, 0)
			t.Cleanup(m.Shutdown)
			_, err := m.GetOrStart(context.Background(), "ch", "http://example.test/live.ts")
			if !errors.Is(err, ErrTransmuxFailed) {
				t.Fatalf("err = %v, quería ErrTransmuxFailed", err)
			}
			if got := CauseOf(err); got != want {
				t.Errorf("causa %d, quería %d", got, want)
			}
		})
	}
}

// Canal HLS, sin ffmpeg: la causa sale del código o del fallo de red.
func TestCauseOf_Proxy(t *testing.T) {
	unblockLoopback(t)
	old := reconnectBackoffs
	reconnectBackoffs = nil
	t.Cleanup(func() { reconnectBackoffs = old })

	for status, want := range map[int]UpstreamCause{
		http.StatusUnauthorized: CauseRejected,
		http.StatusNotFound:     CauseNotFound,
		http.StatusBadGateway:   CauseUnknown,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		err := newTestProxy(nil).ProxyStream(context.Background(), httptest.NewRecorder(), "c", srv.URL)
		srv.Close()
		if got := CauseOf(err); got != want {
			t.Errorf("%d: causa %d, quería %d (%v)", status, got, want, err)
		}
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	err := newTestProxy(nil).ProxyStream(context.Background(), httptest.NewRecorder(), "c", url)
	if got := CauseOf(err); got != CauseNoAnswer {
		t.Errorf("proveedor apagado: causa %d, quería %d (%v)", got, CauseNoAnswer, err)
	}
}

// La dirección bloqueada llega envuelta en un error de red, pero no es que
// el proveedor no conteste.
func TestCauseOf_DireccionBloqueada(t *testing.T) {
	err := fmt.Errorf("connect: %w", &net.OpError{Op: "dial", Err: ErrUnsafeUpstream})
	if got := CauseOf(err); got != CauseUnknown {
		t.Errorf("causa %d, quería %d", got, CauseUnknown)
	}
}

// 408 es "tardé demasiado", no "no": se reintenta como el 429.
func TestStreamWithReconnect_408SeReintenta(t *testing.T) {
	unblockLoopback(t)
	old := reconnectBackoffs
	reconnectBackoffs = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { reconnectBackoffs = old })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusRequestTimeout)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:2,\nseg.ts\n"))
	}))
	defer srv.Close()

	rr := httptest.NewRecorder()
	if err := newTestProxy(nil).streamWithReconnect(context.Background(), rr, "c", srv.URL); err != nil {
		t.Fatalf("no se reintentó: %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("%d peticiones, quería 2", hits.Load())
	}
}
