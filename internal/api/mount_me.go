package api

import (
	"context"

	"hubplay/internal/addons"
	authhandler "hubplay/internal/api/handlers/auth"
	"hubplay/internal/api/handlers/me"
	"hubplay/internal/api/handlers/online"
	"hubplay/internal/api/handlers/users"
	"hubplay/internal/torrentstream"

	"github.com/go-chi/chi/v5"
)

// mountAuthProtected registra los endpoints de auth que requieren sesión
// previa: logout y device-approve. Vive en el grupo protegido del router
// (deps.Auth.Middleware) — el operador tiene que estar logueado para
// confirmar un device code.
func mountAuthProtected(
	r chi.Router,
	authHandler *authhandler.AuthHandler,
	deviceHandler *authhandler.DeviceAuthHandler,
) {
	r.Post("/auth/logout", authHandler.Logout)
	if deviceHandler != nil {
		r.Post("/auth/device/approve", deviceHandler.Approve)
	}
}

// mountSSEEvents registra el server-sent events stream global y el
// user-scoped (/me/events). Ambos requieren EventBus; sin él los tests
// minimalistas no montan ninguna ruta SSE.
func mountSSEEvents(r chi.Router, deps Dependencies) {
	if deps.Infra.EventBus == nil {
		return
	}
	eventHandler := me.NewEventHandler(deps.Infra.EventBus, deps.Infra.SSELimiter, deps.Infra.Logger)
	r.Get("/events", eventHandler.Stream)

	// User-scoped SSE: cross-device sync de progreso de visualizado,
	// played, favourites. El handler filtra por claims.UserID así
	// que otros usuarios del mismo server nunca ven estos events.
	meEventsHandler := me.NewMeEventsHandler(deps.Infra.EventBus, deps.Infra.SSELimiter, deps.Infra.Logger)
	r.Get("/me/events", meEventsHandler.Stream)
}

// mountMeIdentity registra los endpoints "yo": información del usuario
// actual, password, avatar, perfiles, sesiones. Todos derivan el userID
// del claim del JWT — no hay path param que manipular.
func mountMeIdentity(
	r chi.Router,
	authHandler *authhandler.AuthHandler,
	userHandler *users.UserHandler,
) {
	r.Get("/me", userHandler.Me)
	r.Post("/me/password", authHandler.ChangeMyPassword)
	// Avatar subido por el propio usuario. POST recibe el multipart
	// (campo "avatar"); el service resize + persiste y devuelve la
	// URL pública nueva (cambia en cada upload para forzar refetch
	// del navegador). DELETE es idempotente.
	r.Post("/me/avatar", userHandler.UploadMyAvatar)
	r.Delete("/me/avatar", userHandler.DeleteMyAvatar)
	r.Get("/me/profiles", authHandler.ListProfiles)
	r.Post("/auth/switch-profile", authHandler.SwitchProfile)
	r.Get("/me/sessions", authHandler.ListMySessions)
	r.Delete("/me/sessions/{id}", authHandler.RevokeMySession)
}

// mountMeNotificationsAndPreferences registra el inbox de notificaciones
// (migration 049, genérico — cualquier feature emite) y el almacén de
// preferencias por usuario (hero mode, theme overrides, etc.). Ambos
// son opcionales: tests minimalistas pasan nil y los endpoints no se
// montan.
func mountMeNotificationsAndPreferences(r chi.Router, deps Dependencies) {
	if deps.Infra.Notifications != nil {
		notifHandler := me.NewNotificationsHandler(deps.Infra.Notifications, deps.Infra.Logger)
		r.Get("/me/notifications", notifHandler.List)
		r.Post("/me/notifications/{id}/read", notifHandler.MarkRead)
		r.Post("/me/notifications/read-all", notifHandler.MarkAllRead)
	}

	if deps.Catalog.UserPreferences != nil {
		prefsHandler := me.NewPreferencesHandler(deps.Catalog.UserPreferences, deps.Infra.Logger)
		r.Get("/me/preferences", prefsHandler.ListMine)
		r.Put("/me/preferences/{key}", prefsHandler.SetMine)
		r.Delete("/me/preferences/{key}", prefsHandler.DeleteMine)
	}
}

// mountWatchProgress registra los endpoints de progreso de visualizado:
// continue-watching, favoritos, next-up, y el sub-route /me/progress/{itemId}
// para get/update/marcar played-unplayed-favorite.
func mountWatchProgress(r chi.Router, deps Dependencies) {
	if deps.Catalog.UserData == nil {
		return
	}
	progressHandler := me.NewProgressHandler(deps.Catalog.UserData, deps.Catalog.Images, deps.Infra.EventBus, deps.Infra.Logger).WithNowPlaying(deps.Streaming.Playing)

	r.Get("/me/continue-watching", progressHandler.ContinueWatching)
	r.Delete("/me/continue-watching/{itemId}", progressHandler.RemoveFromContinueWatching)
	r.Get("/me/favorites", progressHandler.Favorites)
	r.Get("/me/next-up", progressHandler.NextUp)

	r.Route("/me/progress/{itemId}", func(r chi.Router) {
		r.Get("/", progressHandler.GetProgress)
		r.Put("/", progressHandler.UpdateProgress)
		r.Post("/played", progressHandler.MarkPlayed)
		r.Post("/unplayed", progressHandler.MarkUnplayed)
		r.Post("/favorite", progressHandler.ToggleFavorite)
	})
}

// mountHome registra la customización de la home + los rails de
// discovery. Vive junto al resto de /me/* porque cada handler está
// scoped al caller — layout, trending, y live-now son todos per-user
// (trending filtra por libraries accesibles, live-now hace JOIN
// favourites + access).
func mountHome(r chi.Router, deps Dependencies) {
	if deps.Catalog.Home == nil || deps.Catalog.UserPreferences == nil || deps.Catalog.LibraryRepo == nil || deps.Catalog.Items == nil {
		return
	}
	homeHandler := me.NewHomeHandler(
		deps.Catalog.Home,
		deps.Catalog.UserPreferences,
		deps.Catalog.LibraryRepo,
		deps.Catalog.Items,
		deps.Catalog.Images,
		deps.Catalog.Metadata,
		deps.Infra.Logger,
	)
	r.Get("/me/home/layout", homeHandler.GetLayout)
	r.Put("/me/home/layout", homeHandler.PutLayout)
	r.Get("/me/home/hero", homeHandler.Hero)
	r.Get("/me/home/trending", homeHandler.Trending)
	r.Get("/me/home/recommended", homeHandler.Recommended)
	r.Get("/me/home/because-you-watched", homeHandler.BecauseYouWatched)
	r.Get("/me/home/live-now", homeHandler.LiveNow)
}

// mountOnline: lo que viene de los add-ons Stremio. GET /home da las
// filas de Inicio con source local/online ya resuelto en el servidor.
func mountOnline(r chi.Router, deps Dependencies) {
	if deps.Catalog.Addons == nil || deps.Catalog.ExternalIDs == nil || deps.Catalog.Items == nil ||
		deps.Catalog.LibraryRepo == nil || deps.Auth.Users == nil {
		return
	}
	var tr online.Translations
	if deps.Providers.Manager != nil { // sin él, los textos quedan en inglés
		tr = deps.Providers.Manager
	}
	h := online.NewHandler(deps.Catalog.Addons, tr, deps.Catalog.ExternalIDs, deps.Catalog.Items,
		deps.Catalog.LibraryRepo, deps.Auth.Users, deps.Infra.Logger)
	r = r.With(online.LibraryAccess(deps.Catalog.LibraryRepo))
	r.Get("/home", h.Home)
	r.Get("/addons/search", h.Search)
	r.Get("/addons/list", h.List)
	r.Get("/addons/meta/{type}/{id}", h.Meta)
	r.Get("/addons/image/{key}", h.Image)
	var vod online.VOD
	if deps.Catalog.AddonsVOD != nil {
		vod = deps.Catalog.AddonsVOD
	}
	p := online.NewPlayer(deps.Catalog.Addons, vod, deps.Auth.Users, deps.Infra.Logger)
	if deps.Catalog.AddonsTorrents != nil {
		p.SetTorrents(online.Engine(deps.Catalog.AddonsTorrents))
	}
	// Descargar a la biblioteca: con el motor de los add-ons y bibliotecas.
	if sw := deps.Catalog.AddonsTorrents; sw != nil && deps.Catalog.Libraries != nil {
		h.SetDownloads(online.DownloadDeps{
			Torrents: deps.Catalog.Addons,
			Engine: func() online.FileDownloader {
				if m := sw.Manager(); m != nil {
					return m
				}
				return nil
			},
			Library:  torrentLibraryTarget{svc: deps.Catalog.Libraries},
			Children: deps.Catalog.Items,
			Spare:    torrentstream.SpareDir,
			Inspect:  inspector(deps.Catalog.AddonsVOD, p),
		})
		r.Post("/addons/download", h.Download)
		r.Post("/addons/download/check", h.CheckDownload)
		r.Get("/addons/downloads", h.Downloads)
		r.Delete("/addons/downloads/{id}", h.CancelDownload)
		r.Post("/addons/downloads/{id}/retry", h.RetryDownload)
	}

	r.Get("/addons/streams/{type}/{id}", p.Streams)
	r.Get("/addons/play/{key}", p.Play)
	r.Get("/addons/stream/{key}", p.Stream)
	r.Delete("/addons/hls/{key}", p.StopHLS)
	r.Get("/addons/hls/{key}/index.m3u8", p.HLSPlaylist)
	r.Get("/addons/hls/{key}/{segment}", p.HLSSegment)
	r.Get("/addons/m3u8/{key}/{ref}", p.HLSProxy)

	if deps.Catalog.OnlineProgress != nil {
		prog := online.NewProgressHandler(deps.Catalog.OnlineProgress, deps.Infra.Logger).WithNowPlaying(deps.Streaming.Playing)
		r.Get("/me/online/continue", prog.Continue)
		r.Get("/me/online/progress/{type}/{id}", prog.Get)
		r.Put("/me/online/progress", prog.Put)
		r.Delete("/me/online/progress/{type}/{id}", prog.Delete)
	}
}

// inspector: comprobar el fichero antes de descargarlo; sin ffmpeg, nil.
func inspector(vod *torrentstream.VODTransmux, p *online.Player) func(context.Context, addons.TorrentRef) (torrentstream.MediaInfo, error) {
	if vod == nil {
		return nil
	}
	return p.Inspector(vod)
}
