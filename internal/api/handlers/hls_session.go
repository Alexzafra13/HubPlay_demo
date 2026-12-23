package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"hubplay/internal/domain"
	"hubplay/internal/stream"
)

// Playlist y segmentos de una sesión HLS. Lo comparten la reproducción
// local y la de un amigo: lo que cambia entre ellas es quién puede ver qué,
// no cómo se sirve.

// SegmentDurationSeconds es el -hls_time de ffmpeg y la duración que
// declara el manifest: tienen que coincidir o los saltos se descuadran.
const SegmentDurationSeconds float64 = 6

// Lo que se espera a un segmento que el ffmpeg en marcha está a punto de
// producir: cubre un encode algo más lento que tiempo real y el arranque
// en frío de la GPU.
const segmentPendingWait = 20 * time.Second

// Solo nombres que genera ffmpeg: nada de rutas.
var validSegmentName = regexp.MustCompile(`^(segment\d{5}\.ts|stream\.m3u8)$`)

var segmentIndexPattern = regexp.MustCompile(`^segment(\d+)\.ts$`)

// ValidSegmentName dice si es un nombre de fichero que ffmpeg genera.
func ValidSegmentName(name string) bool { return validSegmentName.MatchString(name) }

// SegmentNumber saca el número de "segment00042.ts". false para stream.m3u8.
func SegmentNumber(name string) (int, bool) {
	m := segmentIndexPattern.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// WritePlaylistHeaders pone las cabeceras de una playlist HLS.
func WritePlaylistHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", CacheControlNoCache)
}

// ServeQualityPlaylist escribe el manifest VOD completo desde el principio:
// así el reproductor deja saltar a cualquier punto y los segmentos que
// faltan se generan al pedirlos. segmentTpl es la URL de un segmento con
// %05d en el número.
func ServeQualityPlaylist(w http.ResponseWriter, r *http.Request, ms *stream.ManagedSession, durationTicks int64, segmentTpl string) {
	if plan := ms.SegmentPlan(); plan != nil {
		// Remux por segmentos: duraciones reales, cortadas en keyframes.
		WritePlaylistHeaders(w)
		_, _ = w.Write([]byte(plan.Manifest(segmentTpl)))
		return
	}
	if durationTicks > 0 {
		duration := float64(durationTicks) / 10_000_000
		WritePlaylistHeaders(w)
		_, _ = w.Write([]byte(stream.SynthesizeVODManifest(duration, SegmentDurationSeconds, segmentTpl)))
		return
	}

	// Sin duración conocida (raro) no hay manifest sintético: se sirve el
	// que va escribiendo ffmpeg y no se puede saltar.
	manifestPath := ms.ManifestPath()
	if err := WaitForFile(r.Context(), manifestPath, 10*time.Second); err != nil {
		HandleServiceError(w, r, domain.NewTranscodePending())
		return
	}
	WritePlaylistHeaders(w)
	http.ServeFile(w, r, manifestPath)
}

// ServeSegment sirve un segmento de una sesión viva:
//
//  1. Si ya está en disco, se sirve.
//  2. Si el ffmpeg en marcha lo va a producir pronto, se espera: reiniciarlo
//     con hardware lento tiraba el trabajo y entraba en bucle (PB-19).
//  3. Si no (salto lejano o atrás, ffmpeg muerto), se reinicia ffmpeg en ese
//     segmento y se espera al fichero.
//  4. Si aun así no aparece, 404: el player reintenta.
func ServeSegment(w http.ResponseWriter, r *http.Request, streams StreamManagerService, logger *slog.Logger, key string, ms *stream.ManagedSession, segmentFile string) {
	// Remux por segmentos: cada uno se genera al pedirlo, no hay ffmpeg
	// que esperar ni reiniciar.
	if ms.SegmentPlan() != nil {
		serveSegmentedRemux(w, r, logger, ms, segmentFile)
		return
	}

	segIdx, numbered := SegmentNumber(segmentFile)
	if numbered {
		ms.Requested(segIdx)
	}
	segmentPath := filepath.Join(ms.OutputDir, segmentFile)
	if filepath.Dir(segmentPath) != ms.OutputDir {
		RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "invalid segment path")
		return
	}
	if FileReady(segmentPath) {
		serveSegmentFile(w, r, segmentPath)
		return
	}

	if !numbered {
		// stream.m3u8: el manifest de ffmpeg, solo sin duración conocida.
		waitAndServeSegment(w, r, segmentPath, 30*time.Second, "segment not available")
		return
	}

	if streams.SegmentPending(key, segIdx) {
		if err := WaitForFile(r.Context(), segmentPath, segmentPendingWait); err == nil {
			serveSegmentFile(w, r, segmentPath)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		// No llegó a tiempo: ffmpeg atascado, se reinicia.
	}

	if err := streams.RestartSessionAt(key, segIdx, SegmentDurationSeconds); err != nil {
		// 429 y Retry-After: un cliente sano se calma; uno con un bucle de
		// seeks al menos deja de reiniciar ffmpeg sin parar.
		if errors.Is(err, stream.ErrRestartRateLimited) {
			w.Header().Set("Retry-After", "5")
			RespondError(w, r, http.StatusTooManyRequests, "RESTART_RATE_LIMITED", "too many seek restarts in a short window")
			return
		}
		logger.Error("seek restart failed", "key", key, "segment", segIdx, "error", err)
		RespondError(w, r, http.StatusServiceUnavailable, "RESTART_FAILED", "could not restart transcode at requested offset")
		return
	}
	waitAndServeSegment(w, r, segmentPath, 15*time.Second, "segment not available after restart")
}

func serveSegmentedRemux(w http.ResponseWriter, r *http.Request, logger *slog.Logger, ms *stream.ManagedSession, segmentFile string) {
	segIdx, ok := SegmentNumber(segmentFile)
	if !ok {
		RespondError(w, r, http.StatusNotFound, "SEGMENT_NOT_FOUND", "segment not available")
		return
	}
	path, err := ms.EnsureSegment(r.Context(), segIdx)
	switch {
	case err == nil:
		serveSegmentFile(w, r, path)
	case stream.IsSegmentOutOfRange(err):
		RespondError(w, r, http.StatusNotFound, "SEGMENT_NOT_FOUND", "segment not available")
	case r.Context().Err() != nil:
		// El cliente se fue (seek rápido).
	case errors.Is(err, context.Canceled):
		// La sesión se paró a medias (cerró el player o cambió de pista).
		logger.Debug("segmented remux canceled", "segment", segIdx)
		RespondError(w, r, http.StatusServiceUnavailable, "SEGMENT_FAILED", "could not produce segment")
	default:
		logger.Error("segmented remux failed", "segment", segIdx, "error", err)
		RespondError(w, r, http.StatusServiceUnavailable, "SEGMENT_FAILED", "could not produce segment")
	}
}

func waitAndServeSegment(w http.ResponseWriter, r *http.Request, path string, timeout time.Duration, notFound string) {
	if err := WaitForFile(r.Context(), path, timeout); err != nil {
		RespondError(w, r, http.StatusNotFound, "SEGMENT_NOT_FOUND", notFound)
		return
	}
	serveSegmentFile(w, r, path)
}

func serveSegmentFile(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", CacheControlHourly)
	http.ServeFile(w, r, path)
}

// MasterPlaylistProfiles son las calidades que se ofrecen por HLS.
var MasterPlaylistProfiles = []string{"1080p", "720p", "480p", "360p"}

// SourceHeight es la altura del vídeo original, para no anunciar calidades
// por encima de la fuente: gastarían huecos de transcode en reescalados
// inútiles (PB-10). 0 si no se sabe.
func SourceHeight(ctx context.Context, streams MediaStreamRepository, itemID string) int {
	mediaStreams, err := streams.ListByItem(ctx, itemID)
	if err != nil {
		return 0
	}
	height := 0
	for _, s := range mediaStreams {
		if s.StreamType == "video" && s.Height > height {
			height = s.Height
		}
	}
	return height
}
