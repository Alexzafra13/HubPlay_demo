package iptvhandler

import (
	"context"
	"log/slog"
	"net/http"
	"slices"

	"hubplay/internal/api/handlers"
	"hubplay/internal/iptv"
	iptvmodel "hubplay/internal/iptv/model"
)

// adminChannelOrderManager es el contrato mínimo para la curación
// admin de orden de canales.
type adminChannelOrderManager interface {
	GetChannelsForLibraryAdmin(ctx context.Context, libraryID string) ([]*iptvmodel.Channel, []iptvmodel.LibraryChannelOrderEntry, error)
	ReplaceLibraryChannelOrder(ctx context.Context, libraryID string, orderedIDs []string, hiddenIDs map[string]bool) error
	SetLibraryChannelVisibility(ctx context.Context, libraryID, channelID string, hidden bool) error
	ResetLibraryChannelOrder(ctx context.Context, libraryID string) error
	PreviewChannelOrderPresets(ctx context.Context, libraryID string) ([]iptv.ChannelPresetResult, error)
	ApplyChannelOrderPreset(ctx context.Context, libraryID, code string) (iptv.ChannelPresetResult, error)
	GetAllChannelsForAdmin(ctx context.Context) ([]*iptvmodel.Channel, map[string]bool, error)
	ReplaceAllChannelsOrder(ctx context.Context, orderedIDs []string, hiddenIDs map[string]bool) error
	ResetAllChannelsOrder(ctx context.Context) error
}

type iptvAdminOrderHandler struct {
	svc    adminChannelOrderManager
	logger *slog.Logger
}

type channelOrderRequest struct {
	OrderedChannelIDs []string `json:"ordered_channel_ids"`
	HiddenChannelIDs  []string `json:"hidden_channel_ids"`
}

// channels da todos los canales en orden y cuáles van ocultos. Los que solo
// vienen como ocultos van al final.
func (req channelOrderRequest) channels() ([]string, map[string]bool) {
	hidden := make(map[string]bool, len(req.HiddenChannelIDs))
	for _, id := range req.HiddenChannelIDs {
		hidden[id] = true
	}
	all := slices.Clone(req.OrderedChannelIDs)
	ordered := make(map[string]bool, len(all))
	for _, id := range all {
		ordered[id] = true
	}
	for _, id := range req.HiddenChannelIDs {
		if !ordered[id] {
			ordered[id] = true
			all = append(all, id)
		}
	}
	return all, hidden
}

// ReplaceLibraryChannelOrder accepts the full reordered + hidden
// list and persists it in one transaction. Same shape as the
// per-user endpoint so the frontend can reuse its serialisation
// code.
func (h *iptvAdminOrderHandler) ReplaceLibraryChannelOrder(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	var req channelOrderRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	ordered, hidden := req.channels()
	if err := h.svc.ReplaceLibraryChannelOrder(r.Context(), libraryID, ordered, hidden); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

type libraryChannelVisibilityRequest struct {
	Hidden bool `json:"hidden"`
}

// SetLibraryChannelVisibility flips a single channel's hidden
// state at the admin level. Surgical edit for the eye toggle on
// each row of the curation panel — avoids re-uploading the full
// reordered list when the admin just wants to hide one channel.
func (h *iptvAdminOrderHandler) SetLibraryChannelVisibility(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	var req libraryChannelVisibilityRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if err := h.svc.SetLibraryChannelVisibility(r.Context(), libraryID, channelID, req.Hidden); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ResetLibraryChannelOrder wipes the admin overlay for a library,
// restoring the order + visibility from the M3U import.
func (h *iptvAdminOrderHandler) ResetLibraryChannelOrder(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	if err := h.svc.ResetLibraryChannelOrder(r.Context(), libraryID); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ListLibraryChannelsAdmin returns every channel for a library with
// the admin overlay applied (position + hidden marker), including
// admin-hidden rows so the curation panel can render the eye-off
// toggle next to them. Distinct from the user-facing ListChannels
// because admins curating need to see what they hid in order to
// un-hide it, but downstream users must NOT (hard constraint).
func (h *iptvAdminOrderHandler) ListLibraryChannelsAdmin(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	channels, rows, err := h.svc.GetChannelsForLibraryAdmin(r.Context(), libraryID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	hidden := make(map[string]bool, len(rows))
	for _, o := range rows {
		if o.Hidden {
			hidden[o.ChannelID] = true
		}
	}
	handlers.RespondData(w, http.StatusOK, adminChannelList(channels, hidden))
}

func adminChannelList(channels []*iptvmodel.Channel, hidden map[string]bool) []map[string]any {
	result := make([]map[string]any, 0, len(channels))
	for _, ch := range channels {
		dto := toChannelDTO(ch, "/api/v1/channels/"+ch.ID+"/stream")
		out := map[string]any{
			"id":         dto.ID,
			"library_id": dto.LibraryID,
			"name":       dto.Name,
			"number":     dto.Number,
			"group_name": dto.GroupName,
			"category":   dto.Category,
			"logo_url":   dto.LogoURL,
			// Same deterministic placeholder the user-facing list
			// sends; without it the curation panel showed "?" for
			// every channel whose logo URL fails to load.
			"logo_initials": dto.LogoInitials,
			"logo_bg":       dto.LogoBg,
			"logo_fg":       dto.LogoFg,
			"is_active":     dto.IsActive,
			"hidden":        hidden[ch.ID],
		}
		result = append(result, out)
	}
	return result
}

// ListAllChannelsAdmin, ReplaceAllChannelsOrder y ResetAllChannelsOrder son
// lo mismo que las de una biblioteca, con todas las listas a la vez.
func (h *iptvAdminOrderHandler) ListAllChannelsAdmin(w http.ResponseWriter, r *http.Request) {
	channels, hidden, err := h.svc.GetAllChannelsForAdmin(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, adminChannelList(channels, hidden))
}

func (h *iptvAdminOrderHandler) ReplaceAllChannelsOrder(w http.ResponseWriter, r *http.Request) {
	var req channelOrderRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	ordered, hidden := req.channels()
	if err := h.svc.ReplaceAllChannelsOrder(r.Context(), ordered, hidden); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *iptvAdminOrderHandler) ResetAllChannelsOrder(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.ResetAllChannelsOrder(r.Context()); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ListChannelOrderPresets returns every built-in country preset with
// how many of its slots this library's channels fill, so the panel can
// pre-select the best fit for the playlist (any country/language).
func (h *iptvAdminOrderHandler) ListChannelOrderPresets(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	presets, err := h.svc.PreviewChannelOrderPresets(r.Context(), libraryID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, presets)
}

type applyChannelOrderPresetRequest struct {
	Preset string `json:"preset"`
}

// ApplyChannelOrderPreset rewrites the admin order with a country
// preset (La 1 -> 1, La 2 -> 2...). Hidden channels stay hidden.
func (h *iptvAdminOrderHandler) ApplyChannelOrderPreset(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	var req applyChannelOrderPresetRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	res, err := h.svc.ApplyChannelOrderPreset(r.Context(), libraryID, req.Preset)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, res)
}
