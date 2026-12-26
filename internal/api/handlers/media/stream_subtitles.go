package media

import (
	"net/http"

	"hubplay/internal/api/handlers"
	librarymodel "hubplay/internal/library/model"
)

// Subtitles lista las pistas de subtítulos del item. Las de imagen
// también: el reproductor puede pedir que se quemen en el vídeo.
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
	handlers.RespondData(w, http.StatusOK,
		handlers.SubtitleTracks(mediaStreams, func(*librarymodel.MediaStream) bool { return true }))
}

// SubtitleTrack sirve una pista de subtítulos embebida como WebVTT.
func (h *StreamHandler) SubtitleTrack(w http.ResponseWriter, r *http.Request) {
	longResponse(w) // extraer de un fichero grande en frío puede pasar de 30 s
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	handlers.ServeSubtitleTrack(w, r, h.subtitles, h.streams, item, h.logger)
}
