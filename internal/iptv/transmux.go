package iptv

// Gestor de sesiones de transmux HLS para streams IPTV que el browser
// no consume directamente (MPEG-TS raw sobre HTTP).
//
// El proxy (proxy.go) maneja HLS upstream y raw bytes. Raw MPEG-TS no
// funciona en <video> — este fichero añade la ruta MPEG-TS → ffmpeg
// `-c copy -f hls` → superficie HLS. CPU casi cero (sin re-encode).
//
// Decisiones de diseño clave:
//   - Una sesión por canal, compartida entre viewers (1 ffmpeg, 1 upstream).
//   - Spawn lazy, reap por idle timeout.
//   - Concurrencia acotada por maxSessions.
//   - Ready signal (chan cerrado cuando aparece el primer segmento).
//   - Aislamiento de fallos: crash de ffmpeg marca la sesión failed y la
//     elimina; el circuit breaker de proxy.go toma el control.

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
	"hubplay/internal/procutil"
)

// ErrTooManySessions se devuelve cuando el manager está al límite.
// El handler lo convierte en 503 para que el cliente reintente.
var ErrTooManySessions = errors.New("iptv-transmux: max sessions reached")

// ErrTooManyReencodeSessions se devuelve cuando el cap de re-encode
// está lleno pero el global aún tiene hueco. Distinto de
// ErrTooManySessions para métricas separadas ("reencode_busy").
var ErrTooManyReencodeSessions = errors.New("iptv-transmux: max reencode sessions reached")

// ErrSessionNotFound is returned by Touch / SegmentPath when no live
// session exists for the channel. The handler returns 404 so the
// player can recover with a manifest reload (which will re-spawn).
var ErrSessionNotFound = errors.New("iptv-transmux: no session")

// ErrTransmuxFailed is returned when ffmpeg exits before producing
// any segment. Usually means the upstream is dead or the codec is
// not transmux-compatible (would need re-encode).
var ErrTransmuxFailed = errors.New("iptv-transmux: session failed before ready")

// ChannelGate is the per-channel circuit-breaker contract shared by
// the stream proxy and the transmux session manager. Both planes
// punch the same gate so a series of failures on either path triggers
// the cooldown for all subsequent attempts on either path.
//
// Implementations must be goroutine-safe and cheap to call; Allow is
// invoked on every viewer attempt and Record* on every outcome. The
// concrete implementation lives in circuit_breaker.go (channelBreaker);
// the interface is exposed here so transmux can take it without
// importing the proxy struct.
type ChannelGate interface {
	Allow(channelID string) (bool, time.Duration)
	RecordSuccess(channelID string)
	RecordFailure(channelID string)
}

// decodeMode describes how ffmpeg should turn the upstream MPEG-TS into
// the HLS sliding window we serve. Most sane Xtream feeds work with
// `direct` (`-c copy`), which is near-zero CPU. A subset (HEVC main10,
// AC3 audio in some PMTs, codecs that don't survive the
// `h264_mp4toannexb` bitstream filter) crash ffmpeg with cryptic
// "Invalid data" / "codec not currently supported" errors before the
// first segment, even when the upstream is reachable. For those
// channels we transparently fall back to `reencode` on the next
// attempt, swallowing the CPU hit so the user sees video instead of
// a 502.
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

// decodeModeFallbackTTL is how long a channel stays pinned in
// `reencode` mode after an auto-promotion. After the window the
// manager retries `direct` so a recovered upstream (codec change,
// provider fix, …) reverts to the cheap path automatically.
const decodeModeFallbackTTL = 1 * time.Hour

// TransmuxMetrics is the optional metrics sink that lets the
// observability package count starts by outcome and decode mode
// without pulling Prometheus into this package. Nil-tolerant at all
// call sites.
type TransmuxMetrics interface {
	IncStarts(outcome string)        // ok, crash, gate_denied, busy
	IncDecodeMode(mode string)       // direct, reencode
	IncReencodePromotions()          // sticky flips after a copy-mode crash
}

// segmentNamePattern matches the segment names ffmpeg writes with the
// `seg-%05d.ts` filename template we pass it. Used to validate
// incoming segment requests so a malicious client cannot ask for
// `../../etc/passwd`.
var segmentNamePattern = regexp.MustCompile(`^seg-\d{5,6}\.ts$`)

// IsValidSegmentName reports whether a segment name matches the
// filename template ffmpeg writes. Exposed so the HTTP handler can
// reject path-traversal attempts before touching the filesystem.
func IsValidSegmentName(name string) bool {
	return segmentNamePattern.MatchString(name)
}

// TransmuxManagerConfig captures the knobs that affect runtime
// behaviour. Defaults are filled in by NewTransmuxManager so callers
// can pass a zero value and get sensible production defaults.
type TransmuxManagerConfig struct {
	// CacheDir is the parent directory under which per-channel work
	// directories are created. Will be created with 0755 if missing.
	// Each session lives in `<CacheDir>/<channel-id>/` and is removed
	// on session stop.
	CacheDir string

	// FFmpegPath is the absolute path to the ffmpeg binary. Defaults
	// to "ffmpeg" (resolved from $PATH) which matches the existing
	// VOD transcoder convention.
	FFmpegPath string

	// MaxSessions caps the number of simultaneous transmux sessions.
	// 0 = unlimited (do not use in production). Default 10.
	MaxSessions int

	// IdleTimeout is how long a session stays alive after the last
	// segment request. Default 30 s. Lower trades faster cleanup for
	// more spawn churn on channel-zap; higher wastes CPU/bandwidth on
	// channels nobody is watching.
	IdleTimeout time.Duration

	// ReadyTimeout is how long GetOrStart will wait for ffmpeg to
	// produce its first segment before declaring the session failed.
	// Default 15 s. Bigger than typical first-segment latency for
	// well-behaved upstream (~3-5 s) but bounded so a dead provider
	// doesn't hang the player UI forever.
	ReadyTimeout time.Duration

	// ReaperInterval controls how often the idle reaper sweeps. Must
	// be much smaller than IdleTimeout. Default 5 s.
	ReaperInterval time.Duration

	// UserAgent enviado al upstream por el demuxer HTTP de ffmpeg.
	// Vacío usa defaultTransmuxUserAgent.
	UserAgent string

	// AllowPrivateUpstreams relaja el guard SSRF (mismo knob que el
	// proxy). Default false: GetOrStart rechaza upstreams que resuelvan
	// a loopback / link-local / RFC1918 / multicast ANTES de lanzar
	// ffmpeg contra ellos. true permite tuners de LAN (HDHomeRun,
	// tvheadend) y loopback.
	AllowPrivateUpstreams bool

	// Gate es el circuit breaker per-channel opcional. Si Allow
	// devuelve false, GetOrStart rechaza con CircuitOpenError.
	Gate ChannelGate

	// Reporter es el sink de salud de canal opcional. Registra
	// success/failure del transmux para el panel admin.
	Reporter ChannelHealthReporter

	// Metrics es el sink Prometheus opcional. Cuenta spawn outcomes
	// y decode-mode picks. Nil-safe.
	Metrics TransmuxMetrics

	// EnableReencodeFallback toggles the auto-promotion to reencode
	// on a copy-mode crash. Default true; settable to false for
	// deployments running on a CPU-starved box where the user prefers
	// to see "channel offline" rather than risk a dozen 720p re-encode
	// pipelines suddenly running. Off-by-default would surprise users
	// who came in expecting Plex/Jellyfin parity.
	EnableReencodeFallback *bool

	// MaxReencodeSessions caps how many sessions can run in
	// `reencode` mode at once, on top of the global MaxSessions
	// total. Reencode is the only path that costs real CPU (or GPU
	// queue time on hwaccel hosts), so capping it separately lets
	// operators bound the worst case without throttling the
	// always-cheap `direct` path. Default = MaxSessions/2 — generous
	// enough that a normal household doesn't notice, tight enough to
	// keep a runaway codec-crash storm from consuming every encoder
	// slot.
	MaxReencodeSessions int

	// ReencodeEncoder is the ffmpeg video encoder name used by the
	// re-encode fallback ("libx264", "h264_nvenc", "h264_vaapi",
	// "h264_qsv", "h264_videotoolbox"). Empty defaults to libx264.
	// main.go normally fills this from stream.Manager.HWAccelInfo()
	// so the IPTV transmux uses the same hardware encoder the VOD
	// transcoder picked.
	ReencodeEncoder string

	// ReencodeHWAccelInputArgs are the `-hwaccel ...` ffmpeg flags
	// that go before `-i` so the decoder runs on the same accelerator
	// as the encoder. Generated by stream.HWAccelInputArgs at boot;
	// nil means software decode.
	ReencodeHWAccelInputArgs []string

	// Clock abstrae time.Now() para que los tests puedan controlar el
	// TTL del decodeMode fallback y el idle reaper sin depender del
	// reloj real. Nil = clock.New() (real). Cierra olor F15-2 para
	// este servicio.
	Clock clock.Clock
}

// TransmuxManager owns and orchestrates per-channel ffmpeg sessions.
// Methods are goroutine-safe.
type TransmuxManager struct {
	cfg    TransmuxManagerConfig
	logger *slog.Logger

	mu       sync.Mutex
	sessions map[string]*TransmuxSession // keyed by channel ID

	// decodeMode caches per-channel auto-promotion to reencode after
	// a copy-mode failure. Read on every spawn, written on every
	// failure-before-ready. Bounded only by the number of channels
	// the operator has played × TTL — small enough that we never
	// bother evicting (entries naturally roll off as TTL expires
	// during the next attempt).
	decodeModeMu sync.Mutex
	decodeMode   map[string]decodeModeEntry

	stop     chan struct{}
	stopOnce sync.Once
	stopped  chan struct{}

	// changes señaliza cada cambio de estado observable (sesión
	// añadida/eliminada, decodeMode promovido). Buffer 32 + envío
	// non-blocking: producción nunca lee, así que los tokens se solapan
	// sin afectar al hot path. Sólo lo consumen los WaitForXxx helpers
	// de tests.
	changes chan struct{}
}

type decodeModeEntry struct {
	mode      decodeMode
	expiresAt time.Time
}

// TransmuxSession is one active ffmpeg process serving one channel
// to (potentially) many viewers. Read-only fields are exposed; the
// rest is internal to TransmuxManager.
type TransmuxSession struct {
	ChannelID   string
	UpstreamURL string
	WorkDir     string
	StartedAt   time.Time

	cmd    *exec.Cmd
	cancel context.CancelFunc
	done   chan struct{} // closed when cmd exits

	ready     chan struct{} // closed when first segment file is observable
	readyOnce sync.Once

	// mode is the decodeMode this session was spawned in (`direct` for
	// `-c copy`, `reencode` for `-c:v libx264 -c:a aac`). Captured at
	// spawn so the post-exit logic knows whether a crash means
	// "promote to reencode" or "we already tried reencode, give up".
	mode decodeMode

	// outcomeOnce ensures the breaker / reporter see exactly one
	// success XOR failure per spawn attempt. Without it, a session
	// that produces a segment then crashes minutes later would record
	// success then failure, double-counting.
	outcomeOnce sync.Once

	// stderrTail is the bounded ring of recent ffmpeg stderr lines.
	// Drained on exit so the operator log includes the actual reason
	// ffmpeg died ("Connection refused", "401 Unauthorized", …) and
	// not just "exit status 8".
	stderrTail *stderrRing

	// stderrPipe is the parent's read end of the stderr pipe. Owned by
	// the session (not by exec.Cmd) so Wait() can't close it under the
	// consumer's feet; processWatcher closes it once the tail is drained.
	stderrPipe *os.File

	// lastTouchUnixNano is read by the reaper without holding the
	// manager lock. Stored as int64 so atomic reads/writes are cheap
	// on the hot path (every segment request bumps it).
	lastTouchUnixNano atomic.Int64

	// stopped is set when the session has been removed from the
	// manager and cleanup is in flight. Touch checks it to avoid
	// resurrecting a terminated session via races.
	stopped atomic.Bool

	// viewers son los players ACTIVOS registrados (id efímero por
	// montaje del player, viaja como `?v=` en el manifest). Permite
	// liberar la sesión inmediatamente cuando el último viewer zapea
	// a otro canal en vez de esperar al idle reap de 30s — sin esto,
	// visitar >MaxSessions canales TS en <30s agotaba los slots y el
	// canal 11 recibía TRANSMUX_BUSY (PB-28, audit 2026-06-10).
	// Clientes sin `?v=` (terceros) no registran nada y conservan el
	// comportamiento histórico de solo-idle-reap.
	viewersMu sync.Mutex
	viewers   map[string]struct{}
}

// NewTransmuxManager constructs a manager with defaults filled in for
// any zero-valued field. The reaper goroutine starts immediately.
// Call Shutdown to terminate it and stop all active sessions.
func NewTransmuxManager(cfg TransmuxManagerConfig, logger *slog.Logger) *TransmuxManager {
	if cfg.FFmpegPath == "" {
		cfg.FFmpegPath = "ffmpeg"
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = 10
	}
	if cfg.MaxReencodeSessions <= 0 {
		// Half the global cap by default. Tight enough that a
		// codec-crash storm can't fill every encoder slot, generous
		// enough that a household with one bad-codec channel doesn't
		// notice. Operators can pin to a small number on shared CPU
		// hosts.
		cfg.MaxReencodeSessions = cfg.MaxSessions / 2
		if cfg.MaxReencodeSessions < 1 {
			cfg.MaxReencodeSessions = 1
		}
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
		// Pick a sensible default rather than failing at construction.
		// Production callers should always pass a real CacheDir; tests
		// can rely on this fallback.
		cfg.CacheDir = filepath.Join(os.TempDir(), "hubplay-iptv-hls")
	}
	// Absoluto: ffmpeg arranca con cmd.Dir = workDir y recibe la ruta
	// completa de playlist/segmentos; con un cache_dir relativo (./cache)
	// esa ruta se resolvía dentro del propio workDir y el header nunca se
	// escribía (mismo fallo que el transcoder VOD en instalaciones nativas).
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

// notifyChange envía un token al canal de cambios; non-blocking, los
// tokens se solapan si nadie está leyendo. Pinchado en cada mutación
// de m.sessions y m.decodeMode.
func (m *TransmuxManager) notifyChange() {
	select {
	case m.changes <- struct{}{}:
	default:
	}
}

// now consulta el reloj inyectado. Wrapper trivial para que las llamadas
// se lean cortas en el resto del fichero.
func (m *TransmuxManager) now() time.Time {
	return m.cfg.Clock.Now()
}

// reencodeFallbackEnabled returns whether the manager should auto-promote
// to reencode after a copy-mode crash. Defaults to true so the feature
// works out of the box; callers that want to opt out set
// EnableReencodeFallback to a *bool pointing at false.
func (m *TransmuxManager) reencodeFallbackEnabled() bool {
	if m.cfg.EnableReencodeFallback == nil {
		return true
	}
	return *m.cfg.EnableReencodeFallback
}

// pickDecodeMode returns the cached fallback for a channel, defaulting
// to direct. Expired entries are silently evicted on read so the map
// stays small without a sweeper goroutine.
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

// promoteToReencode pins a channel in reencode mode for
// decodeModeFallbackTTL. Idempotent: re-promotions reset the TTL but
// don't double-count, and reencode → reencode logs nothing new.
func (m *TransmuxManager) promoteToReencode(channelID string) {
	if !m.reencodeFallbackEnabled() {
		return
	}
	m.decodeModeMu.Lock()
	prev, hadEntry := m.decodeMode[channelID]
	m.decodeMode[channelID] = decodeModeEntry{
		mode:      decodeModeReencode,
		expiresAt: m.now().Add(decodeModeFallbackTTL),
	}
	wasReencode := hadEntry && prev.mode == decodeModeReencode
	m.decodeModeMu.Unlock()
	m.notifyChange()
	if wasReencode {
		return
	}
	m.logger.Info("transmux promoted to reencode",
		"channel", channelID,
		"ttl", decodeModeFallbackTTL)
	if m.cfg.Metrics != nil {
		m.cfg.Metrics.IncReencodePromotions()
	}
}

// GetOrStart returns the live session for channelID, spawning a new
// one if none exists. Blocks until the session has produced its first
// segment (bounded by ReadyTimeout). Calling this concurrently with
// the same channel ID coalesces into a single spawn — the second
// caller waits on the same Ready signal.
//
// If a circuit-breaker gate is configured and the channel is in
// cooldown, returns a *CircuitOpenError without spawning. This is the
// load-bearing protection against the fork-bomb scenario where a dead
// upstream causes the player to retry the manifest every second and
// every retry spawned a fresh ffmpeg process that died in 200 ms.
func (m *TransmuxManager) GetOrStart(ctx context.Context, channelID, upstreamURL string) (*TransmuxSession, error) {
	if channelID == "" {
		return nil, fmt.Errorf("iptv-transmux: empty channel ID")
	}
	if upstreamURL == "" {
		return nil, fmt.Errorf("iptv-transmux: empty upstream URL")
	}
	// Guard SSRF: validamos el upstream ANTES de lanzar ffmpeg contra él.
	// Sin esto un M3U malicioso podía hacer que ffmpeg alcanzara servicios
	// internos (loopback/RFC1918/metadata cloud). El proxy passthrough ya
	// lo hacía; el transmux era el hueco. Mismo knob de relax para LAN.
	if err := isSafeUpstream(upstreamURL, m.cfg.AllowPrivateUpstreams); err != nil {
		if m.cfg.Metrics != nil {
			m.cfg.Metrics.IncStarts("unsafe_upstream")
		}
		return nil, err
	}

	m.mu.Lock()
	if s, ok := m.sessions[channelID]; ok && !s.stopped.Load() {
		// Existing session: bump touch + wait on its ready channel.
		// Skip the gate — an already-running session means we already
		// proved the upstream is reachable; no point fast-failing live
		// viewers because of stale failure history.
		s.lastTouchUnixNano.Store(m.now().UnixNano())
		m.mu.Unlock()
		return m.waitReady(ctx, s)
	}
	if m.cfg.Gate != nil {
		if allowed, retryAfter := m.cfg.Gate.Allow(channelID); !allowed {
			m.mu.Unlock()
			if m.cfg.Metrics != nil {
				m.cfg.Metrics.IncStarts("gate_denied")
			}
			return nil, &CircuitOpenError{ChannelID: channelID, RetryAfter: retryAfter}
		}
	}
	if len(m.sessions) >= m.cfg.MaxSessions {
		m.mu.Unlock()
		if m.cfg.Metrics != nil {
			m.cfg.Metrics.IncStarts("busy")
		}
		return nil, ErrTooManySessions
	}

	s, err := m.startLocked(channelID, upstreamURL)
	m.mu.Unlock()
	if err != nil {
		// Failure to even spawn ffmpeg counts against the breaker so
		// repeated config / fs / fork errors trip the cooldown.
		// Distinct metric outcome from `crash` (which is a process
		// that DID start and exited before first segment): spawn_error
		// flags problems on our side (mkdir, fork, pipe) vs upstream
		// problems flagged by `crash`. Reencode-cap denials are
		// already counted as `reencode_busy` from inside startLocked
		// before we get here, so don't double-count those.
		if m.cfg.Metrics != nil && !errors.Is(err, ErrTooManyReencodeSessions) {
			m.cfg.Metrics.IncStarts("spawn_error")
		}
		m.recordFailure(s, channelID, err)
		return nil, err
	}
	return m.waitReady(ctx, s)
}

// recordFailure routes a single failure outcome to the gate + reporter
// at most once per session. Safe to call with a nil session (covers
// the path where startLocked failed before producing one).
func (m *TransmuxManager) recordFailure(s *TransmuxSession, channelID string, err error) {
	once := func() {
		if m.cfg.Gate != nil {
			m.cfg.Gate.RecordFailure(channelID)
		}
		if m.cfg.Reporter != nil {
			// Use a fresh, bounded context: the original request ctx is
			// usually cancelled by the time we get here, and the
			// reporter's UPDATE shouldn't be tied to a viewer's session.
			rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			m.cfg.Reporter.RecordProbeFailure(rctx, channelID, err)
		}
	}
	if s == nil {
		once()
		return
	}
	s.outcomeOnce.Do(once)
}

// recordSuccess routes a single success outcome to the gate + reporter.
// Idempotent on the session via outcomeOnce so repeat ready signals
// (during long-lived sessions) don't double-tick.
func (m *TransmuxManager) recordSuccess(s *TransmuxSession, channelID string) {
	if s == nil {
		return
	}
	s.outcomeOnce.Do(func() {
		if m.cfg.Gate != nil {
			m.cfg.Gate.RecordSuccess(channelID)
		}
		if m.cfg.Reporter != nil {
			rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			m.cfg.Reporter.RecordProbeSuccess(rctx, channelID)
		}
		if m.cfg.Metrics != nil {
			m.cfg.Metrics.IncStarts("ok")
		}
	})
}

// startLocked must be called with m.mu held. It spawns ffmpeg, wires
// up the goroutines that watch for first-segment + process exit, and
// stores the session in the map.
func (m *TransmuxManager) startLocked(channelID, upstreamURL string) (*TransmuxSession, error) {
	// Per-spawn versioned workdir. Each session lives in its own
	// timestamped subdirectory so a concurrent evict (RemoveAll on
	// the previous spawn's dir) can never race a new spawn's MkdirAll
	// for the same channel. Without this, a quick channel-zap could
	// see ffmpeg writing to a directory that gets blown away mid-
	// flight. cleanup deletes the spawn-specific subdir only; the
	// parent <channelID>/ dir is best-effort cleaned when empty.
	startedAt := m.now()
	workDir := filepath.Join(m.cfg.CacheDir, channelID, fmt.Sprintf("%d", startedAt.UnixNano()))
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		m.logger.Warn("transmux spawn failed: mkdir work dir",
			"channel", channelID,
			"work_dir", workDir,
			"error", err,
		)
		return nil, fmt.Errorf("iptv-transmux: mkdir work dir: %w", err)
	}

	mode := m.pickDecodeMode(channelID)
	// Reencode-specific cap. Counted on top of the global MaxSessions
	// check at the top of GetOrStart, because reencode is the only
	// path that costs real CPU/GPU. Without this, a single codec-
	// crash storm (one bad provider, multiple channels promoted to
	// reencode) could fill every encoder slot and starve the host.
	if mode == decodeModeReencode {
		if active := m.countReencodeLocked(); active >= m.cfg.MaxReencodeSessions {
			if m.cfg.Metrics != nil {
				m.cfg.Metrics.IncStarts("reencode_busy")
			}
			return nil, ErrTooManyReencodeSessions
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	args := buildTransmuxFFmpegArgsForMode(
		upstreamURL,
		workDir,
		m.cfg.UserAgent,
		m.cfg.ReencodeEncoder,
		m.cfg.ReencodeHWAccelInputArgs,
		mode,
	)
	cmd := exec.CommandContext(ctx, m.cfg.FFmpegPath, args...)
	cmd.Dir = workDir
	// Run ffmpeg in its own process group and kill the whole group on
	// ctx-cancel (terminate / idle reap / shutdown), so reencode-mode
	// hwaccel helper subprocesses can't outlive the session as orphans
	// holding a reencode slot or GPU context. WaitDelay bounds cmd.Wait()
	// if a grandchild keeps the stderr pipe open past the group SIGKILL.
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second
	if m.cfg.Metrics != nil {
		m.cfg.Metrics.IncDecodeMode(mode.String())
	}
	// Detach from parent terminal — we never want ffmpeg to read
	// stdin or attach to a controlling TTY (it does both by default
	// in some builds, which can wedge a server with no TTY).
	cmd.Stdin = nil

	// Capture stderr through a pipe so we can both ring-buffer the
	// last N lines (for the exit log) and tee them back to the
	// container log at debug volume. Without this, "exit status 8"
	// is opaque — operators have to docker exec ffmpeg by hand to
	// reproduce. The ring is intentionally small (~64 lines): ffmpeg's
	// fatal message is always within the last few lines before exit.
	//
	// Tubería propia (os.Pipe) en vez de cmd.StderrPipe(): Wait()
	// cierra el extremo de lectura de los pipes que abre exec en
	// cuanto el proceso termina, ANTES de que nuestra goroutine
	// consumidora haya leído lo que quedaba en el buffer del kernel.
	// Un ffmpeg que imprime el error de códec y sale acto seguido
	// perdía esa línea bajo carga (tail vacío → sin promoción a
	// reencode). Con un *os.File en cmd.Stderr exec no lo toca: el
	// consumidor lee hasta EOF a su ritmo y processWatcher espera.
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		cancel()
		_ = os.RemoveAll(workDir)
		m.logger.Warn("transmux spawn failed: stderr pipe",
			"channel", channelID,
			"error", err,
		)
		return nil, fmt.Errorf("iptv-transmux: stderr pipe: %w", err)
	}
	cmd.Stderr = stderrW

	session := &TransmuxSession{
		ChannelID:   channelID,
		UpstreamURL: upstreamURL,
		WorkDir:     workDir,
		StartedAt:   startedAt,
		cmd:         cmd,
		cancel:      cancel,
		done:        make(chan struct{}),
		ready:       make(chan struct{}),
		stderrTail:  newStderrRing(ffmpegStderrTailLines),
		stderrPipe:  stderrR,
		mode:        mode,
	}
	session.lastTouchUnixNano.Store(startedAt.UnixNano())

	if err := cmd.Start(); err != nil {
		cancel()
		_ = stderrR.Close()
		_ = stderrW.Close()
		_ = os.RemoveAll(workDir)
		m.logger.Warn("transmux spawn failed: ffmpeg start",
			"channel", channelID,
			"upstream", redactURL(upstreamURL),
			"mode", mode.String(),
			"ffmpeg_path", m.cfg.FFmpegPath,
			"error", err,
		)
		return nil, fmt.Errorf("iptv-transmux: start ffmpeg: %w", err)
	}

	// El hijo ya tiene su copia del extremo de escritura; la del padre
	// debe cerrarse YA o el pipe nunca llega a EOF y el consumidor se
	// quedaría bloqueado tras la salida de ffmpeg.
	_ = stderrW.Close()

	// Drain stderr in a goroutine. The reader exits when the pipe
	// reaches EOF (the kernel closes ffmpeg's write end when it
	// exits); processWatcher closes the read end as a last resort if
	// something inherited the fd and keeps it open (see stderrDrainGrace).
	go session.stderrTail.consume(stderrR)

	m.sessions[channelID] = session
	m.notifyChange()
	m.logger.Info("transmux session started",
		"channel", channelID,
		"upstream", redactURL(upstreamURL),
		"work_dir", workDir,
		"pid", cmd.Process.Pid,
	)

	// process-exit watcher: closes done, removes session, cleans dir.
	go m.processWatcher(session)
	// segment watcher: closes ready as soon as the first segment file
	// shows up on disk (or process exits, whichever first).
	go m.readyWatcher(session)

	return session, nil
}

// processWatcher waits for ffmpeg to exit, then evicts the session.
//
// Outcome routing: if the session never produced a segment, the spawn
// counts as a failure for the breaker + health reporter. If it did,
// the success was already recorded by readyWatcher and we only log.
// outcomeOnce on the session ensures we don't double-record either way.
func (m *TransmuxManager) processWatcher(s *TransmuxSession) {
	defer close(s.done)
	// Sub-logger con channel + mode: los 3 logs de salida ya repetían
	// "channel" + a veces "mode". Reduce verbosidad y facilita filtrado.
	log := m.logger.With("channel", s.ChannelID, "mode", s.mode.String())

	err := s.cmd.Wait()
	// Synchronise with the stderr consumer goroutine before reading
	// the ring. cmd.Wait() returns when the process is reaped but
	// does NOT wait for our pipe consumer to drain its remaining
	// buffered bytes. Without this barrier the captured tail can
	// miss the fatal line ffmpeg prints right before exit, which is
	// exactly the line we need for the breaker log AND for the
	// codec-fallback classifier (looksLikeCodecError below).
	//
	// ffmpeg ya ha salido, así que el kernel ha cerrado su extremo de
	// escritura y el consumidor verá EOF en cuanto vacíe el buffer.
	// La espera va acotada por si algún proceso hijo de ffmpeg heredó
	// el fd y lo mantiene abierto: en ese caso cerramos nosotros el
	// extremo de lectura (desbloquea al consumidor) y seguimos con la
	// cola parcial en vez de dejar la sesión sin evictar.
	if !s.stderrTail.waitTimeout(stderrDrainGrace) {
		log.Warn("transmux stderr drain timed out; tail may be incomplete",
			"grace", stderrDrainGrace)
	}
	_ = s.stderrPipe.Close()
	s.stderrTail.wait()
	stderrTail := s.stderrTail.String()
	wasReady := isReady(s)
	switch {
	case err != nil && !wasReady:
		// Spawn never reached first segment. This is the case the
		// breaker exists for — repeat occurrences trip the cooldown.
		// Warn (no Info): dispara breaker + promete-reencode; el operador
		// necesita verlo en logs de nivel por defecto.
		log.Warn("transmux ffmpeg exited before first segment",
			"error", err,
			"ffmpeg_stderr_tail", stderrTail)
		m.recordFailure(s, s.ChannelID, fmt.Errorf("ffmpeg exit before ready: %w (stderr: %s)", err, stderrTail))
		if m.cfg.Metrics != nil {
			m.cfg.Metrics.IncStarts("crash")
		}
		// If the crash happened in direct (-c copy) mode AND the
		// stderr looks codec-related (so we believe the upstream is
		// reachable but ffmpeg can't repackage it), pin the channel
		// in reencode mode so the next attempt transparently
		// transcodes. We deliberately don't promote on every crash:
		// a TCP-level "Connection refused" should NOT cause us to
		// burn CPU on the next retry — for that the breaker is the
		// right tool, not reencode.
		if s.mode == decodeModeDirect && looksLikeCodecError(stderrTail) {
			m.promoteToReencode(s.ChannelID)
		}
	case !wasReady:
		// Exit 0 sin un solo segmento: para el cliente es igual de fallo
		// (GetOrStart devuelve ErrTransmuxFailed → 502), pero antes se
		// logueaba como "exited cleanly" a Info y sin stderr, así que un
		// canal que no arrancaba no dejaba rastro a nivel por defecto.
		// No cuenta para el breaker (eso sigue reservado a los crashes).
		log.Warn("transmux ffmpeg exited cleanly before first segment",
			"ffmpeg_stderr_tail", stderrTail)
	case err != nil:
		// Late crash after the session served at least one segment.
		// The first-segment success already counted; treat the late
		// exit as informational so a single mid-stream blip doesn't
		// reopen the breaker against a working channel.
		log.Info("transmux ffmpeg exited",
			"error", err,
			"ffmpeg_stderr_tail", stderrTail)
	default:
		log.Info("transmux ffmpeg exited cleanly")
	}
	m.evict(s)
	// Belt-and-braces: closing ready unblocks any GetOrStart caller
	// still blocked on the wait — they'll see no manifest file and
	// return ErrTransmuxFailed. The readyOnce guard makes this a no-op
	// if the segment watcher already fired.
	s.readyOnce.Do(func() { close(s.ready) })
}

// readyWatcher polls the work dir until a segment file appears or the
// session is torn down. Polling is fine here: ffmpeg writes the first
// segment within a few seconds for any sane upstream, and we cap the
// wait at ReadyTimeout in GetOrStart anyway. fsnotify would be marginally
// faster but adds a dependency for a one-shot wait per session start.
func (m *TransmuxManager) readyWatcher(s *TransmuxSession) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(m.cfg.ReadyTimeout + 5*time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-deadline.C:
			// readyTimeout already elapsed in GetOrStart; the watcher
			// gives up so the session can be reaped if nothing arrives.
			return
		case <-ticker.C:
			if hasSegment(s.WorkDir) {
				s.readyOnce.Do(func() { close(s.ready) })
				m.recordSuccess(s, s.ChannelID)
				return
			}
		}
	}
}

// waitReady blocks until the session is ready, the caller's context is
// cancelled, or the ready timeout elapses. Returns the session if
// ready, an error otherwise.
//
// Bumping lastTouch on successful return is load-bearing: a session
// that takes ReadyTimeout (~15 s) to produce its first segment would
// otherwise have a stale touch timestamp by the time the manifest
// handler returns to the caller. The reaper would then kill it before
// the player's first segment request lands. Refreshing the touch
// here gives the caller a full IdleTimeout window to send the next
// HTTP request.
func (m *TransmuxManager) waitReady(ctx context.Context, s *TransmuxSession) (*TransmuxSession, error) {
	timer := time.NewTimer(m.cfg.ReadyTimeout)
	defer timer.Stop()
	select {
	case <-s.ready:
		// Verify the manifest actually exists — if processWatcher
		// closed ready because ffmpeg crashed before writing
		// anything, hasSegment will be false and we surface the
		// failure cleanly.
		if !hasSegment(s.WorkDir) {
			return nil, ErrTransmuxFailed
		}
		s.lastTouchUnixNano.Store(m.now().UnixNano())
		return s, nil
	case <-timer.C:
		// Don't kill the session — segments may still arrive shortly
		// (slow upstream). The reaper handles eventual cleanup if
		// nobody comes back.
		return nil, ErrTransmuxFailed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Touch bumps the session's last-activity timestamp, keeping it alive
// past the next reap. Returns false (and ErrSessionNotFound) if no
// session exists for the channel — the handler turns that into 404
// so the player retries the manifest, which respawns the session.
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

// Stop terminates the session for channelID if any. Safe to call when
// no session exists (no-op).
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

// JoinViewer registra un viewer activo en la sesión del canal. El
// manifest live se re-pide cada ~2s, así que la membresía se
// auto-restaura sola tras un respawn de la sesión. No-op si el canal
// no tiene sesión viva.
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

// LeaveViewer da de baja al viewer; si era el ÚLTIMO registrado, para
// la sesión inmediatamente para devolver el slot (PB-28). Solo actúa
// si el viewer estaba registrado — un DELETE espurio no puede tumbar
// la sesión de un cliente legacy que nunca se registró.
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
	if wasMember {
		delete(s.viewers, viewerID)
	}
	empty := wasMember && len(s.viewers) == 0
	s.viewersMu.Unlock()
	if !empty {
		m.mu.Unlock()
		return
	}
	delete(m.sessions, channelID)
	m.mu.Unlock()
	m.logger.Info("last viewer left; releasing transmux session",
		"channel", channelID,
	)
	m.terminate(s)
	m.notifyChange()
}

// ActiveSessions reports the current number of live sessions.
func (m *TransmuxManager) ActiveSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// WaitForActiveSessions bloquea hasta que ActiveSessions() == want o
// el timeout vence. Devuelve true si la condición se cumplió. Test-only:
// producción nunca depende de transiciones puntuales del contador.
func (m *TransmuxManager) WaitForActiveSessions(want int, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		if m.ActiveSessions() == want {
			return true
		}
		select {
		case <-m.changes:
		case <-deadline:
			return m.ActiveSessions() == want
		}
	}
}

// WaitForDecodeMode bloquea hasta que pickDecodeMode(channelID) == want
// o el timeout vence. Test-only — usar fuera de tests rompe el contrato
// de mode-fallback que asume re-evaluación bajo demanda.
func (m *TransmuxManager) WaitForDecodeMode(channelID string, want decodeMode, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		if m.pickDecodeMode(channelID) == want {
			return true
		}
		select {
		case <-m.changes:
		case <-deadline:
			return m.pickDecodeMode(channelID) == want
		}
	}
}

// ActiveReencodeSessions reports how many of the active sessions are
// in `reencode` mode. Exposed for observability + tests; the cap
// check inside GetOrStart uses countReencodeLocked under the
// existing manager lock to avoid a re-acquire.
func (m *TransmuxManager) ActiveReencodeSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.countReencodeLocked()
}

// MaxReencodeSessions reports the configured cap. Useful for the
// startup log line so operators can see what the manager actually
// landed on (the zero-value default expands to MaxSessions/2 inside
// the constructor).
func (m *TransmuxManager) MaxReencodeSessions() int {
	return m.cfg.MaxReencodeSessions
}

// countReencodeLocked returns the number of reencode-mode sessions.
// Caller must hold m.mu.
func (m *TransmuxManager) countReencodeLocked() int {
	n := 0
	for _, s := range m.sessions {
		if s.mode == decodeModeReencode {
			n++
		}
	}
	return n
}

// Shutdown stops the reaper and tears down every active session.
// Idempotent. Blocks until all ffmpeg processes have exited.
func (m *TransmuxManager) Shutdown() {
	m.stopOnce.Do(func() {
		close(m.stop)
	})
	<-m.stopped

	m.mu.Lock()
	sessions := make([]*TransmuxSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = make(map[string]*TransmuxSession)
	m.mu.Unlock()
	if len(sessions) > 0 {
		m.notifyChange()
	}

	for _, s := range sessions {
		m.terminate(s)
	}
	m.logger.Info("transmux manager shutdown", "sessions_terminated", len(sessions))
}

// reapLoop is the goroutine that walks the session map on a tick and
// stops any session whose lastTouch is older than IdleTimeout.
func (m *TransmuxManager) reapLoop() {
	defer close(m.stopped)
	t := time.NewTicker(m.cfg.ReaperInterval)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.reapOnce()
		}
	}
}

// startupGraceMultiplier bounds how long a session is allowed to stay
// in the "starting" state (alive but no first segment yet) before the
// reaper force-terminates it. Multiplier of 2 over ReadyTimeout gives
// a misbehaving upstream a generous second window without leaving
// genuinely-stuck sessions hogging a MaxSessions slot forever.
//
// Why this matters: ffmpeg's -rw_timeout (10 s) only fires when an
// individual read blocks; an upstream that trickles 1 byte every few
// seconds keeps the I/O alive without ever producing a usable stream.
// Without this cap such sessions would never be reaped (readyWatcher
// returns silently, processWatcher is blocked on cmd.Wait), and each
// channel-zap to a misbehaving stream would consume one slot
// permanently.
const startupGraceMultiplier = 2

func (m *TransmuxManager) reapOnce() {
	now := m.now()
	nowNanos := now.UnixNano()
	cutoff := nowNanos - m.cfg.IdleTimeout.Nanoseconds()
	startupDeadline := startupGraceMultiplier * m.cfg.ReadyTimeout

	m.mu.Lock()
	var toStop []*TransmuxSession
	var toStopReason []string
	for id, s := range m.sessions {
		ready := isReady(s)
		if !ready {
			// Sessions that never reached first segment have their
			// own readyWatcher / ReadyTimeout protection for the
			// happy path, but a wedged ffmpeg (upstream trickling
			// bytes, evading -rw_timeout) keeps them alive forever.
			// Cap them at startupGraceMultiplier × ReadyTimeout so
			// stuck spawns can't pin a MaxSessions slot indefinitely.
			if now.Sub(s.StartedAt) > startupDeadline {
				toStop = append(toStop, s)
				toStopReason = append(toStopReason, "startup_timeout")
				delete(m.sessions, id)
			}
			continue
		}
		if s.lastTouchUnixNano.Load() < cutoff {
			toStop = append(toStop, s)
			toStopReason = append(toStopReason, "idle")
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
	if len(toStop) > 0 {
		m.notifyChange()
	}

	for i, s := range toStop {
		switch toStopReason[i] {
		case "startup_timeout":
			m.logger.Warn("transmux startup timeout reap",
				"channel", s.ChannelID,
				"alive_for", now.Sub(s.StartedAt),
				"ready_timeout", m.cfg.ReadyTimeout)
			// Pre-ready stuck spawns count as a failure for the
			// breaker so a chronically broken channel trips the
			// cooldown instead of cycling reaper kills forever.
			m.recordFailure(s, s.ChannelID, fmt.Errorf("startup timeout after %s", now.Sub(s.StartedAt)))
		default:
			m.logger.Info("transmux idle reap",
				"channel", s.ChannelID,
				"idle_for", time.Duration(nowNanos-s.lastTouchUnixNano.Load()))
		}
		m.terminate(s)
	}
}

// isReady reports whether a session has signalled readiness — i.e.
// produced its first segment. Used by the reaper to skip
// still-spawning sessions whose lastTouch is intentionally stale.
func isReady(s *TransmuxSession) bool {
	select {
	case <-s.ready:
		return true
	default:
		return false
	}
}

// evict removes the session from the map. Called by processWatcher
// after ffmpeg exits — at that point cleanup of the work dir is
// already what terminate would do anyway, but we go through terminate
// for the single shutdown path so behaviour stays identical.
func (m *TransmuxManager) evict(s *TransmuxSession) {
	m.mu.Lock()
	removed := false
	if cur, ok := m.sessions[s.ChannelID]; ok && cur == s {
		delete(m.sessions, s.ChannelID)
		removed = true
	}
	m.mu.Unlock()
	// processWatcher will clean up the dir; we skip terminate so we
	// don't double-cancel an already-exited process.
	s.stopped.Store(true)
	cleanupWorkDir(s.WorkDir)
	if removed {
		m.notifyChange()
	}
}

// terminate cancels the ffmpeg context, waits briefly for the
// process to exit, and removes the work dir. Safe to call multiple
// times on the same session.
func (m *TransmuxManager) terminate(s *TransmuxSession) {
	if !s.stopped.CompareAndSwap(false, true) {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	// Bounded wait so a wedged ffmpeg can't block shutdown forever.
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		m.logger.Warn("transmux terminate timeout", "channel", s.ChannelID)
	}
	cleanupWorkDir(s.WorkDir)
}

// cleanupWorkDir removes the per-spawn versioned subdirectory and,
// best-effort, its parent <channelID> dir if it ends up empty (no
// other concurrent spawns for the same channel). os.Remove on a
// non-empty dir returns ENOTEMPTY which we silently swallow — leaving
// an empty parent for a moment is harmless and far simpler than
// reference-counting concurrent spawns.
func cleanupWorkDir(workDir string) {
	if workDir == "" {
		return
	}
	_ = os.RemoveAll(workDir)
	parent := filepath.Dir(workDir)
	_ = os.Remove(parent) // ENOTEMPTY is fine; we just clean if last spawn out
}

// hasSegment reports whether at least one ffmpeg-produced segment
// file is observable in dir. Used as the readiness signal: ffmpeg
// only writes a segment after it has parsed the upstream stream and
// produced a complete chunk, so observing one means the manifest is
// valid for serving.
func hasSegment(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && segmentNamePattern.MatchString(e.Name()) {
			return true
		}
	}
	return false
}

// ManifestPath returns the absolute path to the live HLS manifest
// produced by ffmpeg. Used by the HTTP handler to read + serve.
func (s *TransmuxSession) ManifestPath() string {
	return filepath.Join(s.WorkDir, "index.m3u8")
}

// SegmentPath returns the absolute path to a segment file by name.
// The caller is responsible for validating `name` against
// IsValidSegmentName before passing it in (path-traversal guard).
func (s *TransmuxSession) SegmentPath(name string) string {
	return filepath.Join(s.WorkDir, name)
}

// Ready returns a channel that is closed when the session has
// produced its first segment (or has died, see ManifestPath
// existence check). Exposed for tests; production code uses
// GetOrStart which already waits.
func (s *TransmuxSession) Ready() <-chan struct{} { return s.ready }

// Done returns a channel that is closed when the underlying ffmpeg
// process has exited. Exposed for tests.
func (s *TransmuxSession) Done() <-chan struct{} { return s.done }
