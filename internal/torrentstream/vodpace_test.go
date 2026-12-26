package torrentstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// cutPlayable: la fuente se cae a partir de cierto byte.
type cutPlayable struct {
	filePlayable
	cutAt int64
}

func (c *cutPlayable) Reader() io.ReadSeekCloser {
	return &cutReader{ReadSeekCloser: c.filePlayable.Reader(), cutAt: c.cutAt}
}

type cutReader struct {
	io.ReadSeekCloser
	cutAt int64
}

func (c *cutReader) Read(b []byte) (int, error) {
	pos, _ := c.Seek(0, io.SeekCurrent)
	if pos >= c.cutAt {
		return 0, errors.New("se cayó")
	}
	return c.ReadSeekCloser.Read(b[:min(int64(len(b)), c.cutAt-pos)])
}

// Con ffmpeg de verdad: cierra la lista (y sale con 0) si la fuente se
// corta a mitad. No puede servirse como una película acabada.
func TestVODIntegration_FuenteCortadaNoEsElFinal(t *testing.T) {
	requireFFmpeg(t)
	path := filepath.Join(t.TempDir(), "p.mkv")
	out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=duration=20:size=320x240:rate=24", "-f", "lavfi", "-i", "sine=duration=20",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "24", "-c:a", "ac3", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	st, _ := os.Stat(path)
	m, err := NewVODTransmux(VODConfig{WorkRoot: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	src := &cutPlayable{filePlayable{ih: "c0", path: path, name: "p.mkv", size: st.Size()}, st.Size() * 3 / 4}
	// Entera cabe en la ráfaga inicial: puede fallar ya al preparar o
	// después, pero nunca queda una lista que servir.
	_, _ = m.Prepare(context.Background(), src)
	deadline := time.Now().Add(15 * time.Second)
	for {
		m.mu.Lock()
		_, alive := m.sessions["c0"]
		m.mu.Unlock()
		if !alive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("la sesión cortada sigue sirviéndose")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, ok := m.PlaylistPath("c0"); ok {
		t.Fatal("la lista cortada se sigue dando")
	}
}

func fakeFree(t *testing.T, free func(dir string) uint64) {
	t.Helper()
	prev := freeDisk
	freeDisk = func(d string) (uint64, error) { return free(d), nil }
	t.Cleanup(func() { freeDisk = prev })
}

// pacedSession: una conversión en marcha con n trozos en disco. Devuelve
// si la fuente se deja leer ahora.
func pacedSession(t *testing.T, n int) (m *VODTransmux, dir string, reads func() bool) {
	t.Helper()
	var stopped atomic.Bool
	m = newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "h264", "aac")})
	m.start = fakeStarter(&stopped)
	if _, err := m.Prepare(context.Background(), &fakePlayable{ih: "aa"}); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(m.workRoot, "aa")
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("seg-%05d.ts", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return m, dir, func() bool {
		s := m.sessions["aa"]
		s.pace.mu.Lock()
		s.pace.checked = time.Time{} // sin esperar a la próxima comprobación
		s.pace.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.baseURL+"/r/aa", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close() //nolint:errcheck
		b, err := io.ReadAll(resp.Body)
		return err == nil && len(b) > 0
	}
}

// En pausa la conversión no sigue hasta el final: espera a unos minutos
// por delante y continúa cuando el reproductor avanza.
func TestVODPace_NoSeVaMuyPorDelante(t *testing.T) {
	m, _, reads := pacedSession(t, remuxAhead+10)
	if reads() {
		t.Fatal("debería esperar")
	}
	if _, ok := m.SegmentPath("aa", "seg-00020.ts"); !ok {
		t.Fatal("sin segmento")
	}
	if !reads() {
		t.Fatal("el reproductor avanzó: debería seguir")
	}
}

// Con el disco justo se borra lo ya visto y se sigue; si no hay nada que
// borrar, espera.
func TestVODPace_DiscoJustoBorraLoVisto(t *testing.T) {
	m, dir, reads := pacedSession(t, 100)
	fakeFree(t, func(string) uint64 {
		if fileExists(filepath.Join(dir, "seg-00000.ts")) {
			return diskMargin - 1
		}
		return diskMargin
	})
	if reads() {
		t.Fatal("sin nada visto que borrar debería esperar")
	}
	_, _ = m.SegmentPath("aa", "seg-00080.ts")
	if !reads() {
		t.Fatal("al borrar lo visto debería seguir")
	}
	if fileExists(filepath.Join(dir, "seg-00049.ts")) || !fileExists(filepath.Join(dir, "seg-00050.ts")) {
		t.Error("se conservan los últimos trozos vistos")
	}
}

// Sin disco no se empieza.
func TestVODPrepare_SinDisco(t *testing.T) {
	var stopped atomic.Bool
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "h264", "aac")})
	m.start = fakeStarter(&stopped)
	fakeFree(t, func(string) uint64 { return diskMargin - 1 })
	if _, err := m.Prepare(context.Background(), &fakePlayable{ih: "aa"}); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("err = %v", err)
	}
}
