package media

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/library"
)

// TrashService es la papelera de películas (*library.Trash).
type TrashService interface {
	Delete(ctx context.Context, itemID string) (*library.TrashEntry, error)
	List(ctx context.Context) ([]*library.TrashEntry, error)
	Restore(ctx context.Context, entryID string) (*library.TrashEntry, error)
}

// TrashHandler: borrar una película y recuperarla. Solo administradores.
type TrashHandler struct {
	trash  TrashService
	audit  handlers.AuditEmitter
	logger *slog.Logger
}

func NewTrashHandler(trash TrashService, audit handlers.AuditEmitter, logger *slog.Logger) *TrashHandler {
	if audit == nil {
		audit = handlers.NoopAudit{}
	}
	return &TrashHandler{trash: trash, audit: audit, logger: logger}
}

type trashEntryDTO struct {
	ID        string    `json:"id"`
	ItemID    string    `json:"item_id"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`
	PurgeAt   time.Time `json:"purge_at"`
}

func toTrashDTO(e *library.TrashEntry) trashEntryDTO {
	return trashEntryDTO{
		ID: e.ID, ItemID: e.ItemID, Title: e.Title, Path: e.Path, Size: e.Size,
		DeletedAt: e.DeletedAt, PurgeAt: e.PurgeAt(),
	}
}

// Delete manda la película a la papelera.
//
// DELETE /items/{id}
func (h *TrashHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	entry, err := h.trash.Delete(r.Context(), id)
	if err != nil {
		h.logger.Warn("delete movie failed", "id", id, "error", err)
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.audit.LogItemTrashed(r.Context(), r, entry.ItemID, entry.Title)
	handlers.RespondData(w, http.StatusOK, toTrashDTO(entry))
}

// List: GET /trash
func (h *TrashHandler) List(w http.ResponseWriter, r *http.Request) {
	entries, err := h.trash.List(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	out := make([]trashEntryDTO, 0, len(entries))
	for _, e := range entries {
		out = append(out, toTrashDTO(e))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// Restore: POST /trash/{id}/restore
func (h *TrashHandler) Restore(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	entry, err := h.trash.Restore(r.Context(), id)
	if err != nil {
		h.logger.Warn("restore movie failed", "entry", id, "error", err)
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.audit.LogItemRestored(r.Context(), r, entry.ItemID, entry.Title)
	handlers.RespondData(w, http.StatusOK, toTrashDTO(entry))
}
