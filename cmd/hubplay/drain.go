package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// drainGrace es lo que se espera a que terminen solas las peticiones en
// curso, y otra vez tras cancelarlas.
const drainGrace = 3 * time.Second

// cancelableRequests cuelga el contexto de todas las peticiones de uno que se
// puede cancelar. Hay que llamarlo antes de arrancar el servidor.
func cancelableRequests(server *http.Server) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	return cancel
}

// drainHTTP para el servidor. Una pestaña abierta mantiene sus avisos en
// directo (SSE) para siempre: sin cancelarlos, apagar esperaba los 30 s
// enteros cada vez y los servicios se quedaban sin tiempo para cerrar.
func drainHTTP(ctx context.Context, server *http.Server, cancelRequests context.CancelFunc, grace time.Duration, logger *slog.Logger) {
	defer cancelRequests()
	stop := func() error {
		ctx, cancel := context.WithTimeout(ctx, grace)
		defer cancel()
		return server.Shutdown(ctx)
	}
	if stop() == nil {
		return
	}
	cancelRequests()
	if stop() == nil {
		return
	}
	logger.Warn("requests still running at shutdown, closing their connections")
	if err := server.Close(); err != nil {
		logger.Error("HTTP server close error", "error", err)
	}
}
