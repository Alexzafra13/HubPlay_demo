package admin

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/nowplaying"
	"hubplay/internal/stream"
)

type adminUserLookup interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
}

type adminStreamsItemLookup interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Item, error)
}

type adminStreamsPosters interface {
	GetPrimaryURLs(ctx context.Context, itemIDs []string) (map[string]map[string]librarymodel.PrimaryImageRef, error)
}

type adminStreamsChannels interface {
	GetChannel(ctx context.Context, id string) (*iptvmodel.Channel, error)
}

// adminStreamsTranscoder: los canales que se recodifican van aparte del
// gestor de streaming.
type adminStreamsTranscoder interface {
	Reencoding(channelID string) bool
}

// AdminStreamsDeps: todo es opcional menos Manager y Logger; lo que falte se
// queda sin rellenar en la respuesta.
type AdminStreamsDeps struct {
	Manager  *stream.Manager
	Playing  *nowplaying.Tracker
	Users    adminUserLookup
	Items    adminStreamsItemLookup
	Posters  adminStreamsPosters
	Channels adminStreamsChannels
	Transmux adminStreamsTranscoder
	Logger   *slog.Logger
}

// AdminStreamsHandler es "Reproduciendo ahora": quién está viendo qué, y el
// botón de cortar. Junta las sesiones de ffmpeg con lo que apunta nowplaying.
type AdminStreamsHandler struct {
	AdminStreamsDeps
}

func NewAdminStreamsHandler(deps AdminStreamsDeps) *AdminStreamsHandler {
	deps.Logger = deps.Logger.With("module", "admin-streams-handler")
	return &AdminStreamsHandler{AdminStreamsDeps: deps}
}

// adminSessionDTO es una fila del panel. Si la persona o el título ya no
// existen salen solo los ids: una sesión huérfana se tiene que poder cortar.
type adminSessionDTO struct {
	// SessionID vacío: no hay proceso que cortar (fichero original, canales…).
	SessionID      string `json:"session_id,omitempty"`
	UserID         string `json:"user_id"`
	Username       string `json:"username,omitempty"`
	DisplayName    string `json:"display_name,omitempty"`
	AvatarColor    string `json:"avatar_color,omitempty"`
	AvatarImageURL string `json:"avatar_image_url,omitempty"`

	Kind         nowplaying.Kind `json:"kind"`
	ItemID       string          `json:"item_id"`
	ItemTitle    string          `json:"item_title,omitempty"`
	ItemSubtitle string          `json:"item_subtitle,omitempty"`
	ItemType     string          `json:"item_type,omitempty"`
	PosterURL    string          `json:"poster_url,omitempty"`

	Profile       string `json:"profile,omitempty"`
	Method        string `json:"method,omitempty"`
	PositionTicks int64  `json:"position_ticks,omitempty"`
	DurationTicks int64  `json:"duration_ticks,omitempty"`
	StartedAt     string `json:"started_at"`
}

// ListSessions devuelve lo que se está viendo, lo último en empezar primero.
// Las consultas van una a una: son unas pocas filas.
func (h *AdminStreamsHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	out := []adminSessionDTO{}
	live := map[nowplaying.Key]nowplaying.Playing{}
	for _, p := range h.Playing.List() {
		live[p.Key] = p
	}

	for _, s := range h.Manager.ListAllSessions() {
		k := nowplaying.Key{UserID: s.UserID, Kind: nowplaying.KindItem, ID: s.ItemID}
		out = append(out, adminSessionDTO{
			SessionID: s.ID, UserID: s.UserID, Kind: k.Kind, ItemID: s.ItemID,
			Profile: s.Profile, Method: string(s.Method),
			PositionTicks: live[k].PositionTicks,
			StartedAt:     s.StartedAt.UTC().Format(time.RFC3339),
		})
		// Ya está en la lista; con dos calidades abiertas vale para las dos.
		if p, ok := live[k]; ok {
			p.Served = false
			live[k] = p
		}
	}
	for _, p := range live {
		if !p.Served {
			continue
		}
		// Lo de amigos y add-ons puede ir convertido o no: aquí no se sabe.
		var method stream.PlaybackMethod
		switch {
		case p.Kind == nowplaying.KindChannel && h.Transmux != nil && h.Transmux.Reencoding(p.ID):
			method = stream.MethodTranscode
		case p.Kind == nowplaying.KindItem || p.Kind == nowplaying.KindChannel:
			method = stream.MethodDirectPlay
		}
		out = append(out, adminSessionDTO{
			UserID: p.UserID, Kind: p.Kind, ItemID: p.ID,
			ItemTitle: p.Title, ItemSubtitle: p.Subtitle, PosterURL: p.PosterURL,
			Method: string(method), PositionTicks: p.PositionTicks, DurationTicks: p.DurationTicks,
			StartedAt: p.StartedAt.UTC().Format(time.RFC3339),
		})
	}
	slices.SortFunc(out, func(a, b adminSessionDTO) int {
		return cmp.Or(cmp.Compare(b.StartedAt, a.StartedAt), cmp.Compare(a.UserID+a.ItemID, b.UserID+b.ItemID))
	})

	for i := range out {
		h.describeUser(r.Context(), &out[i])
		switch out[i].Kind {
		case nowplaying.KindItem:
			h.describeItem(r.Context(), &out[i])
		case nowplaying.KindChannel:
			h.describeChannel(r.Context(), &out[i])
		}
	}
	handlers.RespondData(w, http.StatusOK, out)
}

func (h *AdminStreamsHandler) describeUser(ctx context.Context, dto *adminSessionDTO) {
	if h.Users == nil {
		return
	}
	u, err := h.Users.GetByID(ctx, dto.UserID)
	if err != nil || u == nil {
		return
	}
	dto.Username, dto.DisplayName = u.Username, u.DisplayName
	dto.AvatarColor, dto.AvatarImageURL = u.AvatarColor, handlers.AvatarURL(u.ID, u.AvatarPath)
}

// describeItem: un episodio sale con el nombre y la carátula de su serie.
func (h *AdminStreamsHandler) describeItem(ctx context.Context, dto *adminSessionDTO) {
	it := h.item(ctx, dto.ItemID)
	if it == nil {
		return
	}
	dto.ItemTitle, dto.ItemType, dto.DurationTicks = it.Title, it.Type, it.DurationTicks
	posterOf := it.ID
	if it.Type == "episode" {
		if season := h.item(ctx, it.ParentID); season != nil {
			if series := h.item(ctx, season.ParentID); series != nil {
				dto.ItemTitle = series.Title
				dto.ItemSubtitle = handlers.EpisodeLabel(it.SeasonNumber, it.EpisodeNumber, it.Title)
				posterOf = series.ID
			}
		}
	}
	if h.Posters == nil {
		return
	}
	images, err := h.Posters.GetPrimaryURLs(ctx, []string{posterOf})
	if err != nil {
		h.Logger.Warn("carátulas de lo que se está viendo", "error", err)
		return
	}
	dto.PosterURL = images[posterOf]["primary"].Path
}

func (h *AdminStreamsHandler) item(ctx context.Context, id string) *librarymodel.Item {
	if h.Items == nil || id == "" {
		return nil
	}
	it, err := h.Items.GetByID(ctx, id)
	if err != nil {
		return nil
	}
	return it
}

func (h *AdminStreamsHandler) describeChannel(ctx context.Context, dto *adminSessionDTO) {
	if h.Channels == nil {
		return
	}
	ch, err := h.Channels.GetChannel(ctx, dto.ItemID)
	if err != nil || ch == nil {
		return
	}
	dto.ItemTitle = ch.Name
	if ch.LogoURL != "" {
		dto.PosterURL = "/api/v1/channels/" + ch.ID + "/logo"
	}
}

// KillSession is the admin "stop now" endpoint. Idempotent: killing a
// session that already ended (idle reaper, user-driven teardown,
// ffmpeg crash) returns 204 the same as a successful kill, because
// from the admin's perspective the user-visible result is identical
// — that session isn't running anymore. The manager's StopSession
// short-circuits cleanly when the key isn't in the map, so we don't
// have to look before we leap.
func (h *AdminStreamsHandler) KillSession(w http.ResponseWriter, r *http.Request) {
	// Session keys are "userID:itemID:profileName" — the colons mean
	// the frontend's encodeURIComponent turns them into "%3A" before
	// navigation. chi v5 returns URL params raw, so without
	// PathUnescape on the way in StopSession would receive the literal
	// "user%3Aitem%3Aprofile" string, miss the map lookup, and 204
	// without actually killing anything (StopSession is idempotent).
	// Same shape of bug as /collections/{id}; same fix.
	rawID := handlers.RequireParam(w, r, "id")
	if rawID == "" {
		return
	}
	id := rawID
	if decoded, err := url.PathUnescape(rawID); err == nil {
		id = decoded
	}
	// Audit trail obligatorio: el endpoint está bajo requireAdmin,
	// así que claims SIEMPRE debería existir. Si por un desliz de
	// routing alguien expusiera esto sin auth, preferimos 401 +
	// log ERROR a un kill anónimo (audit olor F16-7).
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		h.Logger.Error("admin KillSession sin claims — endpoint expuesto sin auth?",
			"session_id", id)
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "auth required")
		return
	}
	h.Manager.StopSession(id)
	h.Logger.Info("admin killed session",
		"session_id", id,
		"by", claims.UserID,
		"role", claims.Role)
	w.WriteHeader(http.StatusNoContent)
}
