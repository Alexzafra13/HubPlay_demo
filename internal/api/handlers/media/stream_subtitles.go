package media

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"hubplay/internal/api/handlers"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

// WithSubtitleCache guarda en `dir` los WebVTT extraídos. Al primer fallo
// se extraen todas las pistas de texto del fichero en una pasada (leer un
// MKV de 10 GB en frío cuesta ~40 s). La clave incluye tamaño y fecha del
// fichero, así que si cambia se vuelve a extraer.
func (h *StreamHandler) WithSubtitleCache(dir string) *StreamHandler {
	if dir == "" {
		return h
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.logger.Warn("subtitle cache disabled: cannot create dir", "dir", dir, "error", err)
		return h
	}
	h.subtitleCacheDir = dir
	if h.extractSubtitles == nil {
		h.extractSubtitles = stream.ExtractSubtitlesVTT
	}
	return h
}

// Subtitles lista las pistas de subtítulos del item.
func (h *StreamHandler) Subtitles(w http.ResponseWriter, r *http.Request) {
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	mediaStreams, err := h.streams.ListByItem(r.Context(), item.ID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	var subs []map[string]any
	for _, s := range mediaStreams {
		if s.StreamType != "subtitle" {
			continue
		}
		subs = append(subs, map[string]any{
			"index":    s.StreamIndex,
			"codec":    s.Codec,
			"language": s.Language,
			"title":    s.Title,
			"forced":   s.IsForced,
			"default":  s.IsDefault,
		})
	}

	handlers.RespondData(w, http.StatusOK, subs)
}

// SubtitleTrack sirve una pista de subtítulos embebida como WebVTT.
func (h *StreamHandler) SubtitleTrack(w http.ResponseWriter, r *http.Request) {
	// Extraer de un fichero grande en frío puede pasar de 30 s.
	longResponse(w)
	trackRaw := handlers.RequireParam(w, r, "trackIndex")
	if trackRaw == "" {
		return
	}
	trackIndex, err := strconv.Atoi(trackRaw)
	if err != nil || trackIndex < 0 {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_TRACK", "track index must be a non-negative integer")
		return
	}
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	if item.Path == "" {
		handlers.RespondError(w, r, http.StatusNotFound, "FILE_NOT_FOUND", "media file not available")
		return
	}

	// La pista tiene que ser un subtítulo de texto del item: un índice de
	// vídeo/audio o un PGS/DVDSUB hacía fallar a ffmpeg y salía un 500
	// (PB-39).
	mediaStreams, err := h.streams.ListByItem(r.Context(), item.ID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	track := findStream(mediaStreams, trackIndex)
	if track == nil || track.StreamType != "subtitle" {
		handlers.RespondError(w, r, http.StatusNotFound, "SUBTITLE_NOT_FOUND", "subtitle track not found")
		return
	}
	if stream.IsImageSubtitleCodec(track.Codec) {
		handlers.RespondError(w, r, http.StatusBadRequest, "SUBTITLE_NOT_TEXT", "image-based subtitle cannot be served as WebVTT")
		return
	}

	vttData, err := h.subtitleVTT(r.Context(), item, mediaStreams, trackIndex)
	if err != nil {
		h.logger.Error("subtitle extraction failed", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "SUBTITLE_ERROR", "failed to extract subtitle")
		return
	}
	defer vttData.Close()

	w.Header().Set("Content-Type", "text/vtt")
	w.Header().Set("Cache-Control", handlers.CacheControlDailyOpaque)
	_, _ = io.Copy(w, vttData)
}

// subtitleVTT devuelve el WebVTT de la pista `trackIndex` del item: de
// la caché si está, y si no lo extrae (todas las pistas de texto del
// fichero de golpe cuando hay caché, solo la pedida cuando no).
func (h *StreamHandler) subtitleVTT(ctx context.Context, item *librarymodel.Item, mediaStreams []*librarymodel.MediaStream, trackIndex int) (io.ReadCloser, error) {
	if h.subtitleCacheDir == "" {
		data, err := stream.ExtractSubtitleVTT(ctx, item.Path, trackIndex)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(data), nil
	}

	info, err := os.Stat(item.Path)
	if err != nil {
		return nil, err
	}
	key := subtitleCacheKey(item.Path, info)
	cached := h.subtitleCachePath(key, trackIndex)
	if f, err := os.Open(cached); err == nil {
		return f, nil
	}

	lock, _ := h.subtitleLocks.LoadOrStore(key, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if f, err := os.Open(cached); err == nil {
		return f, nil
	}

	outputs := map[int]string{trackIndex: cached}
	for _, s := range mediaStreams {
		if s.StreamType == "subtitle" && !stream.IsImageSubtitleCodec(s.Codec) {
			outputs[s.StreamIndex] = h.subtitleCachePath(key, s.StreamIndex)
		}
	}
	if err := h.extractSubtitles(ctx, item.Path, outputs); err != nil {
		if len(outputs) == 1 {
			return nil, err
		}
		// Alguna pista rara ha roto la pasada conjunta: solo la pedida.
		h.logger.Warn("batch subtitle extraction failed, retrying single track",
			"item_id", item.ID, "track", trackIndex, "error", err)
		if err := h.extractSubtitles(ctx, item.Path, map[int]string{trackIndex: cached}); err != nil {
			return nil, err
		}
	}
	return os.Open(cached)
}

// findStream busca la pista por su índice absoluto en el fichero.
func findStream(streams []*librarymodel.MediaStream, index int) *librarymodel.MediaStream {
	for _, s := range streams {
		if s.StreamIndex == index {
			return s
		}
	}
	return nil
}

func (h *StreamHandler) subtitleCachePath(key string, trackIndex int) string {
	return filepath.Join(h.subtitleCacheDir, fmt.Sprintf("%s-%d.vtt", key, trackIndex))
}

// subtitleCacheKey identifica el fichero de origen por ruta, tamaño y
// mtime: si cambia (re-mux, otra versión) la entrada anterior deja de
// encontrarse y se vuelve a extraer.
func subtitleCacheKey(path string, info os.FileInfo) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())))
	return hex.EncodeToString(sum[:])
}
