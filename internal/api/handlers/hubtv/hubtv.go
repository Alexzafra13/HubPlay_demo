// Package hubtv: la API de HubPlay TV. Los canales los ve cualquiera;
// crearlos y cambiarlos, el admin.
package hubtv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers"
	"hubplay/internal/domain"
	"hubplay/internal/hubtv"
	librarymodel "hubplay/internal/library/model"
)

type Service interface {
	List(ctx context.Context) ([]hubtv.Channel, error)
	Get(ctx context.Context, id string) (hubtv.Channel, error)
	Create(ctx context.Context, c hubtv.Channel) (hubtv.Channel, error)
	Update(ctx context.Context, c hubtv.Channel) (hubtv.Channel, error)
	Delete(ctx context.Context, id string) error
	Guide(ctx context.Context, id string, from, to time.Time, can hubtv.CanSee) ([]hubtv.Slot, error)
	Now(ctx context.Context, id string, can hubtv.CanSee) (hubtv.Slot, time.Duration, hubtv.Slot, error)
	Preview(ctx context.Context, c hubtv.Channel, from time.Time, n int) ([]hubtv.Day, error)
}

// Items e Images: para poner título e imágenes a cada programa.
type Items interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Item, error)
}

type Images interface {
	GetPrimaryURLs(ctx context.Context, itemIDs []string) (map[string]map[string]librarymodel.PrimaryImageRef, error)
}

// Metadata: el tráiler de las promos.
type Metadata interface {
	GetMetadataBatch(ctx context.Context, itemIDs []string) (map[string]*librarymodel.Metadata, error)
}

type Handler struct {
	svc    Service
	items  Items
	images Images
	meta   Metadata
	access handlers.LibraryAccessService
	clock  func() time.Time
	logger *slog.Logger
	// Tráileres de estrenos; nil sin TMDb.
	tmdb      TMDb
	premieres premiereCache
}

func NewHandler(svc Service, items Items, images Images, meta Metadata, access handlers.LibraryAccessService, tmdb TMDb, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, items: items, images: images, meta: meta, access: access, tmdb: tmdb, clock: time.Now, logger: logger.With("module", "hubtv-api")}
}

// canSee: las bibliotecas de quien pregunta; lo demás le sale como hueco
// (el reproductor le daría un error).
func (h *Handler) canSee(r *http.Request) hubtv.CanSee {
	seen := map[string]bool{}
	return func(libraryID string) bool {
		ok, asked := seen[libraryID]
		if !asked {
			ok = handlers.CanAccessLibrary(r, h.access, h.logger, libraryID)
			seen[libraryID] = ok
		}
		return ok
	}
}

const (
	// maxGuide: la guía se pide como mucho de 3 días (cada día se
	// genera la primera vez).
	maxGuide     = 72 * time.Hour
	defaultGuide = 24 * time.Hour
	// guideSpan: y como mucho a una semana de hoy, por lo mismo.
	guideSpan   = 7 * 24 * time.Hour
	previewDays = 7
	// En los huecos se anuncian lo siguiente y las películas de las
	// próximas horas.
	promoAhead = 12 * time.Hour
	maxPromos  = 4
)

// slotOut: un programa listo para pintar (guía, rótulos, promos).
type slotOut struct {
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Kind        string    `json:"kind"`
	ItemID      string    `json:"item_id,omitempty"`
	SeriesID    string    `json:"series_id,omitempty"`
	Title       string    `json:"title,omitempty"`
	Subtitle    string    `json:"subtitle,omitempty"`
	Year        int       `json:"year,omitempty"`
	PosterURL   string    `json:"poster_url,omitempty"`
	BackdropURL string    `json:"backdrop_url,omitempty"`
	LogoURL     string    `json:"logo_url,omitempty"`
	// Session: la cita del canal que abre ("prime": cine de noche).
	Session string `json:"session,omitempty"`
	// Trailer: solo en las promos.
	Trailer *trailerOut `json:"trailer,omitempty"`
}

type trailerOut struct {
	Site string `json:"site"`
	Key  string `json:"key"`
}

type channelOut struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Number int      `json:"number"`
	Color  string   `json:"color"`
	Now    *slotOut `json:"now,omitempty"`
	Next   *slotOut `json:"next,omitempty"`
}

// Channels: los canales encendidos con lo que echan ahora y lo siguiente.
// Sin nada que quien mira pueda ver hoy ni mañana, el canal no sale.
func (h *Handler) Channels(w http.ResponseWriter, r *http.Request) {
	chans, err := h.svc.List(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	out := make([]channelOut, 0, len(chans))
	var slots []hubtv.Slot
	type pair struct{ now, next int }
	idx := make([]pair, 0, len(chans))
	can := h.canSee(r)
	for _, c := range chans {
		if !c.Enabled {
			continue
		}
		cur, _, next, err := h.svc.Now(r.Context(), c.ID, can)
		p := pair{-1, -1}
		if err == nil && cur.Kind == hubtv.KindFiller && next.Start.IsZero() {
			continue
		}
		if err == nil {
			slots = append(slots, cur, next)
			p = pair{len(slots) - 2, len(slots) - 1}
		} else if !isNotFound(err) {
			handlers.HandleServiceError(w, r, err)
			return
		}
		out = append(out, channelOut{ID: c.ID, Name: c.Name, Number: c.Number, Color: c.Color})
		idx = append(idx, p)
	}
	enriched := h.enrich(r.Context(), slots)
	for i, p := range idx {
		if p.now >= 0 {
			out[i].Now = &enriched[p.now]
			if !enriched[p.next].Start.IsZero() {
				out[i].Next = &enriched[p.next]
			}
		}
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// Now: lo que echa un canal, por dónde va (segundos) y lo siguiente. El
// reproductor arranca el programa desde offset_s.
func (h *Handler) Now(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	can := h.canSee(r)
	cur, off, next, err := h.svc.Now(r.Context(), id, can)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	s := h.enrich(r.Context(), []hubtv.Slot{cur, next})
	resp := map[string]any{"now": s[0], "offset_s": off.Seconds()}
	if !next.Start.IsZero() {
		resp["next"] = s[1]
	}
	if cur.Kind == hubtv.KindFiller {
		promos, err := h.promos(r.Context(), id, cur.End, can)
		if err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		resp["promos"] = promos
	}
	handlers.RespondData(w, http.StatusOK, resp)
}

// promos: lo que se anuncia en un hueco: primero lo que viene (sea lo que
// sea) y luego las películas de las próximas horas, con su tráiler.
func (h *Handler) promos(ctx context.Context, id string, from time.Time, can hubtv.CanSee) ([]slotOut, error) {
	slots, err := h.svc.Guide(ctx, id, from, from.Add(promoAhead), can)
	if err != nil {
		return nil, err
	}
	var picked []hubtv.Slot
	var ids []string
	for _, s := range slots {
		if s.Kind == hubtv.KindFiller || len(picked) == maxPromos {
			continue
		}
		if s.Kind == hubtv.KindMovie {
			ids = append(ids, s.ItemID)
		} else if len(picked) > 0 {
			continue
		}
		picked = append(picked, s)
	}
	out := h.enrich(ctx, picked)
	meta, err := h.meta.GetMetadataBatch(ctx, ids)
	if err != nil {
		h.logger.Warn("hubtv trailers", "error", err)
	}
	for i := range out {
		if m := meta[out[i].ItemID]; m != nil && m.TrailerKey != "" {
			out[i].Trailer = &trailerOut{Site: m.TrailerSite, Key: m.TrailerKey}
		}
	}
	return out, nil
}

// Guide: ?from y ?to en RFC 3339; por defecto, desde ahora 24 h.
func (h *Handler) Guide(w http.ResponseWriter, r *http.Request) {
	from, to := h.clock(), time.Time{}
	if v := r.URL.Query().Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			handlers.HandleServiceError(w, r, domain.NewValidation(map[string]string{"from": "RFC 3339"}))
			return
		}
		from = t
	}
	to = from.Add(defaultGuide)
	if v := r.URL.Query().Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			handlers.HandleServiceError(w, r, domain.NewValidation(map[string]string{"to": "RFC 3339"}))
			return
		}
		to = t
	}
	if !to.After(from) || to.Sub(from) > maxGuide {
		handlers.HandleServiceError(w, r, domain.NewValidation(map[string]string{"to": "after from, 72 h max"}))
		return
	}
	if now := h.clock(); from.Before(now.Add(-guideSpan)) || to.After(now.Add(guideSpan)) {
		handlers.HandleServiceError(w, r, domain.NewValidation(map[string]string{"from": "within 7 days of now"}))
		return
	}
	slots, err := h.svc.Guide(r.Context(), chi.URLParam(r, "id"), from, to, h.canSee(r))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, h.enrich(r.Context(), hubtv.WithoutBreaks(slots)))
}

// AdminList: todos, con su configuración.
func (h *Handler) AdminList(w http.ResponseWriter, r *http.Request) {
	chans, err := h.svc.List(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, chans)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var c hubtv.Channel
	if err := handlers.DecodeJSON(w, r, &c); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	created, err := h.svc.Create(r.Context(), c)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusCreated, created)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var c hubtv.Channel
	if err := handlers.DecodeJSON(w, r, &c); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	c.ID = chi.URLParam(r, "id")
	updated, err := h.svc.Update(r.Context(), c)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, updated)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type dayOut struct {
	Date  string    `json:"date"`
	Slots []slotOut `json:"slots"`
}

// Preview: la semana que saldría con esa configuración (sin guardar),
// para verla en el asistente antes de crear el canal.
func (h *Handler) Preview(w http.ResponseWriter, r *http.Request) {
	var c hubtv.Channel
	if err := handlers.DecodeJSON(w, r, &c); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	days, err := h.svc.Preview(r.Context(), c, h.clock(), previewDays)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	var all []hubtv.Slot
	for i := range days {
		days[i].Slots = hubtv.WithoutBreaks(days[i].Slots)
		all = append(all, days[i].Slots...)
	}
	enriched := h.enrich(r.Context(), all)
	out := make([]dayOut, 0, len(days))
	i := 0
	for _, d := range days {
		out = append(out, dayOut{Date: d.Date, Slots: enriched[i : i+len(d.Slots)]})
		i += len(d.Slots)
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// enrich pone título, imágenes y, en los episodios, la serie y "T1 · E2".
// El logo y el fondo de un episodio son los de su serie si no tiene.
func (h *Handler) enrich(ctx context.Context, slots []hubtv.Slot) []slotOut {
	cache := map[string]*librarymodel.Item{}
	get := func(id string) *librarymodel.Item {
		if id == "" {
			return nil
		}
		if it, ok := cache[id]; ok {
			return it
		}
		it, err := h.items.GetByID(ctx, id)
		if err != nil {
			it = nil
		}
		cache[id] = it
		return it
	}
	var ids []string
	seen := map[string]bool{}
	for _, s := range slots {
		for _, id := range []string{s.ItemID, s.SeriesID} {
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	imgs, err := h.images.GetPrimaryURLs(ctx, ids)
	if err != nil {
		h.logger.Warn("hubtv images", "error", err)
	}
	img := func(id, typ string) string { return imgs[id][typ].Path }

	out := make([]slotOut, len(slots))
	for i, s := range slots {
		o := slotOut{Start: s.Start, End: s.End, Kind: string(s.Kind), ItemID: s.ItemID, SeriesID: s.SeriesID, Session: string(s.Session)}
		if it := get(s.ItemID); it != nil {
			o.Title, o.Year = it.Title, it.Year
			o.PosterURL = img(it.ID, "primary")
			o.BackdropURL = coalesce(img(it.ID, "backdrop"), img(it.ID, "thumb"))
			o.LogoURL = img(it.ID, "logo")
			if s.Kind == hubtv.KindEpisode {
				o.Subtitle = episodeLabel(it)
				if series := get(s.SeriesID); series != nil {
					o.Title, o.Year = series.Title, series.Year
					o.PosterURL = coalesce(img(series.ID, "primary"), o.PosterURL)
					o.BackdropURL = coalesce(o.BackdropURL, img(series.ID, "backdrop"))
					o.LogoURL = coalesce(img(series.ID, "logo"), o.LogoURL)
				}
			}
		}
		out[i] = o
	}
	return out
}

// episodeLabel: "T1 · E2 · Título".
func episodeLabel(it *librarymodel.Item) string {
	label := it.Title
	if it.SeasonNumber != nil && it.EpisodeNumber != nil {
		label = fmt.Sprintf("T%d · E%d · %s", *it.SeasonNumber, *it.EpisodeNumber, it.Title)
	}
	return label
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func isNotFound(err error) bool { return errors.Is(err, domain.ErrNotFound) }
