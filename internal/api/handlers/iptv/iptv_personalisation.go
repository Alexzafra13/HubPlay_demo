package iptvhandler

import (
	"context"
	"log/slog"
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	"hubplay/internal/event"
	iptvmodel "hubplay/internal/iptv/model"
)

// Per-user channel personalisation. The admin uploads M3U lists +
// sets the default channel order; this surface lets each user
// reorder + hide channels for their own view. All routes here are
// /me/iptv/* — user-owned, no admin gate, the caller is always
// derived from JWT claims.
//
// Routes:
//   PUT    /me/iptv/channels/order            — replace full ordering
//   PUT    /me/iptv/channels/{channelId}/visibility — toggle hidden
//   DELETE /me/iptv/channels/order            — restore admin defaults

// channelPersonaliser es el contrato mínimo para la personalización
// per-user de canales. 4 de ~50 métodos de IPTVService.
type channelPersonaliser interface {
	ReplaceChannelOrder(ctx context.Context, userID string, orderedIDs []string, hiddenIDs map[string]bool) error
	SetChannelVisibility(ctx context.Context, userID, channelID string, hidden bool) error
	ResetChannelOrder(ctx context.Context, userID string) error
	GetChannel(ctx context.Context, id string) (*iptvmodel.Channel, error)
}

type iptvPersonalisationHandler struct {
	svc    channelPersonaliser
	access handlers.LibraryAccessService
	bus    handlers.EventBusPublisher
	logger *slog.Logger
}

func (h *iptvPersonalisationHandler) publishOrderUpdated(userID string) {
	if h.bus == nil {
		return
	}
	h.bus.Publish(event.Event{
		Type: event.ChannelOrderUpdated,
		Data: map[string]any{"user_id": userID},
	})
}

// ReplaceChannelOrder guarda el orden y los ocultos del usuario: los de una
// lista entera o los de todas a la vez. Las listas de las que no venga
// ningún canal no se tocan.
func (h *iptvPersonalisationHandler) ReplaceChannelOrder(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondAppError(w, r.Context(), domain.NewUnauthorized("auth required"))
		return
	}
	var req channelOrderRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	ordered, hidden := req.channels()
	if err := h.svc.ReplaceChannelOrder(r.Context(), claims.UserID, ordered, hidden); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.publishOrderUpdated(claims.UserID)
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

type meIPTVVisibilityRequest struct {
	Hidden bool `json:"hidden"`
}

// SetChannelVisibility is the per-channel "hide / show" toggle. Used
// by the inline button on the channel list when the user wants to
// hide a single channel without opening the full personalisation panel.
func (h *iptvPersonalisationHandler) SetChannelVisibility(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondAppError(w, r.Context(), domain.NewUnauthorized("auth required"))
		return
	}
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	var req meIPTVVisibilityRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	// Defence-in-depth: confirm the user actually has access to the
	// channel's library before persisting their override. Otherwise
	// the personalisation table could grow rows for channels the
	// user couldn't even see — minor data integrity issue, but the
	// check is one DB hit.
	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	if err := h.svc.SetChannelVisibility(r.Context(), claims.UserID, channelID, req.Hidden); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.publishOrderUpdated(claims.UserID)
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ResetChannelOrder wipes the user's overrides, restoring the admin
// defaults for ordering and visibility.
func (h *iptvPersonalisationHandler) ResetChannelOrder(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondAppError(w, r.Context(), domain.NewUnauthorized("auth required"))
		return
	}
	if err := h.svc.ResetChannelOrder(r.Context(), claims.UserID); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.publishOrderUpdated(claims.UserID)
	handlers.RespondData(w, http.StatusOK, map[string]any{"status": "ok"})
}
