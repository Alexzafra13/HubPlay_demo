package online

import (
	"context"
	"strings"
	"sync"
	"time"

	"hubplay/internal/provider"
)

// Los add-ons (Cinemeta) solo hablan inglés: título, sinopsis y póster
// se piden a TMDb en el idioma de la app. Sus respuestas van a la caché
// HTTP del proveedor (7 días), así que solo la primera visita espera.
const (
	localizeWorkers = 8
	// Lo que no llegue a tiempo sale en inglés: Inicio no espera más.
	localizeTimeout = 4 * time.Second
)

func (h *Handler) localizer(lang string) provider.IMDbFinder {
	// El inglés ya es lo que dan los add-ons.
	if h.tr == nil || lang == "" || strings.HasPrefix(lang, "en") {
		return nil
	}
	return h.tr.Localizer()
}

func itemType(typ string) provider.ItemType {
	if typ == "series" {
		return provider.ItemSeries
	}
	return provider.ItemMovie
}

// localize traduce en su sitio los títulos de una fila o búsqueda.
func (h *Handler) localize(ctx context.Context, lang string, titles []Title) {
	f := h.localizer(lang)
	if f == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, localizeTimeout)
	defer cancel()
	sem := make(chan struct{}, localizeWorkers)
	var wg sync.WaitGroup
	for i := range titles {
		if titles[i].imdb == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			loc, err := f.FindByIMDb(ctx, titles[i].imdb, itemType(titles[i].Type), lang)
			if err != nil || loc == nil || loc.Title == "" {
				return
			}
			poster := ""
			if loc.PosterURL != "" {
				poster = h.imageURL(loc.PosterURL)
			}
			t := &titles[i] // cada goroutine toca solo el suyo
			t.Title, t.Overview = loc.Title, coalesce(loc.Overview, t.Overview)
			if poster != "" {
				t.PosterURL = poster
			}
		}()
	}
	wg.Wait()
}

// tmdb: el proveedor para lo que no es traducir (reparto, relacionadas,
// tráiler): también en inglés.
func (h *Handler) tmdb() provider.IMDbFinder {
	if h.tr == nil {
		return nil
	}
	return h.tr.Localizer()
}

// details: la ficha en ese idioma (en inglés también: trae el reparto, las
// relacionadas y el tráiler), con géneros; nil si no se puede.
func (h *Handler) details(ctx context.Context, lang string, t Title) *provider.Localized {
	f := h.tmdb()
	if f == nil || t.imdb == "" && t.tmdb == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, localizeTimeout)
	defer cancel()
	id := t.tmdb
	if t.imdb != "" {
		loc, err := f.FindByIMDb(ctx, t.imdb, itemType(t.Type), lang)
		if err != nil || loc == nil {
			return nil
		}
		id = loc.ExternalID
	}
	d, err := f.Details(ctx, id, itemType(t.Type), lang)
	if err != nil || d == nil || d.Title == "" {
		return nil
	}
	return d
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
