package stream

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// SubtitleCache guarda en disco los subtítulos ya convertidos a WebVTT. Al
// primer fallo saca todas las pistas de texto del fichero en una pasada:
// leer un MKV de 10 GB en frío cuesta ~40 s.
type SubtitleCache struct {
	dir     string
	logger  *slog.Logger
	extract func(ctx context.Context, inputPath string, outputs map[int]string) error
	// Un lock por fichero: la segunda petición espera y lo encuentra hecho.
	locks sync.Map
}

func NewSubtitleCache(dir string, logger *slog.Logger) *SubtitleCache {
	return &SubtitleCache{dir: dir, logger: logger.With("module", "subtitle-cache"), extract: extractSubtitlesVTT}
}

// Track abre la pista de texto trackIndex del fichero, como WebVTT.
func (c *SubtitleCache) Track(ctx context.Context, path string, streams []*librarymodel.MediaStream, trackIndex int) (io.ReadCloser, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	// Con tamaño y fecha: si el fichero cambia, se vuelve a extraer.
	sum := sha1.Sum(fmt.Appendf(nil, "%s|%d|%d", path, info.Size(), info.ModTime().UnixNano()))
	key := hex.EncodeToString(sum[:])
	file := func(index int) string { return filepath.Join(c.dir, fmt.Sprintf("%s-%d.vtt", key, index)) }

	if f, err := os.Open(file(trackIndex)); err == nil {
		return f, nil
	}
	lock, _ := c.locks.LoadOrStore(key, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if f, err := os.Open(file(trackIndex)); err == nil {
		return f, nil
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return nil, err
	}

	// Sigue aunque quien lo pidió se canse de esperar: al reintentar lo
	// encuentra hecho en vez de empezar otra vez.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), subtitleExtractTimeout)
	defer cancel()
	outputs := map[int]string{trackIndex: file(trackIndex)}
	for _, s := range streams {
		if IsTextSubtitle(s) {
			outputs[s.StreamIndex] = file(s.StreamIndex)
		}
	}
	err = c.extract(ctx, path, outputs)
	if err != nil && len(outputs) > 1 {
		// Alguna pista rara ha roto la pasada conjunta: solo la pedida.
		c.logger.Warn("batch subtitle extraction failed, retrying single track", "path", path, "track", trackIndex, "error", err)
		err = c.extract(ctx, path, map[int]string{trackIndex: file(trackIndex)})
	}
	if err != nil {
		return nil, err
	}
	return os.Open(file(trackIndex))
}

// subtitleExtractTimeout: de sobra para leer un fichero grande de un disco lento.
const subtitleExtractTimeout = 10 * time.Minute

// IsTextSubtitle dice si la pista se puede servir como WebVTT. Las de
// imagen (PGS, DVD) solo se ven quemadas en el vídeo.
func IsTextSubtitle(s *librarymodel.MediaStream) bool {
	return s.StreamType == "subtitle" && !IsImageSubtitleCodec(s.Codec)
}

// extractSubtitlesVTT extrae varias pistas de subtítulos de texto en UNA
// sola pasada de ffmpeg y las escribe como WebVTT en las rutas de
// `outputs` (índice absoluto del stream → fichero destino). Leer un MKV
// grande cuesta decenas de segundos en frío; con una pasada por fichero
// el resto de pistas salen gratis. Escribe en `.part` y renombra al
// acabar para que nadie sirva un VTT a medias; si ffmpeg falla no deja
// nada.
func extractSubtitlesVTT(ctx context.Context, inputPath string, outputs map[int]string) error {
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", inputPath}
	parts := make(map[string]string, len(outputs))
	for idx, out := range outputs {
		part := out + ".part"
		parts[part] = out
		args = append(args, "-map", fmt.Sprintf("0:%d", idx), "-c:s", "webvtt", "-f", "webvtt", part)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		for part := range parts {
			_ = os.Remove(part)
		}
		return fmt.Errorf("extract subtitle tracks: %s: %w", stderr.String(), err)
	}
	for part, out := range parts {
		if err := os.Rename(part, out); err != nil {
			return fmt.Errorf("extract subtitle tracks: %w", err)
		}
	}
	return nil
}
