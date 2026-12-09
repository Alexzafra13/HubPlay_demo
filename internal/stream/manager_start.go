package stream

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hubplay/internal/domain"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
)

// checkSessionCaps aplica los límites global y por usuario. Solo cuentan
// los transcodes completos: un remux copia el vídeo y no gasta encoder (PB-10).
func (m *Manager) checkSessionCaps(userID string, decision PlaybackDecision) error {
	if decision.CopyVideo {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	var active, userActive int
	for _, ms := range m.sessions {
		if ms.Decision.CopyVideo {
			continue
		}
		active++
		if ms.UserID == userID {
			userActive++
		}
	}

	if m.cfg.MaxTranscodeSessions > 0 && active >= m.cfg.MaxTranscodeSessions {
		m.metrics.TranscodeBusy()
		return domain.NewTranscodeBusy(active, m.cfg.MaxTranscodeSessions)
	}
	if m.cfg.MaxTranscodeSessionsPerUser > 0 && userActive >= m.cfg.MaxTranscodeSessionsPerUser {
		m.metrics.TranscodeBusy()
		return domain.NewTranscodeBusy(userActive, m.cfg.MaxTranscodeSessionsPerUser)
	}
	return nil
}

// resolveBurnSubtitle localiza el stream de subtítulos en el índice
// pedido y devuelve un BurnSubtitleSpec si es un codec que requiere
// burn-in. Devuelve nil si el índice es < 0 o fuera de rango.
func (m *Manager) resolveBurnSubtitle(mediaStreams []*librarymodel.MediaStream, burnSubIndex int, inputPath string) *BurnSubtitleSpec {
	if burnSubIndex < 0 {
		return nil
	}
	var subOrd int
	for _, s := range mediaStreams {
		if s.StreamType != "subtitle" {
			continue
		}
		if subOrd == burnSubIndex {
			if IsBurnableSubtitleCodec(s.Codec) {
				return &BurnSubtitleSpec{
					Index:     burnSubIndex,
					Codec:     s.Codec,
					InputPath: inputPath,
				}
			}
			break
		}
		subOrd++
	}
	return nil
}

// decidePlayback ejecuta el waterfall DirectPlay → DirectStream → Transcode
// y aplica el override force_direct_play y el upgrade por burn-in.
// audioStreamIndex viaja hasta Decide para que la compatibilidad de
// audio se evalúe contra la pista que va a sonar, no la default (PB-6).
func (m *Manager) decidePlayback(ctx context.Context, item *librarymodel.Item, mediaStreams []*librarymodel.MediaStream, caps *Capabilities, profileName string, audioStreamIndex int, burnSub *BurnSubtitleSpec) PlaybackDecision {
	var decision PlaybackDecision
	if m.shouldForceDirectPlay(ctx) {
		decision = DecideForceDirectPlay(item, mediaStreams)
	} else {
		decision = Decide(item, mediaStreams, caps, profileName, audioStreamIndex)
	}

	// Burn-in necesita decoded frames. Si el waterfall eligió
	// DirectPlay/DirectStream, upgrade a Transcode completo.
	if burnSub != nil {
		if decision.Method == MethodDirectPlay {
			decision = Decide(item, mediaStreams, caps, profileName, audioStreamIndex)
		}
		decision.Method = MethodTranscode
		decision.CopyVideo = false
	}
	return decision
}

// validateAudioStreamIndex rechaza índices de audio fuera de rango
// ANTES de llegar a ffmpeg. `-map 0:a:N` con N inexistente (sin sufijo
// `?` — la selección explícita debe ser fatal, no silenciosa) mata
// ffmpeg nada más arrancar y el cliente solo vería un spinner eterno
// de 404s. Mejor un 400 con mensaje. PB-20 (audit 2026-06-10).
func validateAudioStreamIndex(streams []*librarymodel.MediaStream, idx int) error {
	if idx < 0 {
		return nil
	}
	var n int
	for _, s := range streams {
		if s.StreamType == "audio" {
			n++
		}
	}
	if idx >= n {
		return domain.NewValidation(map[string]string{
			"audio": fmt.Sprintf("audio stream index %d out of range (item has %d audio streams)", idx, n),
		})
	}
	return nil
}

// buildDirectPlaySession construye una ManagedSession sin sesión de
// transcode (DirectPlay no toca ffmpeg).
func (m *Manager) buildDirectPlaySession(key, userID, itemID string, decision PlaybackDecision) *ManagedSession {
	return &ManagedSession{
		Session: &Session{
			ID:        key,
			ItemID:    itemID,
			StartedAt: m.now(),
		},
		UserID:       userID,
		Decision:     decision,
		LastAccessed: m.now(),
	}
}

// remuxIndexWait es lo máximo que el primer play de un fichero sin
// indexar espera al índice de keyframes antes de caer al remux continuo.
// Ficheros pequeños/medianos en SSD se indexan dentro; los enormes en
// disco duro no, y quedan listos para la siguiente reproducción (además
// /stream/{id}/info lo precalienta).
const remuxIndexWait = 3 * time.Second

// remuxSegmentTarget es la duración mínima de cada segmento del remux
// por segmentos (el corte es el primer keyframe a partir de ahí).
const remuxSegmentTarget = 6.0

// WarmKeyframes lanza en segundo plano la indexación de keyframes del
// fichero si aún no está hecha. Lo llama /stream/{id}/info, que los
// clientes piden justo antes de reproducir.
func (m *Manager) WarmKeyframes(path string) {
	if m.keyframes != nil && path != "" {
		m.keyframes.Warm(path)
	}
}

// defaultAudioOrdinal devuelve el índice por tipo de la pista de audio
// que suena: la pedida o, si no, la misma que evalúa Decide (pickStreams:
// la marcada por defecto o la primera). -1 si no hay audio. Mapearla
// explícitamente mantiene cada segmento coherente con la decisión.
func defaultAudioOrdinal(streams []*librarymodel.MediaStream, requested int) int {
	if requested >= 0 {
		return requested
	}
	ord, chosen := 0, -1
	for _, s := range streams {
		if s.StreamType != "audio" {
			continue
		}
		if chosen < 0 || s.IsDefault {
			chosen = ord
		}
		ord++
	}
	return chosen
}

// trySegmentedRemux arranca un remux por segmentos si hay índice de
// keyframes (o llega en remuxIndexWait). false = usar el remux continuo.
func (m *Manager) trySegmentedRemux(ctx context.Context, key string, item *librarymodel.Item, mediaStreams []*librarymodel.MediaStream, ms *ManagedSession) bool {
	if m.keyframes == nil || m.transcoder == nil {
		return false
	}
	idx, ok := m.keyframes.Wait(ctx, item.Path, remuxIndexWait)
	if !ok {
		m.logger.Info("keyframe index not ready; using continuous remux", "item", item.ID)
		return false
	}
	plan := BuildSegmentPlan(idx, float64(item.DurationTicks)/10_000_000, remuxSegmentTarget)
	if plan == nil {
		return false
	}

	outputDir := filepath.Join(m.transcoder.baseDir, sessionDirName(key))
	// Puede haber restos de un remux continuo con otros cortes: no mezclarlos.
	_ = os.RemoveAll(outputDir)
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		m.logger.Warn("segmented remux: output dir", "error", err)
		return false
	}
	d := ms.Decision
	bitrate := d.Profile.AudioBitrate
	if bitrate == "" {
		bitrate = m.cfg.DefaultAudioBitrate
	}
	spec := remuxSpec{
		Input:         item.Path,
		VideoCodec:    d.VideoCodec,
		AudioOrdinal:  defaultAudioOrdinal(mediaStreams, ms.AudioStreamIndex),
		CopyAudio:     d.CopyAudio,
		AudioBitrate:  bitrate,
		AudioChannels: d.AudioChannels,
	}
	ms.Session = &Session{
		ID:        key,
		ItemID:    item.ID,
		Profile:   d.Profile,
		OutputDir: outputDir,
		StartedAt: m.now(),
		remux:     newSegmentRemuxer(m.transcoder.ffmpeg, spec, plan, outputDir, m.logger),
		plan:      plan,
	}
	m.register(key, ms, "segments", plan.Count())
	return true
}

// spawnTranscodeSession arranca el ffmpeg continuo (transcode o remux).
func (m *Manager) spawnTranscodeSession(key, itemID string, startTime float64, ms *ManagedSession) (*ManagedSession, error) {
	startSegment := 0
	if startTime > 0 {
		startSegment = int(startTime / 6) // -hls_time 6
	}
	session, err := m.transcoder.Start(key, itemID, ms.transcodeRequest(startTime, startSegment))
	if err != nil {
		m.metrics.TranscodeFailed()
		return nil, fmt.Errorf("start transcode: %w", err)
	}
	ms.Session = session
	ms.LastRestartSegment = startSegment
	ms.LastRestartTime = m.now()
	m.register(key, ms, "profile", ms.Decision.Profile.Name)

	// Si ffmpeg muere al arrancar sin producir nada, la sesión quedaría
	// registrada y el cliente esperando segmentos que no llegan.
	go m.watchEarlyExit(key, ms, session)
	return ms, nil
}

// register guarda una sesión recién arrancada y lo notifica.
func (m *Manager) register(key string, ms *ManagedSession, logArgs ...any) {
	ms.LastAccessed = m.now()
	m.mu.Lock()
	m.sessions[key] = ms
	active := len(m.sessions)
	m.mu.Unlock()

	m.metrics.TranscodeStarted()
	m.metrics.SetActiveSessions(active)
	m.publish(event.Event{
		Type: event.TranscodeStarted,
		Data: map[string]any{
			"session_id": key,
			"user_id":    ms.UserID,
			"item_id":    ms.ItemID,
			"profile":    ms.Decision.Profile.Name,
			"method":     string(ms.Decision.Method),
		},
	})
	m.logger.Info("session started", append([]any{"key", key, "method", ms.Decision.Method}, logArgs...)...)
}

// transcodeRequest es la petición a ffmpeg para esta sesión desde startTime.
func (ms *ManagedSession) transcodeRequest(startTime float64, startSegment int) TranscodeRequest {
	d := ms.Decision
	return TranscodeRequest{
		Input:              ms.InputPath,
		Profile:            d.Profile,
		StartTime:          startTime,
		CopyVideo:          d.CopyVideo,
		CopyAudio:          d.CopyAudio,
		ToneMap:            d.ToneMap,
		StartSegmentNumber: startSegment,
		AudioStreamIndex:   ms.AudioStreamIndex,
		AudioChannels:      d.AudioChannels,
		BurnSub:            ms.BurnSubtitle,
	}
}

// earlyExitWindow acota cuánto observa watchEarlyExit el proceso recién
// arrancado. Un arranque sano produce su primer segmento en mucho menos.
const earlyExitWindow = 15 * time.Second

// watchEarlyExit espera la muerte temprana del ffmpeg recién spawneado
// y desregistra la sesión si murió sin producir salida. Pasada la
// ventana (o en shutdown) se retira — las muertes tardías las cubren
// el seek-restart del handler y el idle-reap.
func (m *Manager) watchEarlyExit(key string, ms *ManagedSession, s *Session) {
	select {
	case <-s.done:
	case <-time.After(earlyExitWindow):
		return
	case <-m.stopClean:
		return
	}
	m.reapDeadStart(key, ms, s)
}

// reapDeadStart desregistra una sesión cuyo ffmpeg murió al arrancar
// sin producir ningún segmento. PB-20 (audit 2026-06-10). Separado de
// watchEarlyExit para poder testearlo de forma determinista.
func (m *Manager) reapDeadStart(key string, ms *ManagedSession, s *Session) {
	// Un seek-restart reemplaza ms.Session y cancela el proceso viejo
	// (su done se cierra) — eso no es una muerte. Igual si StopSession
	// ya retiró la entrada o la key la ocupa otra sesión nueva.
	m.mu.Lock()
	cur, ok := m.sessions[key]
	same := ok && cur == ms && ms.Session == s
	m.mu.Unlock()
	if !same {
		return
	}
	// Si produjo al menos un segmento fue contenido corto legítimo
	// (EOF natural): el manifest sintético sigue siendo servible.
	// Los parciales `.ts.tmp` de temp_file no cuentan — a propósito.
	if entries, err := os.ReadDir(s.OutputDir); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".ts") {
				return
			}
		}
	}
	m.logger.Warn("ffmpeg died at startup without producing output; deregistering session",
		"key", key,
		"item", ms.ItemID,
	)
	m.metrics.TranscodeFailed()
	m.StopSession(key)
}
