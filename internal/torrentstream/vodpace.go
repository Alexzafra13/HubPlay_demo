package torrentstream

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Trozos (~4 s) convertidos por delante del que ve el reproductor. En pausa
// ffmpeg seguía hasta guardar la película entera: un 4K son 60 GB en el
// disco del sistema. Copiar no cuesta CPU y van 10 minutos; recodificar sí,
// y van 5, como en la biblioteca.
const (
	remuxAhead    = 150
	reencodeAhead = 75
)

// keepBehind: con el disco justo se borra lo visto salvo los últimos ~2 min.
const keepBehind = 30

// paceEvery: cada cuánto se miran el disco y los trozos (no en cada lectura).
const paceEvery = time.Second

var errSourceCut = errors.New("torrentstream: la fuente se cortó a mitad")

// pacer frena una conversión dejando de darle datos: ffmpeg se queda
// esperando la lectura, sin señales que dependan del sistema.
type pacer struct {
	ahead    int // remuxAhead o reencodeAhead
	mu       sync.Mutex
	current  int // último trozo pedido
	furthest int // el más avanzado pedido
	checked  time.Time
	full     bool
}

func (p *pacer) requested(seg int) {
	p.mu.Lock()
	p.current = seg
	p.furthest = max(p.furthest, seg)
	p.mu.Unlock()
}

// paced: el lector de la fuente para ffmpeg/ffprobe.
func (m *VODTransmux) paced(ctx context.Context, ih string, p Playable) io.ReadSeekCloser {
	m.mu.Lock()
	s := m.sessions[ih]
	m.mu.Unlock()
	if s == nil { // solo análisis (Inspect)
		return p.Reader()
	}
	return &pacedReader{ReadSeekCloser: p.Reader(), ctx: ctx, m: m, s: s, sequential: isSequential(p)}
}

type pacedReader struct {
	io.ReadSeekCloser
	ctx        context.Context
	m          *VODTransmux
	s          *vodSession
	sequential bool
}

func (r *pacedReader) Read(b []byte) (int, error) {
	dir := r.m.workDirOf(r.s)
	for dir != "" && r.m.isFull(r.s, dir, r.sequential) {
		select {
		case <-r.ctx.Done(): // ffmpeg ya no está
			return 0, r.ctx.Err()
		case <-time.After(paceEvery / 4):
		}
	}
	n, err := r.ReadSeekCloser.Read(b)
	// Antes de empezar la conversión (análisis) un fallo ya lo da ffprobe.
	if dir != "" && err != nil && !errors.Is(err, io.EOF) && r.ctx.Err() == nil && !r.s.broken.Swap(true) {
		r.m.logger.Warn("torrentstream: la fuente se cortó a mitad", "infohash", r.s.infoHash, "error", err)
	}
	return n, err
}

func (m *VODTransmux) workDirOf(s *vodSession) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.workDir
}

// isFull: ¿tiene que esperar la conversión? Va muy por delante, o no
// queda disco ni borrando lo ya visto. Una fuente de corrido no se frena
// por ir por delante: si el origen corta la espera, no se puede retomar.
func (m *VODTransmux) isFull(s *vodSession, dir string, sequential bool) bool {
	p := &s.pace
	p.mu.Lock()
	defer p.mu.Unlock()
	if now := m.now(); now.Sub(p.checked) >= paceEvery {
		p.checked = now
		p.full = !sequential && lastSegment(dir)-p.furthest > p.ahead
		if lowDisk(dir) {
			removeSegmentsBefore(dir, p.current-keepBehind)
			p.full = p.full || lowDisk(dir)
		}
	}
	return p.full
}

func lowDisk(dir string) bool {
	free, err := freeDisk(dir)
	return err == nil && free < diskMargin
}

func segmentIndex(name string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "seg-"), ".ts"))
	return n
}

func segments(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if IsValidSegmentName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

func lastSegment(dir string) int {
	last := 0
	for _, name := range segments(dir) {
		last = max(last, segmentIndex(name))
	}
	return last
}

func removeSegmentsBefore(dir string, first int) {
	for _, name := range segments(dir) {
		if segmentIndex(name) < first {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}
