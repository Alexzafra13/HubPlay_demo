package handlers

import (
	"io"
	"log/slog"
	"net/http"
	"strconv"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

// Subtítulos de un fichero, iguales para lo local y para un amigo.

// SubtitleTracks lista las pistas de subtítulos que acepta keep.
func SubtitleTracks(streams []*librarymodel.MediaStream, keep func(*librarymodel.MediaStream) bool) []map[string]any {
	out := []map[string]any{}
	for _, s := range streams {
		if s.StreamType != "subtitle" || !keep(s) {
			continue
		}
		out = append(out, map[string]any{
			"index":    s.StreamIndex,
			"codec":    s.Codec,
			"language": s.Language,
			"title":    s.Title,
			"forced":   s.IsForced,
			"default":  s.IsDefault,
		})
	}
	return out
}

// ServeSubtitleTrack sirve como WebVTT la pista {trackIndex} de la ruta.
// Tiene que ser un subtítulo de texto del item: con otra cosa ffmpeg
// falla y salía un 500 (PB-39).
func ServeSubtitleTrack(w http.ResponseWriter, r *http.Request, cache *stream.SubtitleCache, repo MediaStreamRepository, item *librarymodel.Item, logger *slog.Logger) {
	raw := RequireParam(w, r, "trackIndex")
	if raw == "" {
		return
	}
	index, err := strconv.Atoi(raw)
	if err != nil || index < 0 {
		RespondError(w, r, http.StatusBadRequest, "INVALID_TRACK", "track index must be a non-negative integer")
		return
	}
	if item.Path == "" {
		RespondError(w, r, http.StatusNotFound, "FILE_NOT_FOUND", "media file not available")
		return
	}
	streams, err := repo.ListByItem(r.Context(), item.ID)
	if err != nil {
		HandleServiceError(w, r, err)
		return
	}
	var track *librarymodel.MediaStream
	for _, s := range streams {
		if s.StreamIndex == index {
			track = s
		}
	}
	if track == nil || track.StreamType != "subtitle" {
		RespondError(w, r, http.StatusNotFound, "SUBTITLE_NOT_FOUND", "subtitle track not found")
		return
	}
	if !stream.IsTextSubtitle(track) {
		RespondError(w, r, http.StatusBadRequest, "SUBTITLE_NOT_TEXT", "image-based subtitle cannot be served as WebVTT")
		return
	}

	vtt, err := cache.Track(r.Context(), item.Path, streams, index)
	if err != nil {
		logger.Error("subtitle extraction failed", "error", err, "item_id", item.ID, "track", index)
		RespondError(w, r, http.StatusInternalServerError, "SUBTITLE_ERROR", "failed to extract subtitle")
		return
	}
	defer vtt.Close() //nolint:errcheck
	w.Header().Set("Content-Type", "text/vtt")
	w.Header().Set("Cache-Control", CacheControlDailyOpaque)
	_, _ = io.Copy(w, vtt)
}
