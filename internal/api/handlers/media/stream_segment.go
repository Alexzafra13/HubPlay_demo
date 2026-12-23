package media

import (
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/stream"
)

// Segment sirve un segmento HLS de la sesión del usuario (ver
// handlers.ServeSegment).
func (h *StreamHandler) Segment(w http.ResponseWriter, r *http.Request) {
	longResponse(w)
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}
	segmentFile := handlers.RequireParam(w, r, "segment")
	if segmentFile == "" {
		return
	}
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	if !handlers.ValidSegmentName(segmentFile) {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "invalid segment filename")
		return
	}

	audio, subtitle := trackSelection(r)
	caps := stream.CapabilitiesFromRequest(r)
	capsKey := r.URL.Query().Get(capsParam)
	if capsKey == "" {
		capsKey = caps.Key()
	}
	shared := isShared(r)
	owner := claims.UserID
	if shared {
		owner = stream.SharedOwner
	}
	key := stream.SessionKey(owner, itemID, quality, audio, subtitle, capsKey)
	ms, ok := h.manager.GetSession(key)
	// En una compartida, que exista no prueba que este usuario pueda verla.
	if !ok || shared && !h.manager.Watching(key, claims.UserID, claims.SessionID) {
		ms = h.resumeSession(w, r, stream.StartSessionRequest{
			UserID:           claims.UserID,
			ItemID:           itemID,
			ProfileName:      quality,
			Caps:             caps,
			AudioStreamIndex: audio,
			BurnSubIndex:     subtitle,
			Viewer:           claims.SessionID,
			Shared:           shared,
		}, segmentFile)
		if ms == nil {
			return
		}
		key = ms.ID
	}

	handlers.ServeSegment(w, r, h.manager, h.logger, key, ms, segmentFile)
}

// resumeSession recrea una sesión que se cerró por inactividad durante una
// pausa larga. Con manifest VOD el player no vuelve a pedir la playlist: sin
// esto, al reanudar todo daba SESSION_NOT_FOUND. nil = respuesta ya escrita.
func (h *StreamHandler) resumeSession(w http.ResponseWriter, r *http.Request, req stream.StartSessionRequest, segmentFile string) *stream.ManagedSession {
	segIdx, ok := handlers.SegmentNumber(segmentFile)
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "SESSION_NOT_FOUND", "no active transcode session")
		return nil
	}
	// La sesión era la prueba de acceso: sin ella, se comprueba otra vez.
	if h.loadItem(w, r) == nil {
		return nil
	}

	req.StartTime = float64(segIdx) * handlers.SegmentDurationSeconds
	ms, err := h.manager.StartSession(r.Context(), req)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return nil
	}
	h.logger.Info("stream session resumed after idle cleanup", "item_id", req.ItemID, "segment", segIdx)
	return ms
}
