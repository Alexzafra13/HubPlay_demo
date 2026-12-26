// Channel health + manual EPG override endpoints.
//
//   GET   /api/v1/libraries/{id}/channels/without-epg   (auth + ACL)
//   PATCH /api/v1/channels/{channelId}                  (admin)
//   GET   /api/v1/libraries/{id}/channels/unhealthy     (auth + ACL)
//   POST  /api/v1/channels/{channelId}/reset-health     (admin)
//   POST  /api/v1/channels/{channelId}/disable          (admin)
//   POST  /api/v1/channels/{channelId}/enable           (admin)
//
// Read paths are gated by the same per-library ACL as the channel
// list. Write paths are admin-only at the route level (router.go).

package iptvhandler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/api/handlers"
	iptvmodel "hubplay/internal/iptv/model"
)

// channelHealthOps es el contrato mínimo para los endpoints de salud
// de canales. 7 de ~50 métodos de IPTVService.
type channelHealthOps interface {
	GetChannel(ctx context.Context, id string) (*iptvmodel.Channel, error)
	ListChannelsWithoutEPG(ctx context.Context, libraryID string) ([]*iptvmodel.Channel, error)
	SetChannelTvgID(ctx context.Context, channelID, tvgID string) error
	ChannelHealthSummary(ctx context.Context, libraryID string) (iptvmodel.ChannelHealthSummary, error)
	ListUnhealthyChannels(ctx context.Context, libraryID string, threshold int) ([]*iptvmodel.Channel, error)
	ResetChannelHealth(ctx context.Context, channelID string) error
	SetChannelActive(ctx context.Context, id string, active bool) error
}

type iptvHealthHandler struct {
	svc    channelHealthOps
	access handlers.LibraryAccessService
	audit  handlers.AuditEmitter
	logger *slog.Logger
}

func (h *iptvHealthHandler) auditEmit() handlers.AuditEmitter {
	if h.audit != nil {
		return h.audit
	}
	return handlers.NoopAudit{}
}

// ── Channels without EPG ─────────────────────────────────────────
//
// The list endpoint flags channels that no XMLTV source matched for
// the next ~24h. The PATCH lets the admin fix the mismatch by
// correcting tvg_id by hand; the override persists across M3U
// refreshes via the channel_overrides table.

// ListChannelsWithoutEPG returns active channels with no programmes
// in the default guide window.
func (h *iptvHealthHandler) ListChannelsWithoutEPG(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, libraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	channels, err := h.svc.ListChannelsWithoutEPG(r.Context(), libraryID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(channels))
	for _, ch := range channels {
		out = append(out, channelWithoutEPGDTO(ch))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

type patchChannelRequest struct {
	TvgID *string `json:"tvg_id,omitempty"` // pointer so missing != empty
}

// PatchChannel accepts admin edits to a single channel. Currently
// only `tvg_id` is mutable — other fields are derived from the M3U
// and would be wiped on the next refresh anyway.
//
// A nil TvgID means "field not present in request" (leave alone);
// an explicit "" means "clear tvg_id AND the persistent override".
func (h *iptvHealthHandler) PatchChannel(w http.ResponseWriter, r *http.Request) {
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}

	var body patchChannelRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}

	if body.TvgID != nil {
		if err := h.svc.SetChannelTvgID(r.Context(), channelID, strings.TrimSpace(*body.TvgID)); err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
	}

	// Return the post-edit channel so the UI can skip a follow-up GET.
	updated, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, channelWithoutEPGDTO(updated))
}

// channelWithoutEPGDTO shapes the row so the UI gets the minimum
// needed to render "canal sin guía": identity + current tvg_id +
// the display-name variants that might help the admin pick the
// right override value.
func channelWithoutEPGDTO(ch *iptvmodel.Channel) map[string]any {
	return map[string]any{
		"id":         ch.ID,
		"library_id": ch.LibraryID,
		"name":       ch.Name,
		"number":     ch.Number,
		"group_name": ch.GroupName,
		"logo_url":   ch.LogoURL,
		"tvg_id":     ch.TvgID,
		"is_active":  ch.IsActive,
	}
}

// ── Channel health endpoints ─────────────────────────────────────

// ChannelHealthSummary returns the lightweight projection the admin
// Bibliotecas panel needs on first paint: total active channels,
// unhealthy count, and channels-without-EPG count for one library.
//
// Replaces the previous pattern of calling /channels/unhealthy +
// /channels/without-epg just to read .length on the response — those
// endpoints can return hundreds of KB on real catalogues, and the
// Bibliotecas page mounts the panel for every livetv library at once,
// so the parallel waterfall noticeably froze the browser on first
// load. This single small response (~80 bytes) replaces all that
// chatter; the heavy lists only load when the operator clicks into
// the matching tab.
func (h *iptvHealthHandler) ChannelHealthSummary(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, libraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	sum, err := h.svc.ChannelHealthSummary(r.Context(), libraryID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"total_channels":    sum.TotalChannels,
			"unhealthy_count":   sum.UnhealthyCount,
			"without_epg_count": sum.WithoutEPGCount,
		},
	})
}

// ListUnhealthyChannels returns channels whose probe-failure count is
// above the threshold. Optional `?threshold=N` query param; default
// is the repo constant.
func (h *iptvHealthHandler) ListUnhealthyChannels(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, libraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	threshold := 0 // 0 = let repo pick its default
	if v := r.URL.Query().Get("threshold"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			threshold = n
		}
	}
	channels, err := h.svc.ListUnhealthyChannels(r.Context(), libraryID, threshold)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	out := make([]channelHealthDTO, 0, len(channels))
	for _, ch := range channels {
		out = append(out, toChannelHealthDTO(ch))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// ResetChannelHealth clears the failure counter so the channel is
// visible again in the user list. Doesn't probe — the operator is
// asserting the channel works.
func (h *iptvHealthHandler) ResetChannelHealth(w http.ResponseWriter, r *http.Request) {
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	if err := h.svc.ResetChannelHealth(r.Context(), channelID); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DisableChannel permanently hides a channel from the user list by
// flipping is_active. Idempotent.
func (h *iptvHealthHandler) DisableChannel(w http.ResponseWriter, r *http.Request) {
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	if err := h.svc.SetChannelActive(r.Context(), channelID, false); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogChannelDisabled(r.Context(), r, channelID)
	w.WriteHeader(http.StatusNoContent)
}

// EnableChannel is the mirror image — lets the admin re-enable a
// channel that was manually disabled.
func (h *iptvHealthHandler) EnableChannel(w http.ResponseWriter, r *http.Request) {
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	if err := h.svc.SetChannelActive(r.Context(), channelID, true); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogChannelEnabled(r.Context(), r, channelID)
	w.WriteHeader(http.StatusNoContent)
}

// channelHealthDTO es un canal con sus comprobaciones, para que la web lo
// pinte con la misma ChannelCard. Lleva stream_url: "Apagados" deja probarlo.
type channelHealthDTO struct {
	channelDTO
	LastProbeAt         *time.Time `json:"last_probe_at"`
	LastProbeStatus     string     `json:"last_probe_status"`
	LastProbeError      string     `json:"last_probe_error"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
}

func toChannelHealthDTO(ch *iptvmodel.Channel) channelHealthDTO {
	dto := channelHealthDTO{
		channelDTO:          toChannelDTO(ch, "/api/v1/channels/"+ch.ID+"/stream"),
		LastProbeStatus:     ch.LastProbeStatus,
		LastProbeError:      ch.LastProbeError,
		ConsecutiveFailures: ch.ConsecutiveFailures,
	}
	if !ch.LastProbeAt.IsZero() {
		dto.LastProbeAt = &ch.LastProbeAt
	}
	return dto
}
