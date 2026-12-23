package iptv

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// silentLogger returns a logger that drops output — keeps test runs quiet.
func silentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

// unblockLoopback lets tests hit httptest servers (which bind to 127.0.0.1)
// without tripping the SSRF guard. Restored on cleanup.
func unblockLoopback(t *testing.T) {
	t.Helper()
	prev := blockedIP
	blockedIP = func(net.IP) bool { return false }
	t.Cleanup(func() { blockedIP = prev })
}

// ─── isSafeUpstream ─────────────────────────────────────────────────────────

func TestIsSafeUpstream_RejectsNonHTTP(t *testing.T) {
	t.Parallel()
	cases := []string{
		"file:///etc/passwd",
		"ftp://example.com/x",
		"javascript:alert(1)",
		"data:text/plain,hi",
		"",
	}
	for _, in := range cases {
		err := isSafeUpstream(in, false)
		if !errors.Is(err, ErrUnsafeUpstream) {
			t.Errorf("%q: want ErrUnsafeUpstream, got %v", in, err)
		}
	}
}

func TestIsSafeUpstream_RejectsLiteralPrivateIPs(t *testing.T) {
	t.Parallel()
	cases := []string{
		"http://127.0.0.1/",
		"http://127.0.0.1:8080/x",
		"http://10.0.0.1/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/", // AWS IMDS
		"http://172.16.0.1/",
		"http://[::1]/",
		"http://0.0.0.0/",
	}
	for _, in := range cases {
		err := isSafeUpstream(in, false)
		if !errors.Is(err, ErrUnsafeUpstream) {
			t.Errorf("%q: want ErrUnsafeUpstream, got %v", in, err)
		}
	}
}

// AllowPrivate=true salta el block de IP: los upstreams de LAN/loopback
// (tuners HDHomeRun/tvheadend) pasan, pero scheme/host se siguen validando.
func TestIsSafeUpstream_AllowPrivate(t *testing.T) {
	t.Parallel()
	allowed := []string{
		"http://127.0.0.1:8080/x",
		"http://10.0.0.1/playlist.m3u8",
		"http://192.168.1.50/stream.ts",
		"http://hdhomerun.local/auto/v5.1",
	}
	for _, in := range allowed {
		if err := isSafeUpstream(in, true); err != nil {
			t.Errorf("%q: con allowPrivate debería pasar, got %v", in, err)
		}
	}
	// Scheme/host siguen validados aunque allowPrivate esté activo.
	for _, in := range []string{"file:///etc/passwd", "http:///nohost"} {
		if err := isSafeUpstream(in, true); !errors.Is(err, ErrUnsafeUpstream) {
			t.Errorf("%q: scheme/host inválido debe fallar aún con allowPrivate, got %v", in, err)
		}
	}
}

// Los tests siguientes mutan `blockedIP` (var package-level) vía
// `unblockLoopback` o asignación directa. No pueden usar t.Parallel
// hasta que el seam pase a inyección por struct (F15-2 ext).
func TestIsSafeUpstream_AcceptsPublicIPs(t *testing.T) {
	// Override blockedIP so only the scheme + parse checks apply.
	unblockLoopback(t)
	if err := isSafeUpstream("http://1.1.1.1/", false); err != nil {
		t.Errorf("1.1.1.1 should be allowed, got %v", err)
	}
	// Un nombre que resuelve sin Internet (blockedIP está anulado).
	if err := isSafeUpstream("https://localhost/", false); err != nil {
		t.Errorf("localhost should be allowed, got %v", err)
	}
}

// ─── fetchUpstream ──────────────────────────────────────────────────────────

func TestStreamProxy_FetchUpstream_LoopbackRejectedWhenGuardActive(t *testing.T) {
	t.Parallel()
	// Don't override blockedIP — the production guard should reject this.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pwned"))
	}))
	defer srv.Close()

	p := NewStreamProxy(silentLogger())
	_, _, err := p.fetchUpstream(context.Background(), srv.URL)
	if !errors.Is(err, ErrUnsafeUpstream) {
		t.Fatalf("want ErrUnsafeUpstream, got %v", err)
	}
}

func TestStreamProxy_FetchUpstream_RedirectIntoLoopbackBlocked(t *testing.T) {
	// A public-looking upstream that 302s to a loopback target. The CheckRedirect
	// validator must reject the hop. Simulated by running TWO servers — we
	// unblock loopback for the INITIAL call but keep the redirect validator
	// active, so the hop gets caught.
	//
	// To make this testable we stand up a single server and have its handler
	// redirect to a literal private-IP URL that would resolve without a DNS hit.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// http.Redirect en Go 1.25 dereferencia r.Method para decidir
		// si añade body HTML — pasar nil panica. Antes era tolerante.
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer srv.Close()

	// The initial call to srv (on 127.0.0.1) must pass the guard; the redirect
	// to 169.254... must NOT. Override blockedIP to allow loopback but still
	// reject link-local.
	prev := blockedIP
	blockedIP = func(ip net.IP) bool {
		return ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	defer func() { blockedIP = prev }()

	p := NewStreamProxy(silentLogger())
	_, _, err := p.fetchUpstream(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected redirect-into-link-local to be blocked, got nil error")
	}
	// The error bubbles up wrapped — we just need to confirm it fired.
	if !strings.Contains(err.Error(), "connect") && !strings.Contains(err.Error(), "unsafe") {
		t.Errorf("err should indicate redirect rejection: %v", err)
	}
}

func TestStreamProxy_FetchUpstream_SuccessOnAllowedUpstream(t *testing.T) {
	unblockLoopback(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	p := NewStreamProxy(silentLogger())
	resp, finalURL, err := p.fetchUpstream(context.Background(), srv.URL+"/p")
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	_ = resp.Body.Close()
	if finalURL == "" {
		t.Error("finalURL empty")
	}
}

// ─── ProxyURL (the endpoint an authenticated client can hit) ────────────────

func TestStreamProxy_ProxyURL_RejectsSchemeChange(t *testing.T) {
	t.Parallel()
	p := NewStreamProxy(silentLogger())
	rr := httptest.NewRecorder()
	err := p.ProxyURL(context.Background(), rr, "c-1", "file:///etc/passwd")
	// ProxyURL catches the scheme at the top-level parse and returns an error
	// directly (handler will log and ignore).
	if err == nil {
		t.Fatal("expected error for file:// scheme")
	}
}

func TestStreamProxy_ProxyURL_RejectsLoopbackWithoutOverride(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("leak"))
	}))
	defer srv.Close()

	p := NewStreamProxy(silentLogger())
	rr := httptest.NewRecorder()
	// ProxyURL receives a URL-encoded value (that's how the handler passes
	// it); simulate that.
	_ = p.ProxyURL(context.Background(), rr, "c-1", srv.URL)
	// fetchUpstream returns ErrUnsafeUpstream which ProxyURL converts to a
	// 502 Bad Gateway.
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("status: got %d want 502", rr.Code)
	}
}

// ─── Listener counter (relay cleanup regression) ────────────────────────────

func TestStreamProxy_ActiveRelays_IncrementsAndDecrements(t *testing.T) {
	t.Parallel()
	p := NewStreamProxy(silentLogger())
	// Manually manipulate the relay map (ProxyStream opens a real upstream
	// which is out of scope for this unit test).
	p.mu.Lock()
	p.relays["c-1"] = &relay{channelID: "c-1", streamURL: "x", listeners: 2}
	p.mu.Unlock()

	if got := p.ActiveRelays(); got != 1 {
		t.Errorf("ActiveRelays: got %d want 1", got)
	}

	p.removeListener("c-1")
	if got := p.ActiveRelays(); got != 1 {
		t.Errorf("after one removeListener with 2 listeners, relay should still exist; ActiveRelays=%d", got)
	}

	p.removeListener("c-1")
	if got := p.ActiveRelays(); got != 0 {
		t.Errorf("after removing last listener, relay should be gone; ActiveRelays=%d", got)
	}
}

func TestStreamProxy_Shutdown_ClearsRelays(t *testing.T) {
	t.Parallel()
	p := NewStreamProxy(silentLogger())
	p.mu.Lock()
	p.relays["a"] = &relay{listeners: 1}
	p.relays["b"] = &relay{listeners: 3}
	p.mu.Unlock()

	p.ClearRelays()
	if got := p.ActiveRelays(); got != 0 {
		t.Errorf("after Shutdown, ActiveRelays = %d want 0", got)
	}
}

// Un nombre que resuelve a una IP bloqueada se corta al conectar (en el
// Control del dialer, con la IP real): así no hay hueco de DNS rebinding
// entre comprobar y conectar, ni una consulta DNS extra por segmento.
func TestStreamProxy_FetchUpstream_HostnameToLoopbackBlockedAtDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("should not be reached"))
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())

	p := NewStreamProxy(silentLogger())
	_, _, err := p.fetchUpstream(context.Background(), "http://localhost:"+port+"/live.ts")
	if !errors.Is(err, ErrUnsafeUpstream) {
		t.Fatalf("want ErrUnsafeUpstream, got %v", err)
	}

	p.SetAllowPrivateUpstreams(true)
	resp, _, err := p.fetchUpstream(context.Background(), "http://localhost:"+port+"/live.ts")
	if err != nil {
		t.Fatalf("con allow_private_upstreams debe conectar: %v", err)
	}
	_ = resp.Body.Close()
}

func TestStreamProxy_DialControl(t *testing.T) {
	p := NewStreamProxy(silentLogger())
	for addr, wantBlocked := range map[string]bool{
		"127.0.0.1:80":       true,
		"10.1.2.3:443":       true,
		"169.254.169.254:80": true,
		"[::1]:80":           true,
		"8.8.8.8:443":        false,
		"no-es-una-ip:80":    true,
	} {
		err := p.dialControl("tcp", addr, nil)
		if blocked := errors.Is(err, ErrUnsafeUpstream); blocked != wantBlocked {
			t.Errorf("%s: blocked=%v, want %v (err=%v)", addr, blocked, wantBlocked, err)
		}
	}
}

// PB-31: un upstream que deja de mandar datos sin cerrar la conexión se
// corta por inactividad y el bucle de reconexión abre otra. Antes la
// lectura se quedaba bloqueada para siempre (imagen congelada).
func TestStreamProxy_StalledUpstreamReconnects(t *testing.T) {
	unblockLoopback(t)
	prev := upstreamStallTimeout
	upstreamStallTimeout = 200 * time.Millisecond
	t.Cleanup(func() { upstreamStallTimeout = prev })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		if hits.Add(1) == 1 {
			_, _ = w.Write([]byte("AAAA"))
			w.(http.Flusher).Flush()
			<-r.Context().Done() // colgado: ni datos ni cierre
			return
		}
		_, _ = w.Write([]byte("BBBB"))
	}))
	defer srv.Close()

	p := NewStreamProxy(silentLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rec := httptest.NewRecorder()
	_ = p.ProxyStream(ctx, rec, "", srv.URL+"/live.ts")

	if hits.Load() < 2 {
		t.Fatalf("conexiones al upstream = %d, want >= 2 (debió reconectar)", hits.Load())
	}
	if body := rec.Body.String(); !strings.HasPrefix(body, "AAAABBBB") {
		t.Errorf("body = %q, want AAAABBBB...", body)
	}
}
