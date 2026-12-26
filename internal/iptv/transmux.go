package iptv

// Transmux de canales IPTV que el navegador no puede reproducir tal cual
// (MPEG-TS crudo por HTTP): ffmpeg `-c copy -f hls` lo convierte en HLS
// casi sin CPU. Una sesión por canal compartida entre espectadores, que
// arranca al pedirla y se cierra por inactividad.
//
// Ficheros: este (API y estado), transmux_spawn.go (lanzar y vigilar
// ffmpeg), transmux_reap.go (cierre), transmux_args.go (argumentos).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"hubplay/internal/clock"
)

var (
	// Límite global lleno. El handler responde 503.
	ErrTooManySessions = errors.New("iptv-transmux: max sessions reached")
	// Límite de recodificación lleno (aparte para las métricas).
	ErrTooManyReencodeSessions = errors.New("iptv-transmux: max reencode sessions reached")
	// No hay sesión: 404, y el player recarga el manifest, que la recrea.
	ErrSessionNotFound = errors.New("iptv-transmux: no session")
	// ffmpeg salió antes del primer segmento (upstream caído o códec raro).
	ErrTransmuxFailed = errors.New("iptv-transmux: session failed before ready")
)

// ChannelGate es el cortacircuitos por canal, compartido con el proxy:
// los fallos de cualquiera de los dos caminos enfrían el canal para ambos.
type ChannelGate interface {
	Allow(channelID string) (bool, time.Duration)
	RecordSuccess(channelID string)
	RecordFailure(channelID string)
}

// decodeMode: `direct` es `-c copy`; `reencode` recodifica. Algunos
// canales (HEVC 10 bits, ciertos AC3…) rompen el copy antes del primer
// segmento; esos pasan a reencode en el siguiente intento.
type decodeMode int

const (
	decodeModeDirect decodeMode = iota
	decodeModeReencode
)

func (m decodeMode) String() string {
	if m == decodeModeReencode {
		return "reencode"
	}
	return "direct"
}

// Tras este tiempo un canal en reencode vuelve a probar `direct`, por si
// el proveedor lo ha arreglado.
const decodeModeFallbackTTL = 1 * time.Hour

// TransmuxMetrics cuenta arranques por resultado y modo. Opcional.
type TransmuxMetrics interface {
	IncStarts(outcome string)  // ok, crash, gate_denied, busy, reencode_busy, spawn_error, unsafe_upstream
	IncDecodeMode(mode string) // direct, reencode
	IncReencodePromotions()
}

var segmentNamePattern = regexp.MustCompile(`^seg-\d{5,6}\.ts$`)

// IsValidSegmentName evita que un cliente pida rutas como ../../etc/passwd.
func IsValidSegmentName(name string) bool {
	return segmentNamePattern.MatchString(name)
}

// TransmuxManagerConfig: los campos a cero toman valores por defecto.
type TransmuxManagerConfig struct {
	// Cada sesión vive en <CacheDir>/<canal>/<arranque>/.
	CacheDir   string
	FFmpegPath string // "ffmpeg" por defecto

	MaxSessions int // 10 por defecto
	// Recodificar es lo único que gasta CPU de verdad: límite propio,
	// MaxSessions/2 por defecto.
	MaxReencodeSessions int

	IdleTimeout    time.Duration // 30 s
	ReadyTimeout   time.Duration // espera al primer segmento, 15 s
	ReaperInterval time.Duration // 5 s

	UserAgent string
	// Permite upstreams de la LAN (HDHomeRun, tvheadend). Por defecto se
	// rechazan loopback, privadas y link-local antes de lanzar ffmpeg (SSRF).
	AllowPrivateUpstreams bool
	// TrustedUpstream deja pasar una URL de la LAN sin abrir la opción de
	// arriba: el sintonizador que el admin dio de alta. nil = ninguna.
	TrustedUpstream func(ctx context.Context, channelID, upstreamURL string) bool

	Gate     ChannelGate
	Reporter ChannelHealthReporter
	Metrics  TransmuxMetrics

	// nil = activado. false para equipos justos de CPU que prefieren ver
	// el canal caído a lanzar recodificaciones.
	EnableReencodeFallback *bool
	// Encoder y flags -hwaccel del transcoder de VOD, para usar la misma GPU.
	ReencodeEncoder          string
	ReencodeHWAccelInputArgs []string

	Clock clock.Clock
}

// TransmuxManager gestiona un ffmpeg por canal. Seguro para uso concurrente.
type TransmuxManager struct {
	cfg    TransmuxManagerConfig
	logger *slog.Logger

	mu       sync.Mutex
	sessions map[string]*TransmuxSession // por canal

	// Canales pasados a reencode. Las entradas caducadas se borran al leerlas.
	decodeModeMu sync.Mutex
	decodeMode   map[string]decodeModeEntry

	stop     chan struct{}
	stopOnce sync.Once
	stopped  chan struct{}

	// Avisa de cada cambio de sesiones o modos. Solo lo leen los WaitFor
	// de los tests; el envío no bloquea.
	changes chan struct{}
}

type decodeModeEntry struct {
	mode      decodeMode
	expiresAt time.Time
}

// TransmuxSession es un ffmpeg sirviendo un canal a uno o varios espectadores.
type TransmuxSession struct {
	ChannelID   string
	UpstreamURL string
	WorkDir     string
	StartedAt   time.Time

	cmd    *exec.Cmd
	cancel context.CancelFunc
	done   chan struct{} // ffmpeg ha salido

	ready     chan struct{} // hay primer segmento (o ffmpeg murió)
	readyOnce sync.Once
	// Por qué murió sin segmentos (un UpstreamCause).
	failCause atomic.Int32

	mode decodeMode
	// Un único éxito o fallo por arranque para el cortacircuitos: una
	// sesión que funciona y cae horas después no cuenta dos veces.
	outcomeOnce sync.Once

	// Últimas líneas de stderr: el motivo real de la salida de ffmpeg.
	stderrTail *stderrRing
	// Extremo de lectura propio (no de exec.Cmd) para que Wait no lo
	// cierre antes de leer la última línea.
	stderrPipe *os.File

	lastTouchUnixNano atomic.Int64
	// Ya retirada: Touch no debe revivirla.
	stopped atomic.Bool

	// Players activos (?v= del manifest). Cuando se va el último se libera
	// el hueco al momento en vez de esperar 30 s (PB-28). Los clientes que
	// no mandan ?v= solo se cierran por inactividad.
	viewersMu sync.Mutex
	viewers   map[string]struct{}
}

// NewTransmuxManager rellena los valores por defecto y arranca el reaper.
// Shutdown lo para todo.
func NewTransmuxManager(cfg TransmuxManagerConfig, logger *slog.Logger) *TransmuxManager {
	if cfg.FFmpegPath == "" {
		cfg.FFmpegPath = "ffmpeg"
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = 10
	}
	if cfg.MaxReencodeSessions <= 0 {
		cfg.MaxReencodeSessions = max(cfg.MaxSessions/2, 1)
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 30 * time.Second
	}
	if cfg.ReadyTimeout <= 0 {
		cfg.ReadyTimeout = 15 * time.Second
	}
	if cfg.ReaperInterval <= 0 {
		cfg.ReaperInterval = 5 * time.Second
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join(os.TempDir(), "hubplay-iptv-hls")
	}
	// Absoluta: ffmpeg corre con cmd.Dir = workDir y una ruta relativa se
	// resolvería dentro de él.
	if abs, err := filepath.Abs(cfg.CacheDir); err == nil {
		cfg.CacheDir = abs
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = defaultTransmuxUserAgent
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.New()
	}

	m := &TransmuxManager{
		cfg:        cfg,
		logger:     logger.With("module", "iptv-transmux"),
		sessions:   make(map[string]*TransmuxSession),
		decodeMode: make(map[string]decodeModeEntry),
		stop:       make(chan struct{}),
		stopped:    make(chan struct{}),
		changes:    make(chan struct{}, 32),
	}
	go m.reapLoop()
	return m
}

func (m *TransmuxManager) notifyChange() {
	select {
	case m.changes <- struct{}{}:
	default:
	}
}

func (m *TransmuxManager) now() time.Time {
	return m.cfg.Clock.Now()
}

func (m *TransmuxManager) countStart(outcome string) {
	if m.cfg.Metrics != nil {
		m.cfg.Metrics.IncStarts(outcome)
	}
}

func (m *TransmuxManager) reencodeFallbackEnabled() bool {
	return m.cfg.EnableReencodeFallback == nil || *m.cfg.EnableReencodeFallback
}

func (m *TransmuxManager) pickDecodeMode(channelID string) decodeMode {
	if !m.reencodeFallbackEnabled() {
		return decodeModeDirect
	}
	m.decodeModeMu.Lock()
	defer m.decodeModeMu.Unlock()
	e, ok := m.decodeMode[channelID]
	if !ok {
		return decodeModeDirect
	}
	if m.now().After(e.expiresAt) {
		delete(m.decodeMode, channelID)
		return decodeModeDirect
	}
	return e.mode
}

// promoteToReencode fija el canal en reencode durante decodeModeFallbackTTL.
func (m *TransmuxManager) promoteToReencode(channelID string) {
	if !m.reencodeFallbackEnabled() {
		return
	}
	m.decodeModeMu.Lock()
	prev, had := m.decodeMode[channelID]
	m.decodeMode[channelID] = decodeModeEntry{mode: decodeModeReencode, expiresAt: m.now().Add(decodeModeFallbackTTL)}
	m.decodeModeMu.Unlock()
	m.notifyChange()
	if had && prev.mode == decodeModeReencode {
		return
	}
	m.logger.Info("transmux promoted to reencode", "channel", channelID, "ttl", decodeModeFallbackTTL)
	if m.cfg.Metrics != nil {
		m.cfg.Metrics.IncReencodePromotions()
	}
}

// GetOrStart devuelve la sesión del canal, arrancándola si hace falta, y
// espera a su primer segmento (como mucho ReadyTimeout). Las llamadas
// simultáneas para el mismo canal comparten un único ffmpeg.
//
// Con el canal en enfriamiento devuelve *CircuitOpenError sin lanzar nada:
// sin esto, un upstream caído y un player que reintenta cada segundo
// lanzaban un ffmpeg por segundo.
func (m *TransmuxManager) GetOrStart(ctx context.Context, channelID, upstreamURL string) (*TransmuxSession, error) {
	if channelID == "" {
		return nil, fmt.Errorf("iptv-transmux: empty channel ID")
	}
	if upstreamURL == "" {
		return nil, fmt.Errorf("iptv-transmux: empty upstream URL")
	}
	// Ya en marcha: ni DNS ni cortacircuitos. La lista se pide cada pocos
	// segundos, y un DNS caído un momento cortaba a todos los que la veían.
	if s, err := m.Touch(channelID); err == nil {
		return m.waitReady(ctx, s)
	}
	err := isSafeUpstream(upstreamURL, m.cfg.AllowPrivateUpstreams)
	if errors.Is(err, ErrUnsafeUpstream) && m.cfg.TrustedUpstream != nil && m.cfg.TrustedUpstream(ctx, channelID, upstreamURL) {
		err = nil
	}
	if err != nil {
		m.countStart("unsafe_upstream")
		return nil, err
	}

	m.mu.Lock()
	if s, ok := m.sessions[channelID]; ok && !s.stopped.Load() {
		// Otro lo arrancó mientras se comprobaba la dirección.
		s.lastTouchUnixNano.Store(m.now().UnixNano())
		m.mu.Unlock()
		return m.waitReady(ctx, s)
	}
	if m.cfg.Gate != nil {
		if allowed, retryAfter := m.cfg.Gate.Allow(channelID); !allowed {
			m.mu.Unlock()
			m.countStart("gate_denied")
			return nil, &CircuitOpenError{ChannelID: channelID, RetryAfter: retryAfter}
		}
	}
	if len(m.sessions) >= m.cfg.MaxSessions {
		m.mu.Unlock()
		m.countStart("busy")
		return nil, ErrTooManySessions
	}

	mode := m.pickDecodeMode(channelID)
	if mode == decodeModeReencode && m.countReencodeLocked() >= m.cfg.MaxReencodeSessions {
		// Falta de huecos, no fallo del canal: no cuenta para el
		// cortacircuitos ni para su salud.
		m.mu.Unlock()
		m.countStart("reencode_busy")
		return nil, ErrTooManyReencodeSessions
	}

	s, err := m.startLocked(channelID, upstreamURL, streamHeaders(ctx), mode)
	m.mu.Unlock()
	if err != nil {
		// Fallo nuestro (mkdir, pipe, fork), distinto de "crash" (ffmpeg
		// arrancó y murió). Cuenta para el cortacircuitos igualmente.
		m.countStart("spawn_error")
		m.recordFailure(nil, channelID, err)
		return nil, err
	}
	return m.waitReady(ctx, s)
}

// recordFailure avisa al cortacircuitos y a la salud del canal, una vez
// por sesión. s puede ser nil si no llegó a crearse.
func (m *TransmuxManager) recordFailure(s *TransmuxSession, channelID string, err error) {
	record := func() {
		if m.cfg.Gate != nil {
			m.cfg.Gate.RecordFailure(channelID)
		}
		if m.cfg.Reporter != nil {
			m.report(func(ctx context.Context) { m.cfg.Reporter.RecordProbeFailure(ctx, channelID, err) })
		}
	}
	if s == nil {
		record()
		return
	}
	s.outcomeOnce.Do(record)
}

func (m *TransmuxManager) recordSuccess(s *TransmuxSession) {
	s.outcomeOnce.Do(func() {
		if m.cfg.Gate != nil {
			m.cfg.Gate.RecordSuccess(s.ChannelID)
		}
		if m.cfg.Reporter != nil {
			m.report(func(ctx context.Context) { m.cfg.Reporter.RecordProbeSuccess(ctx, s.ChannelID) })
		}
		m.countStart("ok")
	})
}

// report usa un contexto propio: el de la petición del espectador suele
// estar ya cancelado y la escritura en BD no depende de él.
func (m *TransmuxManager) report(fn func(context.Context)) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	fn(ctx)
}

// Touch mantiene viva la sesión. ErrSessionNotFound si no hay.
func (m *TransmuxManager) Touch(channelID string) (*TransmuxSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[channelID]
	if !ok || s.stopped.Load() {
		return nil, ErrSessionNotFound
	}
	s.lastTouchUnixNano.Store(m.now().UnixNano())
	return s, nil
}

// Stop cierra la sesión del canal, si la hay.
func (m *TransmuxManager) Stop(channelID string) {
	m.mu.Lock()
	s, ok := m.sessions[channelID]
	if ok {
		delete(m.sessions, channelID)
	}
	m.mu.Unlock()
	if ok {
		m.terminate(s)
		m.notifyChange()
	}
}

// JoinViewer apunta un player activo. El manifest se pide cada ~2 s, así
// que tras recrear la sesión los espectadores se vuelven a apuntar solos.
func (m *TransmuxManager) JoinViewer(channelID, viewerID string) {
	if viewerID == "" {
		return
	}
	m.mu.Lock()
	s, ok := m.sessions[channelID]
	m.mu.Unlock()
	if !ok {
		return
	}
	s.viewersMu.Lock()
	if s.viewers == nil {
		s.viewers = make(map[string]struct{})
	}
	s.viewers[viewerID] = struct{}{}
	s.viewersMu.Unlock()
}

// LeaveViewer da de baja al player y, si era el último apuntado, cierra la
// sesión. Un id que no estaba apuntado no hace nada.
func (m *TransmuxManager) LeaveViewer(channelID, viewerID string) {
	if viewerID == "" {
		return
	}
	m.mu.Lock()
	s, ok := m.sessions[channelID]
	if !ok {
		m.mu.Unlock()
		return
	}
	s.viewersMu.Lock()
	_, wasMember := s.viewers[viewerID]
	delete(s.viewers, viewerID)
	last := wasMember && len(s.viewers) == 0
	s.viewersMu.Unlock()
	if !last {
		m.mu.Unlock()
		return
	}
	delete(m.sessions, channelID)
	m.mu.Unlock()
	m.logger.Info("last viewer left; releasing transmux session", "channel", channelID)
	m.terminate(s)
	m.notifyChange()
}

func (m *TransmuxManager) ActiveSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

func (m *TransmuxManager) ActiveReencodeSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.countReencodeLocked()
}

// Reencoding: ¿se está recodificando este canal, en vez de copiarlo?
func (m *TransmuxManager) Reencoding(channelID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[channelID]
	return ok && s.mode == decodeModeReencode
}

func (m *TransmuxManager) MaxReencodeSessions() int {
	return m.cfg.MaxReencodeSessions
}

// Requiere m.mu.
func (m *TransmuxManager) countReencodeLocked() int {
	n := 0
	for _, s := range m.sessions {
		if s.mode == decodeModeReencode {
			n++
		}
	}
	return n
}

// WaitForActiveSessions es solo para tests.
func (m *TransmuxManager) WaitForActiveSessions(want int, timeout time.Duration) bool {
	return m.waitFor(timeout, func() bool { return m.ActiveSessions() == want })
}

// WaitForDecodeMode es solo para tests.
func (m *TransmuxManager) WaitForDecodeMode(channelID string, want decodeMode, timeout time.Duration) bool {
	return m.waitFor(timeout, func() bool { return m.pickDecodeMode(channelID) == want })
}

func (m *TransmuxManager) waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.After(timeout)
	for !cond() {
		select {
		case <-m.changes:
		case <-deadline:
			return cond()
		}
	}
	return true
}

func (s *TransmuxSession) ManifestPath() string {
	return filepath.Join(s.WorkDir, "index.m3u8")
}

// SegmentPath no valida el nombre: antes hay que pasar IsValidSegmentName.
func (s *TransmuxSession) SegmentPath(name string) string {
	return filepath.Join(s.WorkDir, name)
}

func (s *TransmuxSession) Ready() <-chan struct{} { return s.ready }

func (s *TransmuxSession) Done() <-chan struct{} { return s.done }
