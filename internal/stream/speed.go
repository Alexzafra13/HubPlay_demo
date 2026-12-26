package stream

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// Lo que aguanta el equipo, medido: contar núcleos no distingue una
// Raspberry de un i5. Se hace una conversión corta con la receta de verdad
// y se guarda. En automático no se ofrecen las calidades que no llegarían a
// tiempo real; las elegidas a mano, sí.

const (
	speedDelay       = time.Minute // que pase el arranque
	speedRetry       = 5 * time.Minute
	speedTimeout     = 2 * time.Minute // cada conversión
	speedSampleSecs  = 4
	speedSampleInput = "testsrc2=s=1920x1080:r=24:d=4,noise=alls=12:allf=t"

	// Margen sobre el tiempo real: hay más cosas en marcha.
	speedMargin = 1.2
)

// speedQualities son las que se miden y se pueden quitar; por debajo de la
// última no se baja solo.
var speedQualities = []string{"1080p", "720p", "480p"}

// sourceCost: cuánto más cuesta un vídeo real que la muestra (1080p
// sintético). Medido con vídeo de móvil a 8-25 Mb/s: 1,2-1,7 en H.264 y
// HEVC 1080p, 3,1-4,1 en 4K y 4,5-5,3 en 4K HDR.
func sourceCost(height int, hdr bool) float64 {
	switch {
	case height <= 1088:
		return 1.5
	case hdr:
		return 5
	default:
		return 3.5
	}
}

// speedResult: veces el tiempo real que se convierte la muestra a cada
// calidad. Key es con qué se midió.
type speedResult struct {
	Key    string             `json:"key"`
	Speeds map[string]float64 `json:"speeds"`
}

// limits dice si algún vídeo se quedaría sin alguna calidad.
func (r *speedResult) limits() bool {
	return r.Speeds[speedQualities[0]] < speedMargin*sourceCost(2160, true)
}

// best: la mayor calidad que aguanta para esa fuente con otras conversiones
// en marcha, que se reparten el equipo. Sin medida, todas.
func (r *speedResult) best(height int, hdr bool, others int) string {
	if r == nil {
		return speedQualities[0]
	}
	var speed float64
	for _, q := range speedQualities {
		// Lo que no se midió va al menos como la calidad de encima.
		speed = max(speed, r.Speeds[q])
		if speed/float64(others+1) >= speedMargin*sourceCost(height, hdr) {
			return q
		}
	}
	return speedQualities[len(speedQualities)-1]
}

// AutoHeight es el alto máximo al que conviene convertir ahora sin que nadie
// haya elegido calidad.
func (m *Manager) AutoHeight(height int, hdr bool) int {
	return m.autoHeight(height, hdr, "")
}

// autoHeight sin contar las conversiones cuya clave empieza por own: las de
// quien pregunta, que se paran al abrir la nueva.
func (m *Manager) autoHeight(height int, hdr bool, own string) int {
	others := 0
	m.mu.Lock()
	for key, ms := range m.sessions {
		if !ms.Decision.CopyVideo && (own == "" || !strings.HasPrefix(key, own)) {
			others++
		}
	}
	m.mu.Unlock()
	return Profiles[m.speed.Load().best(height, hdr, others)].Height
}

// sustainable quita de names las calidades que no llegan a tiempo real.
// Siempre queda al menos la última.
func (m *Manager) sustainable(names []string, video *librarymodel.MediaStream, own string) []string {
	if video == nil {
		return names
	}
	limit := m.autoHeight(video.Height, isHDR(video), own)
	for i, name := range names {
		if Profiles[name].Height <= limit {
			return names[i:]
		}
	}
	return names[len(names)-1:]
}

func (m *Manager) speedKey() string {
	return fmt.Sprintf("%s|%s|%d", m.hwAccel.Encoder, m.cfg.TranscodePreset, runtime.GOMAXPROCS(0))
}

func (m *Manager) speedFile() string {
	dir := m.cfg.EffectiveCacheDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "speed.json")
}

// loadSpeed recupera la medida de otro arranque si es de esta misma
// configuración.
func (m *Manager) loadSpeed() {
	data, err := os.ReadFile(m.speedFile())
	if err != nil {
		return
	}
	var r speedResult
	if json.Unmarshal(data, &r) == nil && r.Key == m.speedKey() {
		m.speed.Store(&r)
	}
}

// StartSpeedTest mide en segundo plano cuando nadie está viendo nada. Un
// equipo que va sobrado se mide una vez; uno que no, en cada arranque y se
// queda lo mejor, por si la vez anterior estaba ocupado con otra cosa.
func (m *Manager) StartSpeedTest(parent context.Context) (stop func()) {
	if r := m.speed.Load(); r != nil && !r.limits() {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	wg.Go(func() {
		for wait := speedDelay; ; wait = speedRetry {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if m.ActiveSessions() > 0 {
				continue
			}
			speeds, err := m.measureSpeed(ctx)
			if ctx.Err() != nil {
				return
			}
			// Alguien empezó a ver algo a mitad: la medida no vale.
			if m.ActiveSessions() > 0 {
				continue
			}
			if err != nil {
				m.logger.Warn("no se pudo medir la velocidad de conversión", "error", err)
				return
			}
			m.saveSpeed(speeds)
			return
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}

func (m *Manager) saveSpeed(speeds map[string]float64) {
	if prev := m.speed.Load(); prev != nil {
		for q, v := range prev.Speeds {
			speeds[q] = max(speeds[q], v)
		}
	}
	r := &speedResult{Key: m.speedKey(), Speeds: speeds}
	m.speed.Store(r)
	m.logger.Info("velocidad de conversión medida", "veces_tiempo_real", speeds,
		"calidad_auto", r.best(1080, false, 0), "calidad_auto_4k", r.best(2160, false, 0), "calidad_auto_4k_hdr", r.best(2160, true, 0))
	if data, err := json.Marshal(r); err == nil {
		if err := os.WriteFile(m.speedFile(), data, 0o644); err != nil {
			m.logger.Warn("no se pudo guardar la velocidad de conversión", "error", err)
		}
	}
}

// measureSpeed convierte la muestra a cada calidad, de mayor a menor, y para
// en cuanto una aguanta cualquier fuente.
func (m *Manager) measureSpeed(ctx context.Context) (map[string]float64, error) {
	dir, err := os.MkdirTemp("", "hubplay-speed-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	sample := filepath.Join(dir, "sample.mkv")
	if _, err := timeFFmpeg(ctx, "-v", "error", "-nostdin", "-f", "lavfi", "-i", speedSampleInput,
		"-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "10M", sample); err != nil {
		return nil, err
	}
	speeds := make(map[string]float64, len(speedQualities))
	for _, q := range speedQualities {
		out := filepath.Join(dir, q)
		if err := os.Mkdir(out, 0o755); err != nil {
			return nil, err
		}
		took, err := timeFFmpeg(ctx, BuildFFmpegArgs(TranscodeRequest{
			Input:            sample,
			OutputDir:        out,
			Profile:          Profiles[q],
			HWAccel:          m.hwAccel.Selected,
			HWDevice:         m.hwAccel.Device,
			Encoder:          m.hwAccel.Encoder,
			Libx264Preset:    m.cfg.TranscodePreset,
			AudioStreamIndex: -1,
		})...)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", q, err)
		}
		speeds[q] = math.Round(speedSampleSecs/took.Seconds()*100) / 100
		if speeds[q] >= speedMargin*sourceCost(2160, true) {
			break
		}
	}
	return speeds, nil
}

func timeFFmpeg(ctx context.Context, args ...string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, speedTimeout)
	defer cancel()
	start := time.Now()
	out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("ffmpeg: %w: %s", err, out)
	}
	return time.Since(start), nil
}
