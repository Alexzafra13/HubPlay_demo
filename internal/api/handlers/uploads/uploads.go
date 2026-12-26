package uploads

import (
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
)

// UploadsHandler: el historial de subidas de cada uno. El protocolo tus lo
// sirve internal/upload y el progreso va por /events.
type UploadsHandler struct {
	audit handlers.UploadAudit
}

func NewUploadsHandler(audit handlers.UploadAudit) *UploadsHandler {
	return &UploadsHandler{audit: audit}
}

// ListMine devuelve las últimas N filas de audit del usuario que
// autenticó. limit default 50, cap 200 — el cliente paginará pidiendo
// más explícitamente cuando lo necesite.
func (h *UploadsHandler) ListMine(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication required")
		return
	}

	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}

	rows, err := h.audit.ListByUser(r.Context(), claims.UserID, limit)
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "AUDIT_QUERY_FAILED", err.Error())
		return
	}

	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		savedAs := "" // la ruta entera es cosa del servidor
		if row.FinalPath != "" {
			savedAs = filepath.Base(row.FinalPath)
		}
		out = append(out, map[string]any{
			"id":            row.ID,
			"library_id":    row.LibraryID,
			"original_name": row.OriginalName,
			"saved_as":      savedAs,
			"bytes":         row.Bytes,
			"mime_detected": row.MimeDetected,
			"outcome":       row.Outcome,
			"error_message": row.ErrorMessage,
			"started_at":    row.StartedAt.Format(time.RFC3339),
			"finished_at":   row.FinishedAt.Format(time.RFC3339),
			"duration_ms":   row.DurationMs,
		})
	}
	handlers.RespondData(w, http.StatusOK, out)
}
