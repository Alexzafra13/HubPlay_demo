package system

import (
	"context"
	"net/http"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
)

// AddonSources: lo que el handler necesita de addons.Service.
type AddonSources interface {
	Sources(ctx context.Context) ([]addons.Source, error)
	Add(ctx context.Context, manifestURL string) (addons.Source, error)
	Remove(ctx context.Context, manifestURL string) error
}

// AddonsHandler: el campo "Añadir fuente de streaming" de Ajustes.
//
//	GET    /admin/system/addons
//	POST   /admin/system/addons                 {"manifest_url": "..."}
//	DELETE /admin/system/addons?manifest_url=...
type AddonsHandler struct{ svc AddonSources }

func NewAddonsHandler(svc AddonSources) *AddonsHandler { return &AddonsHandler{svc: svc} }

func (h *AddonsHandler) List(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Sources(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (h *AddonsHandler) Add(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ManifestURL string `json:"manifest_url"`
	}
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_BODY", err.Error())
		return
	}
	src, err := h.svc.Add(r.Context(), req.ManifestURL)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondJSON(w, http.StatusCreated, map[string]any{"data": src})
}

func (h *AddonsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Remove(r.Context(), r.URL.Query().Get("manifest_url")); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
