package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// serveForDrain arranca un servidor con la ruta /open y deja una petición
// dentro de ella.
func serveForDrain(t *testing.T, open http.HandlerFunc) (*http.Server, context.CancelFunc, <-chan string) {
	t.Helper()
	entered := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		open(w, r)
	})}
	cancelRequests := cancelableRequests(server)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(ln) }()
	t.Cleanup(func() { _ = server.Close() })
	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			body <- err.Error()
			return
		}
		defer resp.Body.Close() //nolint:errcheck
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	<-entered
	return server, cancelRequests, body
}

// Con una pestaña abierta el apagado agotaba siempre sus 30 s.
func TestDrainHTTP_NoEsperaALosSSE(t *testing.T) {
	server, cancelRequests, _ := serveForDrain(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	start := time.Now()
	drainHTTP(context.Background(), server, cancelRequests, 100*time.Millisecond, slog.New(slog.DiscardHandler))
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("tardó %v", took)
	}
}

// Una petición normal en curso termina: no se corta a la primera.
func TestDrainHTTP_DejaTerminarLoCorto(t *testing.T) {
	server, cancelRequests, body := serveForDrain(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(100 * time.Millisecond):
			_, _ = io.WriteString(w, "hecho")
		case <-r.Context().Done():
		}
	})
	drainHTTP(context.Background(), server, cancelRequests, 10*time.Second, slog.New(slog.DiscardHandler))
	if got := <-body; got != "hecho" {
		t.Errorf("respuesta = %q", got)
	}
}
