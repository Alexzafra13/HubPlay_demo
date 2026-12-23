package system

import (
	"context"
	"net/http"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/domain"
	"hubplay/internal/torrentstream"
)

// AddonSources: lo que el handler necesita de addons.Service.
type AddonSources interface {
	Sources(ctx context.Context) ([]addons.Source, error)
	Add(ctx context.Context, manifestURL string) (addons.Source, error)
	Remove(ctx context.Context, manifestURL string) error
	Languages() []string
	SetLanguages(ctx context.Context, langs []string) ([]string, error)
}

// TorrentSwitch: el motor para los torrents de los add-ons.
type TorrentSwitch interface {
	State() torrentstream.SwitchState
	Set(ctx context.Context, on bool) error
	SetUpload(ctx context.Context, mode string) error
}

// AddonsHandler: el campo "Añadir fuente de streaming" de Ajustes.
//
//	GET    /admin/system/addons
//	POST   /admin/system/addons                 {"manifest_url": "..."}
//	DELETE /admin/system/addons?manifest_url=...
//	GET    /admin/system/addons/torrents
//	PUT    /admin/system/addons/torrents        {"enabled": true}
//	GET    /admin/system/addons/languages
//	PUT    /admin/system/addons/languages       {"languages": ["spa"]}
type AddonsHandler struct {
	svc AddonSources
	sw  TorrentSwitch // nil: sin interruptor
}

func NewAddonsHandler(svc AddonSources, sw TorrentSwitch) *AddonsHandler {
	return &AddonsHandler{svc: svc, sw: sw}
}

type languagesResponse struct {
	Languages []string `json:"languages"` // vacío: todos
	Available []string `json:"available"`
}

// Languages: los idiomas de las fuentes que se ofrecen.
func (h *AddonsHandler) Languages(w http.ResponseWriter, r *http.Request) {
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": languagesResponse{
		Languages: h.svc.Languages(), Available: addons.SourceLanguages}})
}

// SetLanguages: solo fuentes en estos idiomas ([] = todas).
func (h *AddonsHandler) SetLanguages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Languages []string `json:"languages"`
	}
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_BODY", err.Error())
		return
	}
	got, err := h.svc.SetLanguages(r.Context(), req.Languages)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": languagesResponse{Languages: got, Available: addons.SourceLanguages}})
}

// Torrents: si el servidor ve los torrents de los add-ons.
func (h *AddonsHandler) Torrents(w http.ResponseWriter, r *http.Request) {
	if h.sw == nil {
		handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": torrentstream.SwitchState{}})
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": h.sw.State()})
}

// SetTorrents enciende o apaga el motor, sin reiniciar.
func (h *AddonsHandler) SetTorrents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool `json:"enabled"`
		// Upload: subida mientras se baja (low, medium, unlimited).
		Upload *string `json:"upload"`
	}
	if err := handlers.DecodeJSON(w, r, &req); err != nil || (req.Enabled == nil && req.Upload == nil) {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_BODY", "falta enabled o upload")
		return
	}
	if h.sw == nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_AVAILABLE", "motor torrent no disponible")
		return
	}
	if req.Upload != nil {
		if !torrentstream.ValidUpload(*req.Upload) {
			handlers.RespondError(w, r, http.StatusBadRequest, "BAD_UPLOAD", "upload: low, medium o unlimited")
			return
		}
		if err := h.sw.SetUpload(r.Context(), *req.Upload); err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		if req.Enabled == nil {
			handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": h.sw.State()})
			return
		}
	}
	if h.sw.State().Locked {
		handlers.HandleServiceError(w, r, domain.NewForbidden("Encendido en el fichero de configuración (torrent.enabled)"))
		return
	}
	if err := h.sw.Set(r.Context(), *req.Enabled); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": h.sw.State()})
}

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
