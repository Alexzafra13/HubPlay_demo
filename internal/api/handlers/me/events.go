package me

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/event"
	"hubplay/internal/notification"
)

// sseKeepaliveInterval: nginx corta a los 60 s sin tráfico, y otros a los 30.
const sseKeepaliveInterval = 25 * time.Second

// serverEvents: avisos del servidor, para cualquiera con sesión.
var serverEvents = []event.Type{
	event.LibraryScanStarted,
	event.LibraryScanProgress,
	event.LibraryScanCompleted,
	event.ItemAdded,
	event.ItemUpdated,
	event.ItemRemoved,
	event.MetadataUpdated,
	event.TranscodeStarted,
	event.TranscodeCompleted,
	event.ChannelAdded,
	event.ChannelRemoved,
	event.EPGUpdated,
	event.PlaylistRefreshed,
	event.PlaylistRefreshFailed,
	event.ChannelHealthChanged,
	event.SegmentDetectStarted,
	event.SegmentDetectProgress,
	event.SegmentDetectCompleted,
}

// ownEvents: avisos de una persona. Solo le llegan a ella, así que quien los
// publica pone su user_id en Data.
var ownEvents = []event.Type{
	event.ProgressUpdated,
	event.PlayedToggled,
	event.FavoriteToggled,
	event.ChannelOrderUpdated,
	event.UserLoggedIn,
	event.UserLoggedOut,
	event.UploadPhase,
	event.UploadDone,
	event.UploadError,
	notification.EventCreated,
}

// EventHandler sirve los avisos en vivo (SSE).
type EventHandler struct {
	bus     handlers.EventBusSubscriber
	limiter *handlers.SSELimiter
	logger  *slog.Logger
}

// NewEventHandler: limiter nil = sin tope de conexiones (tests).
func NewEventHandler(bus handlers.EventBusSubscriber, limiter *handlers.SSELimiter, logger *slog.Logger) *EventHandler {
	return &EventHandler{bus: bus, limiter: limiter, logger: logger.With("module", "sse")}
}

// Stream (/events): los del servidor y los propios por la misma conexión. Es
// el de la web: el navegador solo abre seis por servidor entre todas las
// pestañas.
func (h *EventHandler) Stream(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, true)
}

// StreamOwn (/me/events): solo los propios. Es el de la app de TV.
func (h *EventHandler) StreamOwn(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, false)
}

func (h *EventHandler) serve(w http.ResponseWriter, r *http.Request, server bool) {
	_ = handlers.DisableWriteDeadline(w)
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		handlers.RespondError(w, r, http.StatusInternalServerError, "SSE_NOT_SUPPORTED", "streaming not supported")
		return
	}
	// Antes de las cabeceras: con la respuesta empezada ya no cabe un 503.
	if h.limiter != nil {
		release, err := h.limiter.Acquire(claims.UserID)
		if err != nil {
			w.Header().Set("Retry-After", "30")
			handlers.RespondError(w, r, http.StatusServiceUnavailable, "SSE_CAP_EXCEEDED",
				"too many concurrent event streams; retry shortly")
			return
		}
		defer release()
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", handlers.CacheControlNoCache)
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // nginx no debe acumular
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// Un cliente lento pierde avisos; no frena a quien los publica.
	eventCh := make(chan event.Event, 64)
	var dropped atomic.Int64
	send := func(e event.Event) {
		select {
		case eventCh <- e:
		default:
			dropped.Add(1)
		}
	}
	for _, t := range ownEvents {
		defer h.bus.Subscribe(t, func(e event.Event) {
			if id, _ := e.Data["user_id"].(string); id == claims.UserID {
				send(e)
			}
		})()
	}
	if server {
		types := serverEvents
		// Dicen qué se está bajando: como en la API, solo para admins.
		if claims.Role == "admin" {
			types = append(slices.Clone(types), event.TorrentDownload)
		}
		for _, t := range types {
			defer h.bus.Subscribe(t, send)()
		}
	}

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	keepalive := time.NewTicker(sseKeepaliveInterval)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			if n := dropped.Load(); n > 0 {
				h.logger.Warn("SSE events dropped (slow client)", "user_id", claims.UserID, "dropped", n)
			}
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
		case e := <-eventCh:
			data, err := json.Marshal(map[string]any{"type": e.Type, "data": e.Data})
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, data)
		}
		flusher.Flush()
	}
}
