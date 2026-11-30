package stream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
)

// MetricsSink es la superficie mínima de observability del Manager.
// Interfaz local para evitar ciclo de paquetes con observability.
type MetricsSink interface {
	TranscodeStarted()
	TranscodeBusy()
	TranscodeFailed()
	SetActiveSessions(n int)
}

// noopSink es la implementación por defecto cuando no hay métricas.
type noopSink struct{}

func (noopSink) TranscodeStarted()       {}
func (noopSink) TranscodeBusy()          {}
func (noopSink) TranscodeFailed()        {}
func (noopSink) SetActiveSessions(n int) {}

// Manager orquesta sesiones de streaming (direct play, remux, transcode).
//
// Manager.sessions usa clave compuesta (sessionKey) y es la única fuente
// de verdad sobre qué sesiones existen — el Transcoder es stateless
// (audit LL 2026-05-14). Stop de una sesión = ms.Stop() (cancela el
// cmd ffmpeg + borra OutputDir vía Session.Stop).
type Manager struct {
	mu         sync.Mutex
	sessions   map[string]*ManagedSession
	transcoder *Transcoder
	items      *db.ItemRepository
	streams    *db.MediaStreamRepository
	cfg        config.StreamingConfig
	logger     *slog.Logger
	stopClean  chan struct{}
	cleanDone  chan struct{}
	metrics    MetricsSink
	bus        *event.Bus // opcional; nil-safe
	clock      clock.Clock
	// startGroup serializa el slow path de StartSession por session key.
	// Colapsa racers paralelos (init burst, double-click, hls.js mount)
	// en una sola ejecución vía singleflight.
	startGroup singleflight.Group
	// hwAccel es el snapshot de detección de acelerador al arranque.
	hwAccel HWAccelResult
	// forceDirectPlayLookup es el hook opcional a runtime settings para
	// `playback.force_direct_play`. Nil-safe.
	forceDirectPlayLookup func(context.Context) bool
	// keyframes indexa los ficheros para el remux por segmentos
	// (remux.go). Nil = desactivado: todo DirectStream va por el ffmpeg
	// continuo con manifest sintético (los tests construyen el Manager
	// sin él).
	keyframes *KeyframeStore
}

// ManagedSession envuelve una sesión de transcoding con tracking de acceso.
type ManagedSession struct {
	*Session
	UserID string
	// InputPath es la ruta absoluta del fichero fuente. Cacheada para
	// que RestartSessionAt no re-consulte el repo de items.
	InputPath string
	// AudioStreamIndex es la pista de audio (0-based, per-type) que
	// ffmpeg debe usar. -1 = auto-pick del fichero.
	AudioStreamIndex int
	// BurnSubtitle es el subtítulo quemado en el video (PGS/DVDSUB/ASS).
	// Nil = sin burn-in.
	BurnSubtitle *BurnSubtitleSpec
	Decision     PlaybackDecision
	LastAccessed time.Time

	// restartMu serializa RestartSessionAt POR sesión. El outer m.mu
	// solo protege el map; el trabajo ffmpeg cancel+spawn es per-sesión
	// (~2s) y no debe bloquear otros callers del Manager.
	restartMu sync.Mutex
	// LastRestartSegment/Time controlan la ventana de coalesce para
	// evitar restarts duplicados del fanout de hls.js.
	LastRestartSegment int
	LastRestartTime    time.Time
	// Rate limiter sliding-window per-sesión para RestartSessionAt.
	// Defensa contra regresiones de frontend que disparen seeks que
	// el usuario no pidió.
	restartWindowStart time.Time
	restartWindowCount int
}

// ErrRestartRateLimited se devuelve cuando una sesión excede el cap
// por minuto. El handler lo mapea a 429.
var ErrRestartRateLimited = errors.New("stream: restart rate limit exceeded")

// ErrSessionNotFound se devuelve cuando el caller referencia una key
// sin sesión viva. El handler lo convierte a 404.
var ErrSessionNotFound = errors.New("stream: session not found")

// Deps agrupa las dependencias de NewManager. Items, Streams, Config
// y Logger son obligatorios; Metrics, EventBus y ForceDirectPlayLookup
// son opcionales.
type Deps struct {
	Items   *db.ItemRepository
	Streams *db.MediaStreamRepository
	Config  config.StreamingConfig
	Logger  *slog.Logger

	Metrics               MetricsSink
	EventBus              *event.Bus
	ForceDirectPlayLookup func(context.Context) bool

	// Clock abstrae time.Now() para los timestamps de sesión
	// (LastAccessed, StartedAt, LastRestartTime, ventana de rate-limit
	// de restart, cutoff del idle cleanup). Nil = clock.New() (real).
	// Cierra olor F15-2 para este servicio.
	Clock clock.Clock
}

// NewManager crea un streaming manager.
func NewManager(deps Deps) *Manager {
	items := deps.Items
	streams := deps.Streams
	cfg := deps.Config
	logger := deps.Logger
	cacheDir := cfg.EffectiveCacheDir()

	// Detección de HW una vez en construcción. Rápida (<50ms) y el
	// resultado se lee en cada sesión de transcode.
	hwAccel := HWAccelNone
	encoder := "libx264"
	hwResult := HWAccelResult{Selected: HWAccelNone, Encoder: "libx264"}
	if cfg.HWAccel.Enabled {
		hwResult = DetectHWAccel(cfg.HWAccel.Preferred, cfg.HWAccel.Device, logger)
		hwAccel = hwResult.Selected
		encoder = hwResult.Encoder
	}

	// Auto-tune después de detección para que la recomendación se
	// ajuste al acelerador real. Usamos GOMAXPROCS (no NumCPU) porque
	// runtimetune.Configure ya lo bajó a la cuota cgroup real cuando el
	// contenedor está CPU-limitado — NumCPU ignora la cuota CFS y
	// sobre-provisionaría sesiones en un host grande con `--cpus`.
	cpuCount := runtime.GOMAXPROCS(0)
	tuned := AutoTuneStreaming(cfg, hwAccel, cpuCount)
	logger.Info("streaming auto-tune applied",
		"hw_accel", hwAccel,
		"cpu_count", cpuCount,
		"max_sessions", tuned.MaxTranscodeSessions,
		"max_sessions_per_user", tuned.MaxTranscodeSessionsPerUser,
		"libx264_preset", tuned.TranscodePreset,
	)
	cfg = tuned

	clk := deps.Clock
	if clk == nil {
		clk = clock.New()
	}

	m := &Manager{
		sessions: make(map[string]*ManagedSession),
		transcoder: NewTranscoder(TranscoderConfig{
			BaseDir:          cacheDir,
			TranscodeTimeout: cfg.TranscodeTimeout,
			HWAccel:          hwAccel,
			HWDevice:         hwResult.Device,
			Encoder:          encoder,
			Libx264Preset:    cfg.TranscodePreset,
			Logger:           logger,
		}),
		items:     items,
		streams:   streams,
		cfg:       cfg,
		logger:    logger.With("module", "stream-manager"),
		stopClean: make(chan struct{}),
		cleanDone: make(chan struct{}),
		metrics:   noopSink{},
		hwAccel:   hwResult,
		clock:     clk,
	}
	// Caché de índices de keyframes, hermana de la de transcode (igual
	// que la de subtítulos): sobrevive a las sesiones.
	keyframeDir := ""
	if cacheDir != "" {
		keyframeDir = filepath.Join(filepath.Dir(cacheDir), "keyframes")
	}
	m.keyframes = NewKeyframeStore(keyframeDir, "", logger)

	if deps.Metrics != nil {
		m.metrics = deps.Metrics
		m.metrics.SetActiveSessions(0)
	}
	m.bus = deps.EventBus
	m.forceDirectPlayLookup = deps.ForceDirectPlayLookup

	go m.cleanupLoop()
	return m
}

// now consulta el reloj inyectado. Wrapper trivial para que las llamadas
// a timestamping (LastAccessed, StartedAt, restart-window, idle cutoff)
// se lean cortas.
func (m *Manager) now() time.Time {
	return m.clock.Now()
}

// SetMetrics conecta un sink de observability. Nil es no-op.
func (m *Manager) SetMetrics(sink MetricsSink) {
	if sink == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.metrics = sink
	m.metrics.SetActiveSessions(len(m.sessions))
}

// SetEventBus conecta un bus de eventos para publicar ciclo de vida
// del transcoder. Nil deshabilita publicación.
func (m *Manager) SetEventBus(bus *event.Bus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bus = bus
}

// publish envía un evento si hay bus conectado.
func (m *Manager) publish(e event.Event) {
	m.mu.Lock()
	bus := m.bus
	m.mu.Unlock()
	if bus != nil {
		bus.Publish(e)
	}
}

// sessionKey construye una clave única para la combinación
// user+item+profile+audio+sub. Los índices forman parte de la clave
// para que un switch mid-playback cree una sesión nueva.
func sessionKey(userID, itemID, profile string, audioStreamIndex, burnSubIndex int) string {
	return userID + ":" + itemID + ":" + profile +
		":" + strconv.Itoa(audioStreamIndex) +
		":" + strconv.Itoa(burnSubIndex)
}

// SessionKey es el constructor canónico exportado de clave de sesión.
func SessionKey(userID, itemID, profile string, audioStreamIndex, burnSubIndex int) string {
	return sessionKey(userID, itemID, profile, audioStreamIndex, burnSubIndex)
}

// SetForceDirectPlayLookup conecta el hook de runtime-settings para
// el toggle admin `playback.force_direct_play`. Nil-safe e idempotente.
func (m *Manager) SetForceDirectPlayLookup(fn func(context.Context) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forceDirectPlayLookup = fn
}

// shouldForceDirectPlay devuelve el valor runtime del toggle admin.
func (m *Manager) shouldForceDirectPlay(ctx context.Context) bool {
	m.mu.Lock()
	fn := m.forceDirectPlayLookup
	m.mu.Unlock()
	if fn == nil {
		return false
	}
	return fn(ctx)
}

// StartSessionRequest agrupa los parámetros de StartSession y
// startSessionSlow. BurnSubIndex < 0 = sin burn-in; >= 0 = burn-in
// del subtítulo en ese per-type index.
type StartSessionRequest struct {
	UserID           string
	ItemID           string
	ProfileName      string
	Caps             *Capabilities
	StartTime        float64
	AudioStreamIndex int
	BurnSubIndex     int
	// RequireHLS: el cliente no puede descargar el fichero tal cual (la
	// federación solo proxya HLS), así que DirectPlay se rebaja a remux.
	// No entra en la key: un mismo usuario/item siempre llega por el
	// mismo camino (los usuarios de peer llevan prefijo propio).
	RequireHLS bool
}

// sessionKey deriva la clave canónica desde los campos identitarios.
func (r StartSessionRequest) sessionKey() string {
	return sessionKey(r.UserID, r.ItemID, r.ProfileName, r.AudioStreamIndex, r.BurnSubIndex)
}

// StartSession crea o devuelve una sesión existente para el item dado.
// Llamadas concurrentes para la misma key colapsan en un solo spawn
// de ffmpeg vía singleflight.
func (m *Manager) StartSession(ctx context.Context, req StartSessionRequest) (*ManagedSession, error) {
	key := req.sessionKey()

	// Fast path: sesión ya activa (>99% de las veces post-init).
	m.mu.Lock()
	if ms, ok := m.sessions[key]; ok {
		ms.LastAccessed = m.now()
		m.mu.Unlock()
		return ms, nil
	}
	m.mu.Unlock()

	v, err, _ := m.startGroup.Do(key, func() (any, error) {
		return m.startSessionSlow(ctx, key, req)
	})
	if err != nil {
		return nil, err
	}
	return v.(*ManagedSession), nil
}

// startSessionSlow ejecuta el fetch + decide + spawn de ffmpeg.
// Envuelto por singleflight para colapsar callers concurrentes.
func (m *Manager) startSessionSlow(ctx context.Context, key string, req StartSessionRequest) (*ManagedSession, error) {
	userID := req.UserID
	itemID := req.ItemID
	profileName := req.ProfileName
	caps := req.Caps
	startTime := req.StartTime
	audioStreamIndex := req.AudioStreamIndex
	burnSubIndex := req.BurnSubIndex

	// Re-check tras admisión singleflight.
	if ms := m.tryGetExistingSession(key); ms != nil {
		return ms, nil
	}

	// Fetch item y streams.
	item, err := m.items.GetByID(ctx, itemID)
	if err != nil {
		m.metrics.TranscodeFailed()
		return nil, fmt.Errorf("get item: %w", err)
	}
	mediaStreams, err := m.streams.ListByItem(ctx, itemID)
	if err != nil {
		m.metrics.TranscodeFailed()
		return nil, fmt.Errorf("get streams: %w", err)
	}

	// Fichero borrado/movido tras el último scan (IsAvailable solo se
	// actualiza al re-escanear): error claro en vez de arrancar un
	// ffmpeg que muere al instante y dejar al cliente en un bucle de
	// SEGMENT_NOT_FOUND. PB-25 (audit 2026-06-10).
	if _, statErr := os.Stat(item.Path); statErr != nil {
		m.metrics.TranscodeFailed()
		return nil, domain.NewNotFound("media file")
	}

	// Índice de audio explícito fuera de rango → 400, no spinner.
	if err := validateAudioStreamIndex(mediaStreams, audioStreamIndex); err != nil {
		return nil, err
	}

	// Resolver burn-in spec desde el índice pedido.
	burnSub := m.resolveBurnSubtitle(mediaStreams, burnSubIndex, item.Path)

	// Decidir método de playback.
	decision := m.decidePlayback(ctx, item, mediaStreams, caps, profileName, audioStreamIndex, burnSub)
	if req.RequireHLS {
		decision = RequireHLS(decision, item, mediaStreams, caps, profileName, audioStreamIndex)
	}

	// DirectPlay no necesita sesión de transcode.
	if decision.Method == MethodDirectPlay {
		return m.buildDirectPlaySession(key, userID, itemID, decision), nil
	}

	// Un switch de calidad/dub de hls.js crea una sesión con key nueva;
	// las hermanas del mismo (user, item) seguían vivas 5 min más (idle
	// reaper) reteniendo slots — con caps de software (global 2 / user 1)
	// dos switches en <5 min agotaban el pool → TranscodeBusy → 503 a
	// mitad de película. Solo una variante suena a la vez: parar las
	// hermanas antes del check de capacidad. PB-10 (audit 2026-06-10).
	m.stopSiblingSessions(userID, itemID, key)

	// Checks de capacidad global y per-user, ya con la decisión en mano
	// para no contar remux como full-transcode.
	if err := m.checkSessionCaps(userID, decision); err != nil {
		return nil, err
	}

	// Remux con índice de keyframes: segmentos exactos e independientes.
	// Sin índice a tiempo, el ffmpeg continuo de siempre (la indexación
	// sigue en segundo plano para la próxima vez).
	if decision.CopyVideo && burnSub == nil {
		if ms := m.trySegmentedRemux(ctx, key, userID, item, mediaStreams, audioStreamIndex, decision); ms != nil {
			return ms, nil
		}
	}

	// Arrancar transcode/remux.
	return m.spawnTranscodeSession(key, userID, itemID, item.Path, audioStreamIndex, burnSub, decision, startTime)
}

// stopSiblingSessions detiene todas las sesiones de (userID, itemID)
// cuya key difiera de keepKey — las variantes de calidad/audio/sub que
// el cliente abandonó al hacer switch. PB-10.
func (m *Manager) stopSiblingSessions(userID, itemID, keepKey string) {
	m.mu.Lock()
	prefix := userID + ":" + itemID + ":"
	var keys []string
	for k := range m.sessions {
		if k != keepKey && strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	m.mu.Unlock()
	for _, k := range keys {
		m.logger.Info("stopping sibling session on variant switch", "old_key", k, "new_key", keepKey)
		m.StopSession(k)
	}
}

// tryGetExistingSession intenta devolver una sesión ya registrada bajo
// m.mu. Devuelve nil si no existe.
func (m *Manager) tryGetExistingSession(key string) *ManagedSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ms, ok := m.sessions[key]; ok {
		ms.LastAccessed = m.now()
		return ms
	}
	return nil
}

// checkSessionCaps verifica los límites global y per-user de sesiones
// concurrentes. Devuelve error TranscodeBusy si se excede alguno.
//
// Los caps protegen CPU/GPU de encode, así que solo cuentan los
// full-transcode (CopyVideo=false): un remux DirectStream (`-c:v copy`)
// cuesta IO, no encoder — ni consume slot ni se bloquea por el cap.
// Antes un remux contaba igual que un 4K HEVC→H264 y el pool de 2
// slots de un host software se agotaba con dos remuxes. PB-10.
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
// keyframes (o llega en remuxIndexWait). nil = usar el remux continuo.
func (m *Manager) trySegmentedRemux(ctx context.Context, key, userID string, item *librarymodel.Item, mediaStreams []*librarymodel.MediaStream, audioStreamIndex int, decision PlaybackDecision) *ManagedSession {
	if m.keyframes == nil || m.transcoder == nil {
		return nil
	}
	idx, ok := m.keyframes.Wait(ctx, item.Path, remuxIndexWait)
	if !ok {
		m.logger.Info("keyframe index not ready; using continuous remux", "item", item.ID)
		return nil
	}
	plan := BuildSegmentPlan(idx, float64(item.DurationTicks)/10_000_000, remuxSegmentTarget)
	if plan == nil {
		return nil
	}

	outputDir := filepath.Join(m.transcoder.baseDir, sessionDirName(key))
	// Restos de una sesión anterior con la misma key pueden ser de un
	// remux continuo (otra rejilla de cortes): nunca mezclarlos.
	_ = os.RemoveAll(outputDir)
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		m.logger.Warn("segmented remux: output dir", "error", err)
		return nil
	}
	bitrate := decision.Profile.AudioBitrate
	if bitrate == "" {
		bitrate = m.cfg.DefaultAudioBitrate
	}
	spec := remuxSpec{
		Input:         item.Path,
		VideoCodec:    decision.VideoCodec,
		AudioOrdinal:  defaultAudioOrdinal(mediaStreams, audioStreamIndex),
		CopyAudio:     decision.CopyAudio,
		AudioBitrate:  bitrate,
		AudioChannels: decision.AudioChannels,
	}
	session := &Session{
		ID:        key,
		ItemID:    item.ID,
		Profile:   decision.Profile,
		OutputDir: outputDir,
		StartedAt: m.now(),
		remux:     newSegmentRemuxer(m.transcoder.ffmpeg, spec, plan, outputDir, m.logger),
		plan:      plan,
	}
	ms := &ManagedSession{
		Session:          session,
		UserID:           userID,
		InputPath:        item.Path,
		AudioStreamIndex: audioStreamIndex,
		Decision:         decision,
		LastAccessed:     m.now(),
	}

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
			"user_id":    userID,
			"item_id":    item.ID,
			"profile":    decision.Profile.Name,
			"method":     string(decision.Method),
		},
	})
	m.logger.Info("segmented remux session started",
		"key", key,
		"segments", plan.Count(),
		"copy_audio", decision.CopyAudio,
	)
	return ms
}

// spawnTranscodeSession arranca el proceso ffmpeg y registra la sesión
// en el map del manager.
func (m *Manager) spawnTranscodeSession(key, userID, itemID, inputPath string, audioStreamIndex int, burnSub *BurnSubtitleSpec, decision PlaybackDecision, startTime float64) (*ManagedSession, error) {
	startSegment := 0
	if startTime > 0 {
		startSegment = int(startTime / 6) // matches -hls_time 6
	}
	session, err := m.transcoder.Start(key, itemID, TranscodeRequest{
		Input:              inputPath,
		Profile:            decision.Profile,
		StartTime:          startTime,
		CopyVideo:          decision.CopyVideo,
		CopyAudio:          decision.CopyAudio,
		ToneMap:            decision.ToneMap,
		StartSegmentNumber: startSegment,
		AudioStreamIndex:   audioStreamIndex,
		AudioChannels:      decision.AudioChannels,
		BurnSub:            burnSub,
	})
	if err != nil {
		m.metrics.TranscodeFailed()
		return nil, fmt.Errorf("start transcode: %w", err)
	}

	ms := &ManagedSession{
		Session:            session,
		UserID:             userID,
		InputPath:          inputPath,
		AudioStreamIndex:   audioStreamIndex,
		BurnSubtitle:       burnSub,
		Decision:           decision,
		LastAccessed:       m.now(),
		LastRestartSegment: startSegment,
		LastRestartTime:    m.now(),
	}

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
			"user_id":    userID,
			"item_id":    itemID,
			"profile":    decision.Profile.Name,
			"method":     string(decision.Method),
		},
	})

	m.logger.Info("session started",
		"key", key,
		"method", decision.Method,
		"profile", decision.Profile.Name,
	)

	// Watchdog de arranque muerto: si ffmpeg sale en los primeros
	// segundos sin producir nada (fichero corrupto, encoder roto), la
	// sesión quedaba registrada como zombie y el cliente solo veía un
	// spinner de 404s + restarts inútiles hasta el idle-reap.
	go m.watchEarlyExit(key, ms, session)

	return ms, nil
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
	if ms.Session != nil && ms.remux != nil {
		return nil
	}

	ms.restartMu.Lock()
	defer ms.restartMu.Unlock()

	// Coalesce: si el restart anterior fue reciente en tiempo Y cercano
	// en segmento, es fanout de hls.js — no reiniciar.
	delta := segmentIndex - ms.LastRestartSegment
	timeSinceRestart := time.Since(ms.LastRestartTime)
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

	// Cancelar ffmpeg actual sin borrar segmentos previos (útil para
	// seeks hacia atrás dentro del rango ya codificado).
	if ms.Session != nil && ms.cancel != nil {
		ms.cancel()
		select {
		case <-ms.done:
		case <-time.After(2 * time.Second):
		}
	}

	startTime := float64(segmentIndex) * segmentDuration
	newSession, err := m.transcoder.RestartAt(key, ms.ItemID, TranscodeRequest{
		Input:              ms.InputPath,
		Profile:            ms.Decision.Profile,
		StartTime:          startTime,
		CopyVideo:          ms.Decision.CopyVideo,
		CopyAudio:          ms.Decision.CopyAudio,
		ToneMap:            ms.Decision.ToneMap,
		StartSegmentNumber: segmentIndex,
		AudioStreamIndex:   ms.AudioStreamIndex,
		AudioChannels:      ms.Decision.AudioChannels,
		BurnSub:            ms.BurnSubtitle,
	})
	if err != nil {
		return fmt.Errorf("restart transcode at segment %d: %w", segmentIndex, err)
	}

	if !m.reattachRestartedSession(key, ms, newSession, segmentIndex) {
		return ErrSessionNotFound
	}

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
	var (
		s     *Session
		start int
	)
	if ok {
		s, start = ms.Session, ms.LastRestartSegment
	}
	m.mu.Unlock()
	if s == nil || s.remux != nil || s.done == nil || segmentIndex < start {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
	}
	return segmentIndex <= lastSegmentOnDisk(s.OutputDir, start)+segmentLookahead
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

// reattachRestartedSession publica la sesión recién spawneada por un
// seek-restart bajo m.mu, verificando que la entrada del map siga
// siendo la misma: StopSession / cleanupIdle / Shutdown no adquieren
// restartMu, así que pueden retirar (o reemplazar) la sesión mientras
// RestartAt spawneaba el ffmpeg nuevo. Sin este re-check, ese proceso
// quedaba fuera del map y nadie lo paraba hasta el timeout de 4h —
// un transcode huérfano comiéndose la CPU. Devuelve false (y mata el
// proceso nuevo) si la sesión ya no está registrada. PB-9
// (audit 2026-06-10).
func (m *Manager) reattachRestartedSession(key string, ms *ManagedSession, newSession *Session, segmentIndex int) bool {
	m.mu.Lock()
	cur, ok := m.sessions[key]
	if !ok || cur != ms {
		m.mu.Unlock()
		newSession.Stop()
		m.logger.Warn("session stopped during seek-restart; killed orphaned ffmpeg",
			"key", key,
			"segment", segmentIndex,
		)
		return false
	}
	ms.Session = newSession
	ms.LastAccessed = m.now()
	ms.LastRestartSegment = segmentIndex
	ms.LastRestartTime = m.now()
	m.mu.Unlock()
	return true
}

// TouchSession actualiza el tiempo de último acceso de una sesión.
func (m *Manager) TouchSession(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ms, ok := m.sessions[key]; ok {
		ms.LastAccessed = m.now()
	}
}

// StopSessionsByItem detiene todas las sesiones de (userID, itemID)
// independientemente de profile o audio index. Devuelve el count de
// sesiones detenidas.
func (m *Manager) StopSessionsByItem(userID, itemID string) int {
	m.mu.Lock()
	prefix := userID + ":" + itemID + ":"
	var keys []string
	for k := range m.sessions {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	m.mu.Unlock()
	for _, k := range keys {
		m.StopSession(k)
	}
	return len(keys)
}

// StopSession detiene una sesión específica.
func (m *Manager) StopSession(key string) {
	m.mu.Lock()
	ms, ok := m.sessions[key]
	if ok {
		delete(m.sessions, key)
	}
	active := len(m.sessions)
	m.mu.Unlock()

	if ok {
		ms.Stop()
		m.metrics.SetActiveSessions(active)
		m.publish(event.Event{
			Type: event.TranscodeCompleted,
			Data: map[string]any{
				"session_id": key,
				"user_id":    ms.UserID,
				"item_id":    ms.ItemID,
			},
		})
		m.logger.Info("session stopped", "key", key)
	}
}

// GetSession devuelve una managed session por key.
func (m *Manager) GetSession(key string) (*ManagedSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[key]
	if ok {
		ms.LastAccessed = m.now()
	}
	return ms, ok
}

// ActiveSessions devuelve el count de sesiones activas de transcode.
func (m *Manager) ActiveSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// SessionSnapshot es la vista read-only de una sesión activa para el
// panel admin "Now Playing".
type SessionSnapshot struct {
	ID           string
	UserID       string
	ItemID       string
	Profile      string
	Method       PlaybackMethod
	StartedAt    time.Time
	LastAccessed time.Time
}

// ListAllSessions devuelve un snapshot de cada sesión activa bajo m.mu.
func (m *Manager) ListAllSessions() []SessionSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SessionSnapshot, 0, len(m.sessions))
	for key, ms := range m.sessions {
		snap := SessionSnapshot{
			ID:           key,
			UserID:       ms.UserID,
			Method:       ms.Decision.Method,
			LastAccessed: ms.LastAccessed,
		}
		if ms.Session != nil {
			snap.ItemID = ms.ItemID
			snap.Profile = ms.Profile.Name
			snap.StartedAt = ms.StartedAt
		}
		out = append(out, snap)
	}
	return out
}

// MaxTranscodeSessions devuelve el cap concurrente efectivo post auto-tune.
func (m *Manager) MaxTranscodeSessions() int {
	return m.cfg.MaxTranscodeSessions
}

// MaxTranscodeSessionsPerUser devuelve el cap per-user efectivo.
func (m *Manager) MaxTranscodeSessionsPerUser() int {
	return m.cfg.MaxTranscodeSessionsPerUser
}

// TranscodePreset devuelve el -preset libx264 efectivo post auto-tune.
func (m *Manager) TranscodePreset() string {
	return m.cfg.TranscodePreset
}

// HWAccelInfo devuelve el snapshot de acelerador detectado al arranque.
func (m *Manager) HWAccelInfo() HWAccelResult {
	return m.hwAccel
}

// HWAccelEnabled reporta si HW acceleration está habilitada en config.
func (m *Manager) HWAccelEnabled() bool {
	return m.cfg.HWAccel.Enabled
}

// CacheDir devuelve el directorio de cache de transcode resuelto.
func (m *Manager) CacheDir() string {
	return m.cfg.EffectiveCacheDir()
}

// Shutdown detiene todas las sesiones y el loop de limpieza.
func (m *Manager) Shutdown() {
	if m.stopClean != nil {
		close(m.stopClean)
	}
	if m.cleanDone != nil {
		<-m.cleanDone
	}

	m.mu.Lock()
	sessions := make([]*ManagedSession, 0, len(m.sessions))
	for _, ms := range m.sessions {
		sessions = append(sessions, ms)
	}
	m.sessions = make(map[string]*ManagedSession)
	m.mu.Unlock()

	for _, ms := range sessions {
		ms.Stop()
	}
	if m.keyframes != nil {
		m.keyframes.Close()
	}
	m.metrics.SetActiveSessions(0)
	m.logger.Info("stream manager shut down", "stopped_sessions", len(sessions))
}

// cleanupLoop elimina periódicamente sesiones idle.
func (m *Manager) cleanupLoop() {
	defer close(m.cleanDone)

	idleTimeout := m.cfg.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = 5 * time.Minute
	}

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopClean:
			return
		case <-ticker.C:
			m.cleanupIdle(idleTimeout)
		}
	}
}

func (m *Manager) cleanupIdle(maxIdle time.Duration) {
	now := m.now()
	var toRemove []string
	var toStop []*ManagedSession

	m.mu.Lock()
	for key, ms := range m.sessions {
		if now.Sub(ms.LastAccessed) > maxIdle {
			toRemove = append(toRemove, key)
			toStop = append(toStop, ms)
			delete(m.sessions, key)
		}
	}
	active := len(m.sessions)
	m.mu.Unlock()

	for i, ms := range toStop {
		ms.Stop()
		m.logger.Info("cleaned up idle session", "key", toRemove[i])
	}

	if len(toStop) > 0 {
		m.metrics.SetActiveSessions(active)
	}
}
