package iptvhandler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	iptvmodel "hubplay/internal/iptv/model"
)

// Schedule returns EPG schedule for a channel.
func (h *iptvChannelHandler) Schedule(w http.ResponseWriter, r *http.Request) {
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

	from, to := parseTimeRange(r)

	programs, err := h.svc.GetSchedule(r.Context(), channelID, from, to)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	handlers.RespondData(w, http.StatusOK, toProgramDTOs(programs))
}

// onAirSample: con unos pocos canales basta para los destacados de la web.
const onAirSample = 6

// OnAir dice cuántos canales del usuario tienen programa ahora mismo, y los
// primeros. Es lo que la web enseña sin tener que pedir la guía de todos.
func (h *iptvChannelHandler) OnAir(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondAppError(w, r.Context(), domain.NewUnauthorized("auth required"))
		return
	}
	channels, err := h.svc.ChannelsOnAir(r.Context(), claims.UserID, libraryAccess(r, h.access, h.logger))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	ids := make([]string, 0, onAirSample)
	for _, ch := range channels[:min(len(channels), onAirSample)] {
		ids = append(ids, ch.ID)
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"count": len(channels), "channel_ids": ids})
}

// bulkScheduleMaxChannels caps how many channels a single request may
// ask about. Keeps a single bad/mistaken POST from pinning a SQLite
// connection while we iterate thousands of IN() chunks. The cap is
// generous enough that a whole country's EPG fits in one round-trip.
const bulkScheduleMaxChannels = 5000

// bulkScheduleRequest is the POST body for the bulk schedule endpoint.
// Times use the same "hours relative to now" convention as the GET
// variant (handled by parseBulkTimeRange) so both shapes are
// interchangeable.
type bulkScheduleRequest struct {
	Channels []string `json:"channels"`
	From     string   `json:"from,omitempty"`
	To       string   `json:"to,omitempty"`
}

// BulkSchedule returns EPG for multiple channels at once.
//
// Accepts both GET (?channels=a,b,c) and POST (JSON body). POST is the
// preferred transport: a library with ~250 channels already produces a
// query string big enough to trip a 414 at common nginx defaults, so
// the React client always POSTs. GET stays supported for curl/ad-hoc
// debugging on small libraries.
//
// Each channel is filtered individually through the ACL — inaccessible
// channels are dropped silently (no error) so a single restricted channel
// doesn't poison a bulk call for an otherwise-authorised user.
func (h *iptvChannelHandler) BulkSchedule(w http.ResponseWriter, r *http.Request) {
	bq, ok := h.parseBulkScheduleRequest(w, r)
	if !ok {
		return
	}

	libraries, err := h.svc.ChannelLibraries(r.Context(), bq.ChannelIDs)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	canAccess := libraryAccess(r, h.access, h.logger)
	allowed := make([]string, 0, len(libraries))
	for id, libraryID := range libraries {
		if canAccess(libraryID) {
			allowed = append(allowed, id)
		}
	}
	if len(allowed) == 0 {
		handlers.RespondData(w, http.StatusOK, map[string]any{})
		return
	}

	schedules, err := h.svc.GetBulkSchedule(r.Context(), allowed, bq.From, bq.To)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	result := make(map[string][]programDTO, len(schedules))
	for chID, programs := range schedules {
		result[chID] = toProgramDTOs(programs)
	}

	handlers.RespondData(w, http.StatusOK, result)
}

// bulkScheduleQuery agrupa los parámetros parseados de una petición
// de schedule bulk (GET query o POST JSON body).
type bulkScheduleQuery struct {
	ChannelIDs []string
	From       time.Time
	To         time.Time
}

// parseBulkScheduleRequest normaliza los dos transportes (GET query,
// POST JSON body) en un bulkScheduleQuery. En error escribe la
// respuesta y devuelve ok=false; el caller debe salir.
func (h *iptvChannelHandler) parseBulkScheduleRequest(w http.ResponseWriter, r *http.Request) (bulkScheduleQuery, bool) {
	if r.Method == http.MethodPost {
		// Body cap a 1 MiB — suficiente para 5k UUIDs de canal.
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		defer r.Body.Close() //nolint:errcheck

		var body bulkScheduleRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
			return bulkScheduleQuery{}, false
		}
		if len(body.Channels) == 0 {
			handlers.RespondError(w, r, http.StatusBadRequest, "MISSING_CHANNELS", "channels field required")
			return bulkScheduleQuery{}, false
		}
		if len(body.Channels) > bulkScheduleMaxChannels {
			handlers.RespondError(w, r, http.StatusBadRequest, "TOO_MANY_CHANNELS",
				fmt.Sprintf("at most %d channels per request", bulkScheduleMaxChannels))
			return bulkScheduleQuery{}, false
		}
		from, to := parseBulkTimeRange(body.From, body.To)
		return bulkScheduleQuery{ChannelIDs: body.Channels, From: from, To: to}, true
	}

	// GET fallback para curl / listas pequeñas.
	raw := r.URL.Query().Get("channels")
	if raw == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "MISSING_CHANNELS", "channels parameter required")
		return bulkScheduleQuery{}, false
	}
	ids := strings.Split(raw, ",")
	if len(ids) > bulkScheduleMaxChannels {
		handlers.RespondError(w, r, http.StatusBadRequest, "TOO_MANY_CHANNELS",
			fmt.Sprintf("at most %d channels per request", bulkScheduleMaxChannels))
		return bulkScheduleQuery{}, false
	}
	from, to := parseTimeRange(r)
	return bulkScheduleQuery{ChannelIDs: ids, From: from, To: to}, true
}

func parseTimeRange(r *http.Request) (time.Time, time.Time) {
	return parseBulkTimeRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
}

// parseBulkTimeRange resolves the optional `from`/`to` params shared by
// the GET and POST variants of the schedule endpoints. Accepts either
// RFC3339 timestamps ("2026-04-24T12:00:00Z") or bare integers
// interpreted as hours (`from=6` → 6h ago, `to=12` → 12h from now).
// Empty values fall back to the default ±window.
func parseBulkTimeRange(fromRaw, toRaw string) (time.Time, time.Time) {
	now := time.Now()
	from := now.Add(-2 * time.Hour) // default: 2h ago
	to := now.Add(24 * time.Hour)   // default: 24h from now

	if fromRaw != "" {
		if t, err := time.Parse(time.RFC3339, fromRaw); err == nil {
			from = t
		} else if hours, err := strconv.Atoi(fromRaw); err == nil {
			from = now.Add(-time.Duration(hours) * time.Hour)
		}
	}
	if toRaw != "" {
		if t, err := time.Parse(time.RFC3339, toRaw); err == nil {
			to = t
		} else if hours, err := strconv.Atoi(toRaw); err == nil {
			to = now.Add(time.Duration(hours) * time.Hour)
		}
	}

	return from, to
}

type programDTO struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	IconURL     string    `json:"icon_url"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
}

func toProgramDTOs(programs []*iptvmodel.EPGProgram) []programDTO {
	out := make([]programDTO, 0, len(programs))
	for _, p := range programs {
		out = append(out, programDTO{
			ID: p.ID, Title: p.Title, Description: p.Description, Category: p.Category,
			IconURL: p.IconURL, StartTime: p.StartTime, EndTime: p.EndTime,
		})
	}
	return out
}
