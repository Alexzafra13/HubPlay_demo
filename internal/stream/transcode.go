package stream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"hubplay/internal/procutil"
)

// Session representa un proceso ffmpeg activo. Los campos cmd/cancel/done
// son internos al paquete; el lifecycle se controla vía Stop. El tracking
// de qué sesiones existen vive en Manager.sessions — el Transcoder es
// stateless (audit LL 2026-05-14).
type Session struct {
	ID        string
	ItemID    string
	Profile   Profile
	OutputDir string
	StartedAt time.Time
	cmd       *exec.Cmd
	cancel    context.CancelFunc
	done      chan struct{}
	stderr    *stderrTail

	// Remux por segmentos (DirectStream con índice de keyframes): sin
	// ffmpeg largo; cada segmento lo genera remux bajo demanda según
	// plan. Nil en transcode y en el remux clásico.
	remux *segmentRemuxer
	plan  *SegmentPlan
}

// SegmentPlan devuelve el plan de cortes reales si la sesión es un remux
// por segmentos, o nil (manifest sintético + ffmpeg continuo).
func (s *Session) SegmentPlan() *SegmentPlan {
	if s == nil {
		return nil
	}
	return s.plan
}

// EnsureSegment devuelve la ruta del segmento i de un remux por
// segmentos, generándolo si hace falta. Error si la sesión no es de ese
// tipo o el índice no existe.
func (s *Session) EnsureSegment(ctx context.Context, i int) (string, error) {
	if s == nil || s.remux == nil {
		return "", errors.New("stream: not a segmented remux session")
	}
	return s.remux.Ensure(ctx, i)
}

// IsSegmentOutOfRange indica si err viene de pedir un segmento que el
// plan no tiene (el handler responde 404 en vez de 503).
func IsSegmentOutOfRange(err error) bool { return errors.Is(err, errSegmentOutOfRange) }

// stderrTail conserva los últimos bytes del stderr de ffmpeg para que
// una muerte inesperada del proceso sea diagnosticable en logs (el
// "exit status 1" pelado no dice nada). Capado para que un transcode
// de horas no acumule memoria.
type stderrTail struct {
	mu  sync.Mutex
	buf []byte
}

const stderrTailCap = 4096

func (t *stderrTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > stderrTailCap {
		t.buf = t.buf[len(t.buf)-stderrTailCap:]
	}
	return len(p), nil
}

func (t *stderrTail) String() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// Transcoder spawnea procesos ffmpeg. Stateless: ni map ni mutex — cada
// llamada a Start/RestartAt arranca un nuevo proceso y devuelve la
// Session resultante. La responsabilidad de tracking (qué sesiones
// existen, cuándo pararlas) es del Manager.
type Transcoder struct {
	baseDir          string
	ffmpeg           string
	transcodeTimeout time.Duration
	hwAccel          HWAccelType
	hwDevice         string
	encoder          string
	libx264Preset    string
	logger           *slog.Logger
}

// TranscoderConfig agrupa los parámetros de NewTranscoder.
// Campos opcionales: FFmpegPath ("ffmpeg"), TranscodeTimeout (4h),
// Encoder ("libx264"), Libx264Preset ("veryfast"), HWDevice (render
// node VAAPI/QSV, vacío = default).
type TranscoderConfig struct {
	BaseDir          string
	FFmpegPath       string
	TranscodeTimeout time.Duration
	HWAccel          HWAccelType
	HWDevice         string
	Encoder          string
	Libx264Preset    string
	Logger           *slog.Logger
}

// NewTranscoder crea un Transcoder. Defaults aplicados a campos vacíos
// de cfg (ver TranscoderConfig).
func NewTranscoder(cfg TranscoderConfig) *Transcoder {
	ffmpegPath := cfg.FFmpegPath
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	transcodeTimeout := cfg.TranscodeTimeout
	if transcodeTimeout <= 0 {
		transcodeTimeout = 4 * time.Hour
	}
	encoder := cfg.Encoder
	if encoder == "" {
		encoder = "libx264"
	}
	libx264Preset := cfg.Libx264Preset
	if libx264Preset == "" {
		libx264Preset = "veryfast"
	}
	// BaseDir absoluto: los args de ffmpeg llevan la ruta completa de
	// manifest y segmentos y el proceso arranca con cmd.Dir = outputDir. Con
	// un cache_dir relativo (p.ej. "./cache") esa ruta se resolvía DENTRO
	// del outputDir y ffmpeg moría con "Could not write header: No such
	// file or directory". En Docker no se veía porque /cache es absoluto.
	baseDir := cfg.BaseDir
	if abs, err := filepath.Abs(baseDir); err == nil {
		baseDir = abs
	}
	return &Transcoder{
		baseDir:          baseDir,
		ffmpeg:           ffmpegPath,
		transcodeTimeout: transcodeTimeout,
		hwAccel:          cfg.HWAccel,
		hwDevice:         cfg.HWDevice,
		encoder:          encoder,
		libx264Preset:    libx264Preset,
		logger:           cfg.Logger.With("module", "transcoder"),
	}
}

// PurgeStale borra las carpetas de sesión que quedaron de antes (un
// reinicio no deja que cada sesión borre la suya): en el servidor había
// ~870 MB de transcodificaciones de otros días. Solo las que tienen forma
// de sesión (usuario_item_perfil_audio_sub, con el usuario como UUID):
// en la misma carpeta viven las demás cachés.
func (t *Transcoder) PurgeStale() int {
	entries, err := os.ReadDir(t.baseDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() || !isSessionDir(e.Name()) {
			continue
		}
		if os.RemoveAll(filepath.Join(t.baseDir, e.Name())) == nil {
			n++
		}
	}
	return n
}

// isSessionDir: el nombre de sessionDirName (o el viejo, con ':').
func isSessionDir(name string) bool {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == ':' })
	if len(parts) < 3 {
		return false
	}
	_, err := uuid.Parse(parts[0])
	return err == nil
}

// sessionDirName convierte la clave de sesión (user:item:profile:audio:sub)
// en un nombre de directorio válido en todos los sistemas: ':' no está
// permitido en nombres de fichero en Windows (ERROR_INVALID_NAME), y con la
// clave cruda todo transcode / direct-stream fallaba en el instalador
// nativo. La clave en memoria no cambia; solo el nombre en disco.
func sessionDirName(sessionID string) string {
	return strings.ReplaceAll(sessionID, ":", "_")
}

// Start arranca una sesión HLS. El caller llena los campos caller-side
// de req; los campos transcoder-side (OutputDir, HWAccel, HWDevice,
// Encoder, Libx264Preset) se sobrescriben con el estado interno del
// Transcoder.
//
// El Transcoder no controla unicidad por sessionID — el caller (Manager)
// garantiza vía singleflight que no haya dos spawns concurrentes para la
// misma key.
func (t *Transcoder) Start(sessionID, itemID string, req TranscodeRequest) (*Session, error) {
	outputDir := filepath.Join(t.baseDir, sessionDirName(sessionID))
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("creating output dir: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), t.transcodeTimeout)

	req.OutputDir = outputDir
	req.HWAccel = t.hwAccel
	req.HWDevice = t.hwDevice
	req.Encoder = t.encoder
	req.Libx264Preset = t.libx264Preset

	args := BuildFFmpegArgs(req)
	cmd := exec.CommandContext(ctx, t.ffmpeg, args...)
	cmd.Dir = outputDir
	// Run ffmpeg in its own process group and kill the whole group on
	// ctx-cancel (Stop / timeout), so VAAPI/NVENC or protocol helper
	// subprocesses can't outlive the session as orphans holding a slot
	// or a GPU context. WaitDelay bounds cmd.Wait() in case a grandchild
	// keeps an output pipe open after the group SIGKILL.
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second

	tail := &stderrTail{}
	cmd.Stderr = tail

	session := &Session{
		ID:        sessionID,
		ItemID:    itemID,
		Profile:   req.Profile,
		OutputDir: outputDir,
		StartedAt: time.Now(),
		cmd:       cmd,
		cancel:    cancel,
		done:      make(chan struct{}),
		stderr:    tail,
	}

	if err := cmd.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(outputDir)
		return nil, fmt.Errorf("starting ffmpeg: %w", err)
	}

	go func() {
		defer close(session.done)
		err := cmd.Wait()
		switch {
		case err == nil:
		case ctx.Err() != nil:
			// Cancelación nuestra (Stop / timeout) — esperada.
			t.logger.Debug("ffmpeg process ended", "session", sessionID, "error", err)
		default:
			// Muerte no pedida: el tail de stderr es lo único que
			// distingue "fichero corrupto" de "encoder mal configurado".
			t.logger.Warn("ffmpeg exited unexpectedly",
				"session", sessionID,
				"error", err,
				"stderr_tail", tail.String(),
			)
		}
	}()

	t.logger.Info("transcoding started",
		"session", sessionID,
		"item", itemID,
		"profile", req.Profile.Name,
		"start_time", req.StartTime,
	)

	return session, nil
}

// RestartAt arranca un nuevo proceso ffmpeg en el offset dado SIN borrar
// los segmentos previos (útil para seeks hacia atrás dentro del rango
// ya codificado). A diferencia de Start no toca el outputDir.
//
// El caller es responsable de detener la sesión anterior (cancel + drain
// del done) antes de llamar a RestartAt — el Transcoder no lo hace por
// él.
func (t *Transcoder) RestartAt(sessionID, itemID string, req TranscodeRequest) (*Session, error) {
	outputDir := filepath.Join(t.baseDir, sessionDirName(sessionID))
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("ensuring output dir: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), t.transcodeTimeout)

	req.OutputDir = outputDir
	req.HWAccel = t.hwAccel
	req.HWDevice = t.hwDevice
	req.Encoder = t.encoder
	req.Libx264Preset = t.libx264Preset

	args := BuildFFmpegArgs(req)
	cmd := exec.CommandContext(ctx, t.ffmpeg, args...)
	cmd.Dir = outputDir
	// Same process-group teardown as Start (see rationale there).
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second

	tail := &stderrTail{}
	cmd.Stderr = tail

	session := &Session{
		ID:        sessionID,
		ItemID:    itemID,
		Profile:   req.Profile,
		OutputDir: outputDir,
		StartedAt: time.Now(),
		cmd:       cmd,
		cancel:    cancel,
		done:      make(chan struct{}),
		stderr:    tail,
	}

	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("restarting ffmpeg: %w", err)
	}

	go func() {
		defer close(session.done)
		err := cmd.Wait()
		switch {
		case err == nil:
		case ctx.Err() != nil:
			t.logger.Debug("ffmpeg restart process ended", "session", sessionID, "error", err)
		default:
			t.logger.Warn("ffmpeg restart exited unexpectedly",
				"session", sessionID,
				"error", err,
				"stderr_tail", tail.String(),
			)
		}
	}()

	t.logger.Info("transcoding restarted",
		"session", sessionID,
		"item", itemID,
		"start_time", req.StartTime,
		"start_segment", req.StartSegmentNumber,
	)
	return session, nil
}

// Stop cancela el proceso ffmpeg (o las generaciones del remux por
// segmentos) y borra los ficheros de salida.
func (s *Session) Stop() {
	if s.remux != nil {
		s.remux.Stop()
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.done != nil {
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
		}
	}
	_ = os.RemoveAll(s.OutputDir)
}

// ManifestPath returns the path to the HLS master playlist.
func (s *Session) ManifestPath() string {
	return filepath.Join(s.OutputDir, "stream.m3u8")
}

// SegmentPath returns the path to a specific segment file.
func (s *Session) SegmentPath(index int) string {
	return filepath.Join(s.OutputDir, fmt.Sprintf("segment%05d.ts", index))
}
