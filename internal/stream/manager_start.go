package stream

import (
	"context"
	"fmt"
	"os"
	"slices"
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

	active, userActive := m.countTranscodesLocked(userID)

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

func (m *Manager) countTranscodesLocked(userID string) (active, byUser int) {
	for _, ms := range m.sessions {
		if ms.Decision.CopyVideo {
			continue
		}
		active++
		if ms.watchedBy(userID) {
			byUser++
		}
	}
	return active, byUser
}

// resolveBurnSubtitle localiza el stream de subtítulos en el índice
// pedido y devuelve un BurnSubtitleSpec si es un codec que requiere
// burn-in. Devuelve nil si el índice es < 0 o fuera de rango.
func resolveBurnSubtitle(mediaStreams []*librarymodel.MediaStream, burnSubIndex int, inputPath string) *BurnSubtitleSpec {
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

// decidePlayback elige remux o transcode. DirectPlay no existe aquí: quien
// abre una sesión pide HLS, y servirle el fichero tal cual (antes, una
// redirección a /direct) no lo reproduce ningún cliente de HLS.
func (m *Manager) decidePlayback(ctx context.Context, item *librarymodel.Item, mediaStreams []*librarymodel.MediaStream, req StartSessionRequest, burnSub *BurnSubtitleSpec) PlaybackDecision {
	var decision PlaybackDecision
	if burnSub == nil && m.shouldForceDirectPlay(ctx) {
		decision = DecideForceDirectPlay(item, mediaStreams)
	} else {
		decision = Decide(item, mediaStreams, req.Caps, req.ProfileName, req.AudioStreamIndex)
	}
	decision = RequireHLS(decision, item, mediaStreams, req.Caps, req.ProfileName, req.AudioStreamIndex)

	// Quemar subtítulos obliga a decodificar: transcode completo.
	if burnSub != nil {
		decision.Method = MethodTranscode
		decision.CopyVideo = false
		video, _ := pickStreams(mediaStreams, -1)
		decision.ToneMap = isHDR(video)
	}
	return decision
}

// Variants son las variantes que se anuncian para req. Una calidad elegida va
// sola y convertida, y se ignora si no tiene sentido para esta fuente. En
// automático, si el vídeo se copia todas serían la misma copia: solo una; y
// si se convierte, las que el equipo aguanta.
func (m *Manager) Variants(ctx context.Context, item *librarymodel.Item, mediaStreams []*librarymodel.MediaStream, req StartSessionRequest) []string {
	names := Qualities(mediaStreams)
	burnSub := resolveBurnSubtitle(mediaStreams, req.BurnSubIndex, item.Path)
	forced := m.shouldForceDirectPlay(ctx)
	if slices.Contains(names, req.ProfileName) && !forced {
		return []string{req.ProfileName + convertSuffix}
	}
	if m.decidePlayback(ctx, item, mediaStreams, req, burnSub).CopyVideo {
		return names[:1]
	}
	video, _ := pickStreams(mediaStreams, -1)
	return m.sustainable(names, video, itemPrefix(req.owner(), item.ID))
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

// DefaultAudioOrdinal devuelve el índice por tipo de la pista que suena si
// no se elige otra: la marcada por defecto o la primera, la misma que evalúa
// Decide (pickStreams). -1 si no hay audio.
func DefaultAudioOrdinal(streams []*librarymodel.MediaStream) int {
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

	outputDir, err := m.transcoder.newOutputDir(key)
	if err != nil {
		m.logger.Warn("segmented remux: output dir", "error", err)
		return false
	}
	d := ms.Decision
	audio := ms.AudioStreamIndex
	if audio < 0 {
		// Mapearla a mano mantiene cada segmento coherente con la decisión.
		audio = DefaultAudioOrdinal(mediaStreams)
	}
	bitrate := d.Profile.AudioBitrate
	if bitrate == "" {
		bitrate = m.cfg.DefaultAudioBitrate
	}
	spec := remuxSpec{
		Input:         item.Path,
		VideoCodec:    d.VideoCodec,
		AudioOrdinal:  audio,
		CopyAudio:     d.CopyAudio,
		AudioBitrate:  bitrate,
		AudioChannels: d.AudioChannels,
	}
	if spec.Jump, err = newMKVJumper(item.Path, outputDir, m.logger); err != nil {
		m.logger.Warn("mkv without index: seeks will be slow", "path", item.Path, "error", err)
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
	go m.watchEarlyExit(key, ms, session.process())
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
func (m *Manager) watchEarlyExit(key string, ms *ManagedSession, p *ffmpegProcess) {
	select {
	case <-p.done:
	case <-time.After(earlyExitWindow):
		return
	case <-m.stopClean:
		return
	}
	m.reapDeadStart(key, ms, p)
}

// reapDeadStart desregistra una sesión cuyo ffmpeg murió al arrancar
// sin producir ningún segmento. PB-20 (audit 2026-06-10). Separado de
// watchEarlyExit para poder testearlo de forma determinista.
func (m *Manager) reapDeadStart(key string, ms *ManagedSession, p *ffmpegProcess) {
	// Un salto para el ffmpeg de la sesión y luego pone el nuevo: al entrar
	// en un canal a mitad de película se daba por muerto entre medias y se
	// borraba la carpeta donde iba a escribir el nuevo. Igual si StopSession ya retiró la
	// entrada o la key la ocupa otra sesión nueva.
	m.mu.Lock()
	cur, ok := m.sessions[key]
	m.mu.Unlock()
	if p.killed.Load() || !ok || cur != ms || ms.process() != p {
		return
	}
	// Si produjo al menos un segmento fue contenido corto legítimo
	// (EOF natural): el manifest sintético sigue siendo servible.
	// Los parciales `.ts.tmp` de temp_file no cuentan — a propósito.
	if entries, err := os.ReadDir(ms.OutputDir); err == nil {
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
