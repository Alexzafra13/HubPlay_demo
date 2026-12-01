package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/stream"
)

// Solo nombres que genera ffmpeg: nada de rutas.
var validSegmentName = regexp.MustCompile(`^(segment\d{5}\.ts|stream\.m3u8)$`)

var segmentIndexPattern = regexp.MustCompile(`^segment(\d+)\.ts$`)

// Lo que se espera a un segmento que el ffmpeg en marcha está a punto de
// producir: cubre un encode algo más lento que tiempo real y el arranque
// en frío de la GPU.
const segmentPendingWait = 20 * time.Second

// segmentNumber saca el número de "segment00042.ts". false para stream.m3u8.
func segmentNumber(name string) (int, bool) {
	m := segmentIndexPattern.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// Segment sirve un segmento HLS:
//
//  1. Si ya está en disco, se sirve.
//  2. Si el ffmpeg en marcha lo va a producir pronto, se espera: reiniciarlo
//     con hardware lento tiraba el trabajo y entraba en bucle (PB-19).
//  3. Si no (salto lejano o atrás, ffmpeg muerto), se reinicia ffmpeg en ese
//     segmento y se espera al fichero.
//  4. Si aun así no aparece, 404: el player reintenta.
func (h *StreamHandler) Segment(w http.ResponseWriter, r *http.Request) {
	longResponse(w)
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}
	segmentFile := handlers.RequireParam(w, r, "segment")
	if segmentFile == "" {
		return
	}
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	if !validSegmentName.MatchString(segmentFile) {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "invalid segment filename")
		return
	}

	audio, subtitle := trackSelection(r)
	key := stream.SessionKey(claims.UserID, itemID, quality, audio, subtitle)
	ms, ok := h.manager.GetSession(key)
	if !ok {
		ms = h.resumeSession(w, r, stream.StartSessionRequest{
			UserID:           claims.UserID,
			ItemID:           itemID,
			ProfileName:      quality,
			Caps:             stream.CapabilitiesFromRequest(r),
			AudioStreamIndex: audio,
			BurnSubIndex:     subtitle,
		}, segmentFile)
		if ms == nil {
			return
		}
	}

	// Remux por segmentos: cada uno se genera al pedirlo, no hay ffmpeg
	// que esperar ni reiniciar.
	if ms.SegmentPlan() != nil {
		h.serveSegmentedRemux(w, r, ms, segmentFile)
		return
	}

	segmentPath := filepath.Join(ms.OutputDir, segmentFile)
	if filepath.Dir(segmentPath) != ms.OutputDir {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "invalid segment path")
		return
	}
	if fileReady(segmentPath) {
		serveSegment(w, r, segmentPath)
		return
	}

	segIdx, ok := segmentNumber(segmentFile)
	if !ok {
		// stream.m3u8: el manifest de ffmpeg, solo sin duración conocida.
		h.waitAndServe(w, r, segmentPath, 30*time.Second, "segment not available")
		return
	}

	if h.manager.SegmentPending(key, segIdx) {
		if err := waitForFile(r.Context(), segmentPath, segmentPendingWait); err == nil {
			serveSegment(w, r, segmentPath)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		// No llegó a tiempo: ffmpeg atascado, se reinicia.
	}

	if err := h.manager.RestartSessionAt(key, segIdx, segmentDurationSeconds); err != nil {
		// 429 y Retry-After: un cliente sano se calma; uno con un bucle de
		// seeks al menos deja de reiniciar ffmpeg sin parar.
		if errors.Is(err, stream.ErrRestartRateLimited) {
			w.Header().Set("Retry-After", "5")
			handlers.RespondError(w, r, http.StatusTooManyRequests, "RESTART_RATE_LIMITED", "too many seek restarts in a short window")
			return
		}
		h.logger.Error("seek restart failed", "key", key, "segment", segIdx, "error", err)
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "RESTART_FAILED", "could not restart transcode at requested offset")
		return
	}
	h.waitAndServe(w, r, segmentPath, 15*time.Second, "segment not available after restart")
}

// resumeSession recrea una sesión que se cerró por inactividad durante una
// pausa larga. Con manifest VOD el player no vuelve a pedir la playlist: sin
// esto, al reanudar todo daba SESSION_NOT_FOUND. nil = respuesta ya escrita.
func (h *StreamHandler) resumeSession(w http.ResponseWriter, r *http.Request, req stream.StartSessionRequest, segmentFile string) *stream.ManagedSession {
	segIdx, ok := segmentNumber(segmentFile)
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "SESSION_NOT_FOUND", "no active transcode session")
		return nil
	}
	// La sesión era la prueba de acceso: sin ella, se comprueba otra vez.
	if h.loadItem(w, r) == nil {
		return nil
	}

	req.StartTime = float64(segIdx) * segmentDurationSeconds
	ms, err := h.manager.StartSession(r.Context(), req)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return nil
	}
	if ms.Decision.Method == stream.MethodDirectPlay {
		handlers.RespondError(w, r, http.StatusNotFound, "SESSION_NOT_FOUND", "no active transcode session")
		return nil
	}
	h.logger.Info("stream session resumed after idle cleanup", "item_id", req.ItemID, "segment", segIdx)
	return ms
}

func (h *StreamHandler) serveSegmentedRemux(w http.ResponseWriter, r *http.Request, ms *stream.ManagedSession, segmentFile string) {
	segIdx, ok := segmentNumber(segmentFile)
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "SEGMENT_NOT_FOUND", "segment not available")
		return
	}
	path, err := ms.EnsureSegment(r.Context(), segIdx)
	switch {
	case err == nil:
		serveSegment(w, r, path)
	case stream.IsSegmentOutOfRange(err):
		handlers.RespondError(w, r, http.StatusNotFound, "SEGMENT_NOT_FOUND", "segment not available")
	case r.Context().Err() != nil:
		// El cliente se fue (seek rápido).
	case errors.Is(err, context.Canceled):
		// La sesión se paró a medias (cerró el player o cambió de pista).
		h.logger.Debug("segmented remux canceled", "segment", segIdx)
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "SEGMENT_FAILED", "could not produce segment")
	default:
		h.logger.Error("segmented remux failed", "segment", segIdx, "error", err)
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "SEGMENT_FAILED", "could not produce segment")
	}
}

func (h *StreamHandler) waitAndServe(w http.ResponseWriter, r *http.Request, path string, timeout time.Duration, notFound string) {
	if err := waitForFile(r.Context(), path, timeout); err != nil {
		handlers.RespondError(w, r, http.StatusNotFound, "SEGMENT_NOT_FOUND", notFound)
		return
	}
	serveSegment(w, r, path)
}

func serveSegment(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", handlers.CacheControlHourly)
	http.ServeFile(w, r, path)
}

func fileReady(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

// waitForFile espera a que ffmpeg escriba path. Corta si el cliente se va.
func waitForFile(ctx context.Context, path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for !fileReady(path) {
		if !time.Now().Before(deadline) {
			return fmt.Errorf("timeout waiting for %s", filepath.Base(path))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil
}
