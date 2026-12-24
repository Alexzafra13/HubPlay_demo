package online

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/nowplaying"
)

// "Seguir viendo" de lo online: por dónde va cada usuario en cada
// película o serie de los add-ons. En una serie, una fila por serie con
// el episodio que toca (la web, al acabar uno, guarda el siguiente desde
// el principio).

type ProgressStore interface {
	Upsert(ctx context.Context, p db.OnlineProgressRow) error
	Get(ctx context.Context, userID, typ, titleID string) (*db.OnlineProgressRow, error)
	List(ctx context.Context, userID string, limit int) ([]db.OnlineProgressRow, error)
	Delete(ctx context.Context, userID, typ, titleID string) error
}

type ProgressHandler struct {
	store   ProgressStore
	logger  *slog.Logger
	playing *nowplaying.Tracker
}

func NewProgressHandler(store ProgressStore, logger *slog.Logger) *ProgressHandler {
	return &ProgressHandler{store: store, logger: logger.With("module", "online-progress")}
}

// WithNowPlaying apunta lo que se ve para "Reproduciendo ahora".
func (h *ProgressHandler) WithNowPlaying(t *nowplaying.Tracker) *ProgressHandler {
	h.playing = t
	return h
}

const (
	continueLimit = 20
	// finishedAt: una película vista hasta aquí (créditos) ya no sigue.
	finishedAt = 0.92
	// minResume: menos que esto no es haber empezado a verla.
	minResume = 60.0

	ticksPerSecond = 10_000_000
)

var (
	titleIDRe   = regexp.MustCompile(`^[A-Za-z0-9:._-]{1,80}$`)
	imagePrefix = "/api/v1/addons/image/"
)

type progressBody struct {
	Type         string  `json:"type"`
	TitleID      string  `json:"title_id"`
	EpisodeID    string  `json:"episode_id,omitempty"`
	EpisodeLabel string  `json:"episode_label,omitempty"`
	Title        string  `json:"title"`
	PosterURL    string  `json:"poster_url,omitempty"`
	BackdropURL  string  `json:"backdrop_url,omitempty"`
	Position     float64 `json:"position"`
	Duration     float64 `json:"duration"`
	BingeGroup   string  `json:"binge_group,omitempty"`
	UpdatedAt    string  `json:"updated_at,omitempty"`
}

func toBody(p db.OnlineProgressRow) progressBody {
	return progressBody{Type: p.Type, TitleID: p.TitleID, EpisodeID: p.EpisodeID, EpisodeLabel: p.EpisodeLabel,
		Title: p.Title, PosterURL: p.PosterURL, BackdropURL: p.BackdropURL, Position: p.Position,
		Duration: p.Duration, BingeGroup: p.BingeGroup, UpdatedAt: p.UpdatedAt.UTC().Format(time.RFC3339)}
}

// image: solo las del proxy de imágenes de los add-ons (ya en disco).
func image(u string) string {
	if strings.HasPrefix(u, imagePrefix) && len(u) <= len(imagePrefix)+40 {
		return u
	}
	return ""
}

func validType(t string) bool { return t == "movie" || t == "series" }

// Continue: GET /me/online/continue — lo último visto primero.
func (h *ProgressHandler) Continue(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.HandleServiceError(w, r, domain.NewUnauthorized(""))
		return
	}
	rows, err := h.store.List(r.Context(), claims.UserID, continueLimit)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	out := []progressBody{}
	for _, p := range rows {
		// Una serie sigue aunque el siguiente episodio esté a cero.
		if p.Type == "movie" && p.Position < minResume {
			continue
		}
		out = append(out, toBody(p))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// Get: GET /me/online/progress/{type}/{id} — el punto de un título o null.
func (h *ProgressHandler) Get(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.HandleServiceError(w, r, domain.NewUnauthorized(""))
		return
	}
	p, err := h.store.Get(r.Context(), claims.UserID, chi.URLParam(r, "type"), pathID(r))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if p == nil {
		handlers.RespondData(w, http.StatusOK, nil)
		return
	}
	handlers.RespondData(w, http.StatusOK, toBody(*p))
}

// Put: PUT /me/online/progress — guarda por dónde va. Una película casi
// acabada se quita de "Seguir viendo".
func (h *ProgressHandler) Put(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.HandleServiceError(w, r, domain.NewUnauthorized(""))
		return
	}
	var b progressBody
	if err := handlers.DecodeJSON(w, r, &b); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_BODY", err.Error())
		return
	}
	bad := func(msg string) {
		handlers.HandleServiceError(w, r, domain.NewInvalidInput("INVALID_PROGRESS", msg))
	}
	switch {
	case !validType(b.Type):
		bad("type debe ser movie o series")
		return
	case !titleIDRe.MatchString(b.TitleID), b.EpisodeID != "" && !titleIDRe.MatchString(b.EpisodeID):
		bad("id no válido")
		return
	case math.IsNaN(b.Position) || math.IsNaN(b.Duration) || b.Position < 0 || b.Duration < 0 ||
		math.IsInf(b.Position, 0) || math.IsInf(b.Duration, 0):
		bad("posición no válida")
		return
	case len(b.Title) > 300 || len(b.EpisodeLabel) > 200 || len(b.BingeGroup) > 200:
		bad("texto demasiado largo")
		return
	}
	// En cero no se está viendo: la web deja así el siguiente episodio.
	if b.Position > 0 {
		h.playing.Seen(nowplaying.Playing{
			Key:           nowplaying.Key{UserID: claims.UserID, Kind: nowplaying.KindOnline, ID: b.Type + "/" + b.TitleID},
			Title:         b.Title,
			Subtitle:      b.EpisodeLabel,
			PosterURL:     image(b.PosterURL),
			PositionTicks: int64(b.Position * ticksPerSecond),
			DurationTicks: int64(b.Duration * ticksPerSecond),
		})
	}
	if b.Type == "movie" && b.Duration > 0 && b.Position/b.Duration >= finishedAt {
		if err := h.store.Delete(r.Context(), claims.UserID, b.Type, b.TitleID); err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	err := h.store.Upsert(r.Context(), db.OnlineProgressRow{
		UserID: claims.UserID, Type: b.Type, TitleID: b.TitleID, EpisodeID: b.EpisodeID,
		EpisodeLabel: b.EpisodeLabel, Title: b.Title, PosterURL: image(b.PosterURL),
		BackdropURL: image(b.BackdropURL), Position: b.Position, Duration: b.Duration, BingeGroup: b.BingeGroup,
	})
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Delete: DELETE /me/online/progress/{type}/{id} — quitar de "Seguir viendo".
func (h *ProgressHandler) Delete(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.HandleServiceError(w, r, domain.NewUnauthorized(""))
		return
	}
	if err := h.store.Delete(r.Context(), claims.UserID, chi.URLParam(r, "type"), pathID(r)); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
