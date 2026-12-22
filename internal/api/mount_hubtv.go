package api

import (
	"github.com/go-chi/chi/v5"

	hubtvh "hubplay/internal/api/handlers/hubtv"
	"hubplay/internal/auth"
)

// mountHubTV: HubPlay TV. Ver los canales, cualquiera; crearlos y
// cambiarlos, el admin.
func mountHubTV(r chi.Router, deps Dependencies) {
	if deps.HubTV.Service == nil || deps.Catalog.Items == nil || deps.Catalog.Images == nil || deps.Catalog.Metadata == nil || deps.Catalog.Libraries == nil {
		return
	}
	var tmdb hubtvh.TMDb
	if deps.Providers.Manager != nil {
		tmdb = deps.Providers.Manager
	}
	h := hubtvh.NewHandler(deps.HubTV.Service, deps.Catalog.Items, deps.Catalog.Images, deps.Catalog.Metadata, deps.Catalog.Libraries, tmdb, deps.Infra.Logger)
	r.Get("/hubtv/channels", h.Channels)
	r.Get("/hubtv/channels/{id}/now", h.Now)
	r.Get("/hubtv/channels/{id}/guide", h.Guide)
	r.Get("/hubtv/channels/{id}/premieres", h.Premieres)
	r.Route("/admin/hubtv", func(r chi.Router) {
		r.Use(auth.RequireAdmin)
		r.Get("/channels", h.AdminList)
		r.Post("/channels", h.Create)
		r.Put("/channels/{id}", h.Update)
		r.Delete("/channels/{id}", h.Delete)
		r.Post("/preview", h.Preview)
	})
}
