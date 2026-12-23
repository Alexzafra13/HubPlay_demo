package hubtv

import (
	"context"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers"
	"hubplay/internal/hubtv"
	"hubplay/internal/provider"
)

// Tráileres de estrenos para las pausas, como en el cine: lo que está en
// cartelera y lo que viene en el país de la instalación, esté o no en la
// biblioteca. Solo los que tienen tráiler en el idioma de la app.

// TMDb: de donde salen los estrenos (el gestor de proveedores).
type TMDb interface {
	Catalog() provider.TMDbCatalog
	Localizer() provider.IMDbFinder
}

const (
	maxPremieres     = 10
	premiereLookups  = 6 // fichas que se piden a la vez
	premiereTimeout  = 15 * time.Second
	premiereTTL      = 6 * time.Hour
	premiereRetryTTL = 10 * time.Minute
	// Más viejo que esto ya no es un estreno (en cartelera hay reposiciones).
	premiereMaxAge = 60 * 24 * time.Hour
)

type premiereOut struct {
	Title string `json:"title"`
	// ReleaseDate "2026-12-25"; InTheaters: ya se ha estrenado.
	ReleaseDate string     `json:"release_date"`
	InTheaters  bool       `json:"in_theaters"`
	Trailer     trailerOut `json:"trailer"`
}

// langRe: un idioma ISO 639-1; otra cosa, el de la instalación.
var langRe = regexp.MustCompile(`^[a-z]{2}$`)

// premiereKind: qué estrenos: en un canal infantil, solo los familiares.
type premiereKind struct {
	lang   string
	family bool
}

// premiereCache: por idioma y tipo. El candado cubre también la búsqueda: si
// entran varios a la vez, uno busca y los demás lo aprovechan.
type premiereCache struct {
	mu     sync.Mutex
	byKind map[premiereKind]premiereEntry
}

type premiereEntry struct {
	until time.Time
	list  []premiereOut
}

// Premieres: los estrenos de un canal; vacío si no tiene puestos los
// tráileres entre películas o no hay TMDb.
func (h *Handler) Premieres(w http.ResponseWriter, r *http.Request) {
	ch, err := h.svc.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	list := []premiereOut{}
	if ch.Options.Trailers && h.tmdb != nil {
		lang := r.URL.Query().Get("lang")
		if !langRe.MatchString(lang) {
			lang = ""
		}
		family := ch.Template == hubtv.TemplateKids || ch.Content.MaxContentRating != ""
		list = h.premieresOf(r.Context(), premiereKind{lang: lang, family: family})
	}
	handlers.RespondData(w, http.StatusOK, list)
}

func (h *Handler) premieresOf(ctx context.Context, kind premiereKind) []premiereOut {
	h.premieres.mu.Lock()
	defer h.premieres.mu.Unlock()
	if e, ok := h.premieres.byKind[kind]; ok && h.clock().Before(e.until) {
		return e.list
	}
	// Lo que se busca queda para todos: que se vaya quien lo pidió no lo corta.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), premiereTimeout)
	defer cancel()
	list := h.findPremieres(ctx, kind)
	ttl := premiereTTL
	if len(list) == 0 {
		ttl = premiereRetryTTL
	}
	if h.premieres.byKind == nil {
		h.premieres.byKind = map[premiereKind]premiereEntry{}
	}
	h.premieres.byKind[kind] = premiereEntry{until: h.clock().Add(ttl), list: list}
	return list
}

func (h *Handler) findPremieres(ctx context.Context, want premiereKind) []premiereOut {
	cat, finder := h.tmdb.Catalog(), h.tmdb.Localizer()
	if cat == nil || finder == nil {
		return []premiereOut{}
	}
	today := h.clock().Format(time.DateOnly)
	oldest := h.clock().Add(-premiereMaxAge).Format(time.DateOnly)
	// Una página de cada lista (unas 40 fichas: muchas no tienen tráiler
	// en el idioma), alternadas para que salga de las dos.
	var lists [2][]provider.CatalogTitle
	for i, kind := range []provider.CatalogKind{provider.CatalogUpcoming, provider.CatalogNowPlaying} {
		items, _, err := cat.Catalog(ctx, provider.CatalogRequest{Kind: kind, Media: provider.ItemMovie, Region: cat.Region(), Lang: want.lang, Page: 1})
		if err != nil {
			h.logger.Warn("hubtv premieres", "list", kind, "error", err)
			continue
		}
		lists[i] = items
	}
	var titles []provider.CatalogTitle
	seen := map[string]bool{}
	for i := range max(len(lists[0]), len(lists[1])) {
		for _, l := range lists {
			if i < len(l) && !seen[l[i].TMDbID] && l[i].ReleaseDate >= oldest && (l[i].Family || !want.family) {
				seen[l[i].TMDbID] = true
				titles = append(titles, l[i])
			}
		}
	}

	found := make([]*premiereOut, len(titles))
	slots := make(chan struct{}, premiereLookups)
	var wg sync.WaitGroup
	for i, it := range titles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			d, err := finder.Details(ctx, it.TMDbID, provider.ItemMovie, want.lang)
			if err != nil || d == nil || d.TrailerKey == "" {
				return
			}
			found[i] = &premiereOut{Title: it.Title, ReleaseDate: it.ReleaseDate, InTheaters: it.ReleaseDate <= today,
				Trailer: trailerOut{Site: d.TrailerSite, Key: d.TrailerKey}}
		}()
	}
	wg.Wait()
	out := []premiereOut{}
	for _, p := range found {
		if p != nil && len(out) < maxPremieres {
			out = append(out, *p)
		}
	}
	h.logger.Info("hubtv premieres", "lang", want.lang, "family", want.family, "looked_up", len(titles), "with_trailer", len(out))
	return out
}
