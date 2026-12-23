package stream

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Constantes de coalesce para RestartSessionAt. 2 segmentos Y 300ms
// cubren el fanout real de hls.js (~100ms, 3 segmentos adyacentes)
// sin bloquear re-clicks humanos (>=500ms).
const restartCoalesceWindow = 2
const restartCoalesceTimeWindow = 300 * time.Millisecond

// Rate limit per-sesión de restarts por minuto. 20 deja margen para
// power-user scrubbing y detecta runaway clients.
const (
	restartRateLimitWindow = 60 * time.Second
	restartRateLimitMax    = 20
)

// RestartSessionAt detiene el transcoder existente y lo re-arranca en
// el segmento dado. Path de seek-restart: el manifest VOD sintético
// lista todos los segmentos, y cuando el cliente pide uno que ffmpeg
// aún no produjo, reiniciamos en el offset correcto.
//
// Llamadas concurrentes se serializan por sesión vía ms.restartMu con
// coalesce de fanout hls.js. Rate-limited per-sesión para proteger
// contra runaway clients.
func (m *Manager) RestartSessionAt(key string, segmentIndex int, segmentDuration float64) error {
	m.mu.Lock()
	ms, ok := m.sessions[key]
	m.mu.Unlock()
	if !ok {
		return ErrSessionNotFound
	}
	// Remux por segmentos: no hay proceso que reiniciar, cada segmento
	// se genera bajo demanda.
	if ms.remux != nil {
		return nil
	}

	ms.restartMu.Lock()
	defer ms.restartMu.Unlock()

	// Coalesce: si el restart anterior fue reciente en tiempo Y cercano
	// en segmento, es fanout de hls.js — no reiniciar.
	delta := segmentIndex - ms.LastRestartSegment
	timeSinceRestart := m.now().Sub(ms.LastRestartTime)
	timeRecent := !ms.LastRestartTime.IsZero() && timeSinceRestart < restartCoalesceTimeWindow
	segmentNear := delta >= 0 && delta <= restartCoalesceWindow
	if timeRecent && segmentNear {
		m.logger.Debug("seek restart coalesced into in-flight fanout",
			"key", key,
			"requested_segment", segmentIndex,
			"current_start_segment", ms.LastRestartSegment,
			"since_last_restart", timeSinceRestart,
		)
		return nil
	}

	// Sliding-window rate limit.
	now := m.now()
	if now.Sub(ms.restartWindowStart) > restartRateLimitWindow {
		ms.restartWindowStart = now
		ms.restartWindowCount = 0
	}
	ms.restartWindowCount++
	if ms.restartWindowCount > restartRateLimitMax {
		m.logger.Warn("restart rate limit hit — likely client-side seek loop",
			"key", key,
			"requested_segment", segmentIndex,
			"window_count", ms.restartWindowCount,
		)
		return ErrRestartRateLimited
	}

	startTime := float64(segmentIndex) * segmentDuration
	if err := m.transcoder.RestartAt(ms.Session, ms.transcodeRequest(startTime, segmentIndex)); err != nil {
		return fmt.Errorf("restart transcode at segment %d: %w", segmentIndex, err)
	}

	m.mu.Lock()
	ms.LastAccessed = m.now()
	ms.LastRestartSegment = segmentIndex
	ms.LastRestartTime = m.now()
	m.mu.Unlock()

	m.logger.Info("session restarted at segment",
		"key", key,
		"segment", segmentIndex,
		"start_time", startTime,
	)
	return nil
}

// segmentLookahead: cuántos segmentos por delante del último producido
// se considera que el ffmpeg en marcha llegará solo (sin reiniciarlo).
const segmentLookahead = 3

// SegmentPending dice si el ffmpeg vivo de la sesión va a producir pronto
// el segmento pedido: está entre el punto de arranque y unos pocos
// segmentos por delante del último que hay en disco. Si es así, el
// handler debe esperar en vez de reiniciar: con hardware lento (encode
// más lento que tiempo real) reiniciar tira el trabajo hecho y entra en
// bucle de reinicios hasta el 429 (PB-19). Si no (salto lejano, hacia
// atrás o ffmpeg muerto), reiniciar ya, sin esperar.
func (m *Manager) SegmentPending(key string, segmentIndex int) bool {
	m.mu.Lock()
	ms, ok := m.sessions[key]
	start := 0
	if ok {
		start = ms.LastRestartSegment
	}
	m.mu.Unlock()
	if !ok || segmentIndex < start {
		return false
	}
	p := ms.process()
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
	}
	return segmentIndex <= lastSegmentOnDisk(ms.OutputDir, start)+segmentLookahead
}

// lastSegmentOnDisk devuelve el mayor índice de segmento completo (.ts,
// no .tmp) en dir a partir de `from`, o from-1 si aún no hay ninguno.
func lastSegmentOnDisk(dir string, from int) int {
	last := from - 1
	entries, err := os.ReadDir(dir)
	if err != nil {
		return last
	}
	for _, e := range entries {
		var n int
		if _, err := fmt.Sscanf(e.Name(), "segment%05d.ts", &n); err != nil {
			continue
		}
		if strings.HasSuffix(e.Name(), ".ts") && n > last {
			last = n
		}
	}
	return last
}
