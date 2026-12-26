package stream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/event"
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
	// spawnMu: un arranque de transcode cada vez, para que el límite de
	// sesiones cuente de verdad.
	spawnMu sync.Mutex
	// hwAccel es el snapshot de detección de acelerador al arranque.
	hwAccel HWAccelResult

	// speed es lo que aguanta el equipo (speed.go); nil hasta medirlo.
	speed atomic.Pointer[speedResult]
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
	// Shared: la ven a la vez varios usuarios (un canal de HubPlay TV).
	Shared bool
	// viewers: los inicios de sesión que la están viendo (con Manager.mu) y
	// de quién son. La misma cuenta en dos aparatos comparte la conversión,
	// y al cerrar uno se cortaba el otro.
	viewers map[string]string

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
	// Caché de índices de keyframes: sobrevive a las sesiones (cada una
	// solo borra su propia carpeta).
	m.keyframes = NewKeyframeStore(cfg.CacheSubdir("keyframes"), "", logger)

	m.loadSpeed()

	if deps.Metrics != nil {
		m.metrics = deps.Metrics
		m.metrics.SetActiveSessions(0)
	}
	m.bus = deps.EventBus
	m.forceDirectPlayLookup = deps.ForceDirectPlayLookup

	// Al arrancar no hay sesiones: lo que quede es de antes de un reinicio.
	if n := m.transcoder.PurgeStale(); n > 0 {
		logger.Info("transcodificaciones viejas borradas", "carpetas", n)
	}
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

// SessionKey identifica una sesión. Audio y subtítulo forman parte de la
// clave: cambiarlos a mitad de reproducción crea otra sesión. capsKey
// (Capabilities.Key) también: la misma cuenta en la tele y en un navegador
// compartía la conversión del primero, y el HEVC o el AC3 que la tele pide
// tal cual el navegador no lo reproduce.
func SessionKey(userID, itemID, profile string, audioStreamIndex, burnSubIndex int, capsKey string) string {
	return itemPrefix(userID, itemID) + profile +
		":" + strconv.Itoa(audioStreamIndex) +
		":" + strconv.Itoa(burnSubIndex) +
		":" + capsKey
}

// SharedOwner hace de usuario en la clave de una sesión compartida.
const SharedOwner = "shared"

func itemPrefix(userID, itemID string) string {
	return userID + ":" + itemID + ":"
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
	// Viewer: el inicio de sesión (aparato) que la pide.
	Viewer string
	// Shared: la misma conversión para todos los que la pidan igual, sea
	// quien sea. Quien llama comprueba antes que puede ver el item.
	Shared bool
}

func (r StartSessionRequest) owner() string {
	if r.Shared {
		return SharedOwner
	}
	return r.UserID
}

// SessionKey es la clave de la sesión que abre esta petición.
func (r StartSessionRequest) SessionKey() string {
	return SessionKey(r.owner(), r.ItemID, r.ProfileName, r.AudioStreamIndex, r.BurnSubIndex, r.Caps.Key())
}

// StartSession crea o devuelve una sesión existente para el item dado.
// Llamadas concurrentes para la misma key colapsan en un solo spawn
// de ffmpeg vía singleflight.
func (m *Manager) StartSession(ctx context.Context, req StartSessionRequest) (*ManagedSession, error) {
	key := req.SessionKey()

	if ms := m.existingSession(key); ms != nil {
		m.addViewer(ms, req)
		return ms, nil
	}

	// Sin la cancelación del primero que llega: si se iba (hls.js repite la
	// petición), los que esperaban su resultado fallaban con él.
	startCtx := context.WithoutCancel(ctx)
	v, err, _ := m.startGroup.Do(key, func() (any, error) {
		return m.startSessionSlow(startCtx, key, req)
	})
	if err != nil {
		return nil, err
	}
	ms := v.(*ManagedSession)
	m.addViewer(ms, req)
	return ms, nil
}

func (m *Manager) addViewer(ms *ManagedSession, req StartSessionRequest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ms.viewers == nil {
		ms.viewers = map[string]string{}
	}
	ms.viewers[viewerKey(req.UserID, req.Viewer)] = req.UserID
}

// startSessionSlow busca el item, decide cómo servirlo y arranca ffmpeg.
func (m *Manager) startSessionSlow(ctx context.Context, key string, req StartSessionRequest) (*ManagedSession, error) {
	// Otro llamador pudo crearla mientras esperábamos al singleflight.
	if ms := m.existingSession(key); ms != nil {
		return ms, nil
	}

	item, err := m.items.GetByID(ctx, req.ItemID)
	if err != nil {
		m.metrics.TranscodeFailed()
		return nil, fmt.Errorf("get item: %w", err)
	}
	mediaStreams, err := m.streams.ListByItem(ctx, req.ItemID)
	if err != nil {
		m.metrics.TranscodeFailed()
		return nil, fmt.Errorf("get streams: %w", err)
	}

	// Fichero movido o borrado desde el último escaneo: mejor un 404 que un
	// ffmpeg que muere al instante y un cliente en bucle (PB-25).
	if _, statErr := os.Stat(item.Path); statErr != nil {
		m.metrics.TranscodeFailed()
		return nil, domain.NewNotFound("media file")
	}

	if err := validateAudioStreamIndex(mediaStreams, req.AudioStreamIndex); err != nil {
		return nil, err
	}
	burnSub := resolveBurnSubtitle(mediaStreams, req.BurnSubIndex, item.Path)

	decision := m.decidePlayback(ctx, item, mediaStreams, req, burnSub)

	// Al cambiar de calidad o de pista las variantes anteriores seguían vivas
	// 5 min ocupando huecos, y dos cambios agotaban el límite (PB-10).
	m.leaveItem(req.owner(), req.ItemID, key, viewerKey(req.UserID, req.Viewer))

	// Comprobar el límite y registrar van juntos: dos arranques a la vez
	// veían los dos el mismo hueco libre.
	if !decision.CopyVideo {
		m.spawnMu.Lock()
		defer m.spawnMu.Unlock()
	}
	if err := m.checkSessionCaps(req.UserID, decision); err != nil {
		return nil, err
	}

	ms := &ManagedSession{
		UserID:           req.UserID,
		Shared:           req.Shared,
		InputPath:        item.Path,
		AudioStreamIndex: req.AudioStreamIndex,
		BurnSubtitle:     burnSub,
		Decision:         decision,
	}
	// Con índice de keyframes, remux por segmentos exactos; si no llega a
	// tiempo, el ffmpeg continuo (el índice se sigue haciendo para la próxima).
	if decision.CopyVideo && burnSub == nil && m.trySegmentedRemux(ctx, key, item, mediaStreams, ms) {
		return ms, nil
	}
	return m.spawnTranscodeSession(key, req.ItemID, req.StartTime, ms)
}

// viewerKey: un inicio de sesión de un usuario.
func viewerKey(userID, viewer string) string { return userID + ":" + viewer }

// leaveItem: viewer deja las sesiones de owner para un item, salvo
// `except`, y se paran las que ya no ve nadie. Devuelve cuántas.
func (m *Manager) leaveItem(owner, itemID, except, viewer string) int {
	prefix := itemPrefix(owner, itemID)
	left := map[string]*ManagedSession{}
	m.mu.Lock()
	for k, ms := range m.sessions {
		if k == except || !strings.HasPrefix(k, prefix) {
			continue
		}
		delete(ms.viewers, viewer)
		if len(ms.viewers) == 0 {
			left[k] = ms
			delete(m.sessions, k)
		}
	}
	active := len(m.sessions)
	m.mu.Unlock()

	for k, ms := range left {
		m.finish(k, ms, "session stopped")
	}
	if len(left) > 0 {
		m.metrics.SetActiveSessions(active)
	}
	return len(left)
}

func (m *Manager) existingSession(key string) *ManagedSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ms, ok := m.sessions[key]; ok {
		ms.LastAccessed = m.now()
		return ms
	}
	return nil
}
