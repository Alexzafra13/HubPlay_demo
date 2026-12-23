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
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"hubplay/internal/procutil"
)

// Session es una conversión en curso y su carpeta de salida. Qué sesiones
// existen lo sabe Manager.sessions; el Transcoder no guarda estado.
type Session struct {
	ID        string
	ItemID    string
	Profile   Profile
	OutputDir string
	StartedAt time.Time

	// El ffmpeg en marcha: cambia con cada salto (Transcoder.RestartAt).
	// stopped evita que un salto a medias resucite una sesión ya parada.
	mu      sync.Mutex
	proc    *ffmpegProcess
	stopped bool
	// requested: el último segmento pedido (pace.go).
	requested atomic.Int64

	// Remux por segmentos (DirectStream con índice de keyframes): sin
	// ffmpeg largo; cada segmento lo genera remux bajo demanda según
	// plan. Nil en transcode y en el remux clásico.
	remux *segmentRemuxer
	plan  *SegmentPlan
}

// ffmpegProcess es un ffmpeg lanzado; done se cierra cuando termina.
type ffmpegProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
	killed atomic.Bool // lo paramos nosotros: no es una avería
}

// kill lo para y espera a que salga, como mucho maxWait.
func (p *ffmpegProcess) kill(maxWait time.Duration) {
	p.killed.Store(true)
	p.cancel()
	select {
	case <-p.done:
	case <-time.After(maxWait):
	}
}

// process devuelve el ffmpeg actual (nil en el remux por segmentos).
func (s *Session) process() *ffmpegProcess {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc
}

// setProcess coloca p si la sesión sigue viva. false = la pararon mientras
// arrancaba y p es huérfano (PB-9).
func (s *Session) setProcess(p *ffmpegProcess) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false
	}
	s.proc = p
	return true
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

// Transcoder lanza ffmpeg. Sin estado: qué sesiones existen y cuándo
// pararlas es cosa del Manager.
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

// isSessionDir: el nombre de newOutputDir (o el viejo, con ':').
func isSessionDir(name string) bool {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == ':' })
	// Lo que ve un amigo (peer_<uuid>) o un canal (shared_<uuid del item>).
	if len(parts) > 0 && (parts[0] == "peer" || parts[0] == SharedOwner) {
		parts = parts[1:]
	}
	if len(parts) < 3 {
		return false
	}
	_, err := uuid.Parse(parts[0])
	return err == nil
}

// newOutputDir crea la carpeta de una sesión: la clave sin ':' (Windows no
// lo admite en nombres de fichero) más un sufijo único. Sin el sufijo, al
// cerrar y reabrir el mismo título la sesión vieja, que tarda en parar,
// borraba la carpeta donde ya escribía la nueva.
func (t *Transcoder) newOutputDir(sessionID string) (string, error) {
	if err := os.MkdirAll(t.baseDir, 0o755); err != nil {
		return "", fmt.Errorf("creating cache dir: %w", err)
	}
	dir, err := os.MkdirTemp(t.baseDir, strings.ReplaceAll(sessionID, ":", "_")+"_*")
	if err != nil {
		return "", fmt.Errorf("creating output dir: %w", err)
	}
	return dir, nil
}

// Start arranca una sesión HLS en una carpeta nueva. Los campos propios del
// Transcoder en req (OutputDir, aceleración, encoder) los rellena él.
func (t *Transcoder) Start(sessionID, itemID string, req TranscodeRequest) (*Session, error) {
	outputDir, err := t.newOutputDir(sessionID)
	if err != nil {
		return nil, err
	}
	s := &Session{
		ID:        sessionID,
		ItemID:    itemID,
		Profile:   req.Profile,
		OutputDir: outputDir,
		StartedAt: time.Now(),
	}
	p, err := t.run(s, req)
	if err != nil {
		_ = os.RemoveAll(outputDir)
		return nil, fmt.Errorf("starting ffmpeg: %w", err)
	}
	s.proc = p
	return s, nil
}

// RestartAt cambia el ffmpeg de la sesión por otro que empieza en
// req.StartTime. Los segmentos ya hechos se quedan: sirven para volver
// atrás. ErrSessionNotFound si la sesión se paró mientras arrancaba.
func (t *Transcoder) RestartAt(s *Session, req TranscodeRequest) error {
	if p := s.process(); p != nil {
		p.kill(2 * time.Second)
	}
	p, err := t.run(s, req)
	if err != nil {
		return fmt.Errorf("restarting ffmpeg: %w", err)
	}
	if !s.setProcess(p) {
		p.kill(5 * time.Second)
		_ = os.RemoveAll(s.OutputDir)
		return ErrSessionNotFound
	}
	return nil
}

// run lanza ffmpeg para la sesión y vigila su final.
func (t *Transcoder) run(s *Session, req TranscodeRequest) (*ffmpegProcess, error) {
	if err := os.MkdirAll(s.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("ensuring output dir: %w", err)
	}
	req.OutputDir = s.OutputDir
	req.HWAccel = t.hwAccel
	req.HWDevice = t.hwDevice
	req.Encoder = t.encoder
	req.Libx264Preset = t.libx264Preset

	ctx, cancel := context.WithTimeout(context.Background(), t.transcodeTimeout)
	cmd := exec.CommandContext(ctx, t.ffmpeg, BuildFFmpegArgs(req)...)
	cmd.Dir = s.OutputDir
	// Grupo de procesos propio: al parar caen también los ayudantes de
	// VAAPI/NVENC, que si no se quedan con un contexto de GPU. WaitDelay por
	// si alguno mantiene abierta la salida.
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second
	tail := &stderrTail{}
	cmd.Stderr = tail

	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	p := &ffmpegProcess{cancel: cancel, done: make(chan struct{})}
	s.Requested(req.StartSegmentNumber)
	go s.pace(p, cmd.Process.Pid, req.StartSegmentNumber, paceEvery)
	go func() {
		defer close(p.done)
		err := cmd.Wait()
		switch {
		case err == nil:
		case ctx.Err() != nil:
			// Lo paramos nosotros (Stop, salto o tiempo máximo).
			t.logger.Debug("ffmpeg process ended", "session", s.ID, "error", err)
		default:
			// El final de stderr es lo único que distingue un fichero
			// corrupto de un encoder mal configurado.
			t.logger.Warn("ffmpeg exited unexpectedly",
				"session", s.ID,
				"error", err,
				"stderr_tail", tail.String(),
			)
		}
	}()

	t.logger.Info("transcoding started",
		"session", s.ID,
		"item", s.ItemID,
		"profile", req.Profile.Name,
		"start_time", req.StartTime,
		"start_segment", req.StartSegmentNumber,
	)
	return p, nil
}

// Stop para el ffmpeg (o las generaciones del remux por segmentos) y borra
// los ficheros de salida.
func (s *Session) Stop() {
	s.mu.Lock()
	s.stopped = true
	p := s.proc
	s.mu.Unlock()

	if s.remux != nil {
		s.remux.Stop()
	}
	if p != nil {
		p.kill(5 * time.Second)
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
