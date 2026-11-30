package api

import (
	"context"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	iptvhandler "hubplay/internal/api/handlers/iptv"
	libhandler "hubplay/internal/api/handlers/library"
	"hubplay/internal/api/handlers/media"
	torrenthandler "hubplay/internal/api/handlers/torrent"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/library"
	"hubplay/internal/torrentstream"
)

// torrentLibraryTarget adapts the library service to the download handler's
// LibraryTarget: it resolves a "Descargas" folder inside the library whose
// content type matches the requested media type, and rescans it afterward.
type torrentLibraryTarget struct{ svc *library.Service }

func (t torrentLibraryTarget) DownloadDir(ctx context.Context, mt torrentstream.MediaType) (string, string, error) {
	libs, err := t.svc.List(ctx)
	if err != nil {
		return "", "", err
	}
	want := "movies"
	if mt == torrentstream.MediaTypeSeries {
		want = "shows"
	}
	for _, l := range libs {
		if l.ContentType == want && len(l.Paths) > 0 {
			return l.ID, filepath.Join(l.Paths[0], "Descargas"), nil
		}
	}
	return "", "", torrenthandler.ErrNoLibrary
}

func (t torrentLibraryTarget) Scan(ctx context.Context, libraryID string) error {
	return t.svc.Scan(ctx, libraryID)
}

// subtitleCacheDir es el hermano del directorio de transcode
// (`~/.hubplay/cache/subtitles` por defecto). Vacío sin config cargada
// (tests): el handler extrae en cada petición como siempre.
func subtitleCacheDir(s ServerDeps) string {
	if s.Config == nil {
		return ""
	}
	transcode := s.Config.Streaming.EffectiveCacheDir()
	if transcode == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(transcode), "subtitles")
}

// mountStreaming registra el surface de player: master playlist HLS,
// per-quality playlist + segmento, direct play, stop session,
// subtitles (internos + external providers tipo OpenSubtitles).
func mountStreaming(r chi.Router, deps Dependencies) {
	if deps.Streaming.StreamManager == nil {
		return
	}
	streamHandler := media.NewStreamHandler(
		deps.Streaming.StreamManager, deps.Catalog.Items, deps.Catalog.MediaStreams,
		deps.Catalog.ExternalIDs, deps.Providers.Manager, deps.Catalog.Libraries,
		deps.Admin.Settings, deps.Server.ServerBaseURL, deps.Infra.Logger,
	).WithSubtitleCache(subtitleCacheDir(deps.Server))

	r.Route("/stream/{itemId}", func(r chi.Router) {
		r.Get("/info", streamHandler.Info)
		r.Get("/master.m3u8", streamHandler.MasterPlaylist)
		r.Get("/{quality}/index.m3u8", streamHandler.QualityPlaylist)
		r.Get("/{quality}/{segment}", streamHandler.Segment)
		r.Get("/direct", streamHandler.DirectPlay)
		r.Delete("/session", streamHandler.StopSession)
		r.Get("/subtitles", streamHandler.Subtitles)
		r.Get("/subtitles/{trackIndex}", streamHandler.SubtitleTrack)
		// External subtitle providers (OpenSubtitles, ...).
		// Search devuelve candidatos; el download endpoint pipea
		// el SRT/ASS por ffmpeg → WebVTT y lo sirve para el
		// <track> element del player.
		r.Get("/subtitles/external", streamHandler.SearchExternalSubtitles)
		r.Get("/subtitles/external/{fileId}", streamHandler.DownloadExternalSubtitle)
	})
}

// mountLibrariesItemsAndIPTV registra los tres ejes media-centric del
// router: bibliotecas (CRUD + browse), items (detalle, search, genres,
// recommendations, trickplay, identify, metadata edit), e IPTV
// (channels, EPG, favorites, admin curation). Los tres comparten el
// libHandler para que pre-construir el handler una vez y reusarlo
// downstream sea posible.
func mountLibrariesItemsAndIPTV(r chi.Router, deps Dependencies, fedImageDir string) {
	if deps.Catalog.Libraries == nil {
		return
	}
	libHandler := libhandler.NewLibraryHandler(deps.Catalog.Libraries, deps.Catalog.Images, deps.Catalog.Metadata, deps.Catalog.UserData, deps.Auth.Users, deps.Infra.Audit, deps.Infra.Logger)
	// Trickplay sprites aterrizan bajo <imageDir>/trickplay/ —
	// reusar el image-storage root mantiene el on-disk layout
	// clustered (un solo tree que el operador puede backup,
	// rsync, o `du` para sizearle el cache).
	trickplayDir := filepath.Join(deps.Server.DataDir, "images", "trickplay")
	// scanner ↔ MetadataIdentifier: deps.Catalog.Scanner es
	// *scanner.Scanner; el handler sólo necesita la pequeña interfaz
	// MetadataIdentifier. Pasarlo como nil cuando no esté wired hace
	// que los endpoints /identify devuelvan 503 sin tumbar el resto
	// del handler.
	var identifier media.MetadataIdentifier
	if deps.Catalog.Scanner != nil {
		identifier = deps.Catalog.Scanner
	}
	itemHandler := media.NewItemHandler(media.ItemHandlerDeps{
		Lib:          deps.Catalog.Libraries,
		Images:       deps.Catalog.Images,
		Metadata:     deps.Catalog.Metadata,
		UserData:     deps.Catalog.UserData,
		Users:        deps.Auth.Users,
		Chapters:     deps.Catalog.Chapters,
		Segments:     deps.Catalog.EpisodeSegments,
		ExternalIDs:  deps.Catalog.ExternalIDs,
		People:       deps.Catalog.People,
		Collections:  deps.Catalog.Collections,
		Studios:      deps.Catalog.Studios,
		Providers:    deps.Providers.Manager,
		Identifier:   identifier,
		TrickplayDir: trickplayDir,
		Audit:        deps.Infra.Audit,
		Access:       deps.Catalog.Libraries,
		Logger:       deps.Infra.Logger,
	})

	// Libraries
	r.Get("/libraries", libHandler.List)
	r.Route("/libraries/{id}", func(r chi.Router) {
		r.Get("/", libHandler.Get)
		r.Get("/items", libHandler.Items)

		// Library mutations (migración 055): can_manage_libraries.
		r.Group(func(r chi.Router) {
			if deps.Auth.Permissions != nil {
				r.Use(deps.Auth.Permissions.Require(authmodel.PermManageLibraries))
			} else {
				r.Use(auth.RequireAdmin)
			}
			r.Put("/", libHandler.Update)
			r.Delete("/", libHandler.Delete)
			r.Post("/scan", libHandler.Scan)
		})
	})
	r.Group(func(r chi.Router) {
		// Library create / browse (migración 055): can_manage_libraries.
		if deps.Auth.Permissions != nil {
			r.Use(deps.Auth.Permissions.Require(authmodel.PermManageLibraries))
		} else {
			r.Use(auth.RequireAdmin)
		}
		r.Post("/libraries", libHandler.Create)
		r.Get("/libraries/browse", libHandler.Browse)
	})

	// IPTV channels (within library routes)
	if deps.IPTV.Service != nil {
		mountIPTVChannels(r, deps, fedImageDir)
	}

	// Items
	r.Get("/items/latest", libHandler.LatestItems)
	// Global paginated items list. Mismo payload shape que
	// /libraries/{id}/items pero spanning toda library — las
	// Movies / Series browse pages no pre-pickean library así
	// que no pueden ir por el scoped route. Sin esto las pages
	// caían a /items/latest que está capeado a 50 y no
	// paginates, lo que se veía como "sólo unas pocas movies"
	// en el browse grid.
	r.Get("/items", libHandler.AllItems)
	r.Get("/items/search", itemHandler.Search)
	// Catalogue-wide genre vocabulary para el filter panel.
	// Devuelve name + count, sorted by frequency desc, scoped
	// por ?type=movie|series así que una TV-only library no
	// surfacea "Action & Adventure" a /movies y vice versa.
	r.Get("/items/genres", libHandler.Genres)
	r.Route("/items/{id}", func(r chi.Router) {
		r.Get("/", itemHandler.Get)
		r.Get("/children", itemHandler.Children)
		// "More like this" rail. Pulls from TMDb recommendations
		// + cross-references cada candidato contra la library
		// local así que la UI puede deep-linkear a matches
		// in-library.
		r.Get("/recommendations", itemHandler.Recommendations)
		// Trickplay (seek-bar thumbnail previews). El primer
		// hit triggers ffmpeg generation; ambos endpoints sirven
		// from disk en hits subsequentes.
		r.Get("/trickplay.json", itemHandler.TrickplayManifest)
		r.Get("/trickplay.png", itemHandler.TrickplaySprite)

		// Identify / rematch contra TMDb (admin-only). Mismo
		// patrón Plex/Jellyfin: el operador busca, elige el
		// match correcto y se aplica sobrescribiendo metadatos
		// + imágenes del item.
		// Item identify + metadata edits (migración 055):
		// can_edit_metadata. Cubre el flujo Plex-style de
		// rematch contra TMDb + el editor manual.
		r.Group(func(r chi.Router) {
			if deps.Auth.Permissions != nil {
				r.Use(deps.Auth.Permissions.Require(authmodel.PermEditMetadata))
			} else {
				r.Use(auth.RequireAdmin)
			}
			r.Get("/identify/candidates", itemHandler.IdentifyCandidates)
			r.Post("/identify", itemHandler.Identify)
			// Editor manual de metadatos. Distinto de identify:
			// no consulta TMDb, sólo escribe los campos que el
			// operador suministra. Bloquea el item al guardar
			// para que el siguiente "Refresh metadata" no pise
			// la edición.
			r.Patch("/metadata", itemHandler.UpdateItemMetadata)
			r.Put("/metadata/lock", itemHandler.SetMetadataLock)
			// Re-corre el enrich del scanner sobre este item
			// (mismo flujo que el library refresh, pero para un
			// solo item). Lo dispara el kebab "Actualizar
			// metadatos" del poster / del detalle. Respeta el
			// lock.
			r.Post("/refresh-metadata", itemHandler.RefreshItemMetadata)
		})
	})
}

// mountIPTVChannels es la parte "Live TV" de mountLibrariesItemsAndIPTV.
// Se extrajo en función propia para que el bloque IPTV (~120 LoC) no
// ahogue la lectura del flow principal libraries/items. Se llama desde
// dentro del scope de libraries y comparte deps.IPTV.* + fedImageDir
// con el itemHandler/libHandler hermanos.
func mountIPTVChannels(r chi.Router, deps Dependencies, fedImageDir string) {
	// Pass deps.IPTV.Transmux as-is — cuando es nil el handler cae
	// al raw passthrough proxy, que es el comportamiento correcto
	// degraded-pero-funcional para deployments HLS-only sin ffmpeg.
	iptvHandler := iptvhandler.NewIPTVHandler(deps.IPTV.Service, deps.IPTV.Proxy, deps.IPTV.Transmux, deps.IPTV.LogoCache, fedImageDir, deps.Catalog.LibraryRepo, deps.Catalog.Libraries, deps.Infra.Audit, deps.Infra.EventBus, deps.Infra.Logger)

	r.Route("/libraries/{id}/channels", func(r chi.Router) {
		r.Get("/", iptvHandler.ListChannels)
		r.Get("/groups", iptvHandler.Groups)
	})

	r.Route("/channels/{channelId}", func(r chi.Router) {
		r.Get("/", iptvHandler.GetChannel)
		r.Get("/stream", iptvHandler.Stream)
		r.Get("/proxy", iptvHandler.ProxyURL)
		r.Get("/schedule", iptvHandler.Schedule)
		r.Post("/watch", iptvHandler.RecordChannelWatch)
		r.Post("/playback-failure", iptvHandler.RecordPlaybackFailure)
		// HLS transmux endpoints. El Stream handler 302s aquí
		// cuando el upstream es MPEG-TS (Xtream Codes, raw
		// TS-over-HTTP). El manifest spawnea / re-usa la
		// sesión ffmpeg per-channel; segments se sirven del
		// work dir de la sesión. Ambos 404 gracefully cuando
		// no existe sesión así que hls.js recupera vía
		// reload del manifest.
		r.Get("/hls/index.m3u8", iptvHandler.HLSManifest)
		r.Get("/hls/{segment}", iptvHandler.HLSSegment)
		// Baja explícita del viewer (PB-28): el player la lanza al
		// zapear/desmontar para liberar el slot de transmux sin
		// esperar al idle reap.
		r.Delete("/hls/viewer", iptvHandler.HLSLeaveViewer)
		// Same-origin proxy para el tvg-logo del canal.
		// Mirrors la upstream image a disco + sirve desde el
		// local cache, así CSP puede quedarse locked a
		// `self` y los external image hosts no pueden
		// trackear al user.
		r.Get("/logo", iptvHandler.ChannelLogo)
	})

	r.Get("/channels/schedule", iptvHandler.BulkSchedule)
	r.Post("/channels/schedule", iptvHandler.BulkSchedule)

	// Continue watching rail (per-user). GET only — el beacon
	// es POST /channels/{id}/watch arriba.
	r.Get("/me/channels/continue-watching", iptvHandler.ListContinueWatching)

	// Per-user channel personalisation: reorder + hide channels
	// para la vista del caller sin afectar otros users o los
	// admin defaults.
	r.Put("/me/iptv/channels/order", iptvHandler.ReplaceChannelOrder)
	r.Delete("/me/iptv/channels/order", iptvHandler.ResetChannelOrder)
	r.Put("/me/iptv/channels/{channelId}/visibility", iptvHandler.SetChannelVisibility)

	// Channel favorites (per-user, requires auth; no admin role).
	r.Route("/favorites/channels", func(r chi.Router) {
		r.Get("/", iptvHandler.ListFavorites)
		r.Get("/ids", iptvHandler.ListFavoriteIDs)
		r.Put("/{channelId}", iptvHandler.AddFavorite)
		r.Delete("/{channelId}", iptvHandler.RemoveFavorite)
	})

	// Public IPTV
	r.Get("/iptv/public/countries", iptvHandler.PublicCountries)
	r.Get("/iptv/epg-catalog", iptvHandler.EPGCatalog)

	// Per-library EPG source list (read: user con library ACL;
	// mutations: admin-only, abajo).
	r.Get("/libraries/{id}/epg-sources", iptvHandler.ListEPGSources)

	// Unhealthy-channels admin surface: read gated por la
	// misma library ACL que el channel list; los endpoints de
	// mutación viven bajo el admin group abajo.
	r.Get("/libraries/{id}/channels/unhealthy", iptvHandler.ListUnhealthyChannels)
	r.Get("/libraries/{id}/channels/without-epg", iptvHandler.ListChannelsWithoutEPG)
	// Lightweight summary: sólo los tres counts que el admin
	// panel necesita en el first paint. Las heavy listas
	// unhealthy / without-epg cargan lazily, sólo cuando el
	// operador abre su tab.
	r.Get("/libraries/{id}/channels/health-summary", iptvHandler.ChannelHealthSummary)

	// IPTV scheduled jobs (M3U + EPG refresh automatizado).
	// Read: cualquier user con library ACL (para que el livetv
	// panel muestre el status del schedule). Mutations:
	// admin-only, en el group abajo.
	var iptvScheduleHandler *iptvhandler.IPTVScheduleHandler
	if deps.IPTV.Schedules != nil && deps.IPTV.Scheduler != nil {
		iptvScheduleHandler = iptvhandler.NewIPTVScheduleHandler(
			deps.IPTV.Schedules, deps.IPTV.Scheduler, deps.Catalog.Libraries, deps.Infra.Logger)
		r.Get("/libraries/{id}/schedule", iptvScheduleHandler.List)
	}

	// Admin IPTV operations (migración 055): can_manage_iptv.
	r.Group(func(r chi.Router) {
		if deps.Auth.Permissions != nil {
			r.Use(deps.Auth.Permissions.Require(authmodel.PermManageIPTV))
		} else {
			r.Use(auth.RequireAdmin)
		}
		r.Post("/iptv/preflight", iptvHandler.PreflightM3U)
		r.Post("/iptv/public/import", iptvHandler.ImportPublicIPTV)
		r.Post("/libraries/{id}/epg-sources", iptvHandler.AddEPGSource)
		r.Delete("/libraries/{id}/epg-sources/{sourceId}", iptvHandler.RemoveEPGSource)
		r.Patch("/libraries/{id}/epg-sources/reorder", iptvHandler.ReorderEPGSources)
		r.Post("/channels/{channelId}/reset-health", iptvHandler.ResetChannelHealth)
		r.Post("/channels/{channelId}/disable", iptvHandler.DisableChannel)
		r.Post("/channels/{channelId}/enable", iptvHandler.EnableChannel)
		r.Patch("/channels/{channelId}", iptvHandler.PatchChannel)
		// Override del logo del canal (URL externa o archivo
		// subido). El GET del logo (proxy) NO está aquí — vive
		// arriba con los demás endpoints de canal porque
		// cualquier usuario autenticado lo pide; sólo escritura
		// es admin-only.
		r.Put("/channels/{channelId}/logo", iptvHandler.SetChannelLogo)
		r.Post("/channels/{channelId}/logo/upload", iptvHandler.UploadChannelLogo)
		r.Delete("/channels/{channelId}/logo", iptvHandler.ClearChannelLogo)
		// Admin channel curation. Reorder, hide, restore M3U
		// order. Hidden HERE is a hard constraint: downstream
		// el per-user overlay sólo puede esconder más, no
		// surfacear lo que el admin quitó.
		r.Get("/libraries/{id}/channels/admin-view", iptvHandler.ListLibraryChannelsAdmin)
		r.Put("/libraries/{id}/channels/order", iptvHandler.ReplaceLibraryChannelOrder)
		r.Delete("/libraries/{id}/channels/order", iptvHandler.ResetLibraryChannelOrder)
		r.Get("/libraries/{id}/channels/order/presets", iptvHandler.ListChannelOrderPresets)
		r.Post("/libraries/{id}/channels/order/preset", iptvHandler.ApplyChannelOrderPreset)
		r.Put("/libraries/{id}/channels/{channelId}/admin-visibility", iptvHandler.SetLibraryChannelVisibility)
		r.Route("/libraries/{id}/iptv", func(r chi.Router) {
			r.Post("/refresh-m3u", iptvHandler.RefreshM3U)
			r.Post("/refresh-epg", iptvHandler.RefreshEPG)
			// Auto-discovery de logos contra iptv-org (database
			// pública con miles de canales mapeados por tvg-id
			// → logo URL).
			r.Post("/refresh-logos-from-iptv-org", iptvHandler.RefreshLogosFromIPTVOrg)
		})
		if iptvScheduleHandler != nil {
			r.Put("/libraries/{id}/schedule/{kind}", iptvScheduleHandler.Upsert)
			r.Delete("/libraries/{id}/schedule/{kind}", iptvScheduleHandler.Delete)
			r.Post("/libraries/{id}/schedule/{kind}/run", iptvScheduleHandler.RunNow)
		}
	})
}

// mountImagesPeopleStudiosCollections registra el surface relacionado
// con imagen y metadatos colaterales: thumbnails y selects de carátula
// per item, serve de fichero local, perfiles de cast/crew, studios
// browse, y colecciones (sagas Jellyfin-style). Reusa el fedImgSrv
// compartido con el peer poster proxy para que ambos vean la misma
// path-mapping store + thumbnail cache.
func mountImagesPeopleStudiosCollections(r chi.Router, deps Dependencies, fedImgSrv *media.ImageHandler, fedImageDir string) {
	if deps.Catalog.Images == nil || deps.Providers.Manager == nil || deps.Catalog.ExternalIDs == nil || fedImgSrv == nil {
		return
	}
	imageDir := fedImageDir
	imgHandler := fedImgSrv

	// Image management (nested under items)
	r.Route("/items/{id}/images", func(r chi.Router) {
		r.Get("/", imgHandler.List)
		r.Get("/available", imgHandler.Available)
		r.Put("/{type}/select", imgHandler.Select)
		r.Post("/{type}/upload", imgHandler.Upload)
		r.Put("/{imageId}/primary", imgHandler.SetPrimary)
		r.Put("/{imageId}/lock", imgHandler.SetLocked)
		r.Delete("/{imageId}", imgHandler.Delete)
	})

	// Serve local image files
	r.Get("/images/file/{id}", imgHandler.ServeFile)

	// Serve cast/crew profile photos. Vive junto al image
	// endpoint normal así que el cache + auth context matchean
	// exacto. Los People IDs son uuids; el handler valida que
	// el resolved on-disk path se queda dentro de imageDir
	// antes de servir.
	if deps.Catalog.People != nil {
		peopleHandler := media.NewPeopleHandler(deps.Catalog.People, imageDir, deps.Infra.Logger)
		r.Get("/people/{id}", peopleHandler.Get)
		r.Get("/people/{id}/thumb", peopleHandler.Thumb)
	}

	// Studios browse + detail. Powers el click-on-the-studio-
	// mark flow en las páginas de detalle de movie/series —
	// /studios/{slug} devuelve el studio header (logo, name)
	// plus cada item de este catálogo linked a él, sorted
	// year-desc.
	if deps.Catalog.Studios != nil {
		studioHandler := media.NewStudioHandler(deps.Catalog.Studios, deps.Infra.Logger)
		r.Get("/studios", studioHandler.List)
		r.Get("/studios/{slug}", studioHandler.Get)
	}

	// Movie collections (sagas Jellyfin-style). Backed por el
	// record TMDb belongs_to_collection en cada movie;
	// /collections/{id} rendea los miembros de la saga en
	// release order bajo un hero pulled del propio poster +
	// backdrop de la collection.
	if deps.Catalog.Collections != nil {
		var collectionOverrides media.CollectionImageOverrideRepo
		if deps.Catalog.CollectionImageOverrides != nil {
			collectionOverrides = deps.Catalog.CollectionImageOverrides
		}
		var collectionImages media.CollectionImageProvider
		if deps.Providers.Manager != nil {
			collectionImages = deps.Providers.Manager
		}
		collectionHandler := media.NewCollectionHandler(deps.Catalog.Collections, collectionOverrides, collectionImages, fedImageDir, deps.Infra.Audit, deps.Infra.Logger)
		r.Get("/collections", collectionHandler.List)
		r.Get("/collections/{id}", collectionHandler.Get)
		// Cualquier usuario autenticado puede GET el archivo
		// (img-src 'self' del CSP del proyecto lo requiere).
		r.Get("/collections/{id}/images/{type}/file", collectionHandler.ServeCollectionImage)
		// Override de carátula/fondo (migración 055): can_change_artwork.
		r.Group(func(r chi.Router) {
			if deps.Auth.Permissions != nil {
				r.Use(deps.Auth.Permissions.Require(authmodel.PermChangeArtwork))
			} else {
				r.Use(auth.RequireAdmin)
			}
			r.Get("/collections/{id}/images/{type}/available", collectionHandler.AvailableCollectionImages)
			r.Put("/collections/{id}/images/{type}", collectionHandler.SetCollectionImage)
			r.Post("/collections/{id}/images/{type}/upload", collectionHandler.UploadCollectionImage)
			r.Delete("/collections/{id}/images/{type}", collectionHandler.ClearCollectionImage)
		})
	}

	// Admin: batch refresh imágenes por library
	// Batch image refresh por librería (migración 055):
	// can_change_artwork. Reescritura masiva de carátulas vía
	// TMDb/Fanart — cae en "cambiar artwork" pese a tocar
	// varios items a la vez.
	r.Group(func(r chi.Router) {
		if deps.Auth.Permissions != nil {
			r.Use(deps.Auth.Permissions.Require(authmodel.PermChangeArtwork))
		} else {
			r.Use(auth.RequireAdmin)
		}
		r.Post("/libraries/{id}/images/refresh", imgHandler.RefreshLibraryImages)
	})
}

// mountProviders registra el surface de providers (metadata, images,
// subtitles). La parte read-only la usa el flujo identify del item
// detail; la parte de management (List + Update) está gated por
// can_manage_libraries — el sourcing de metadatos es config de
// instalación de librerías.
func mountProviders(r chi.Router, deps Dependencies) {
	if deps.Providers.Manager == nil {
		return
	}
	providerHandler := media.NewProviderHandler(deps.Providers.Manager, deps.Providers.Repo, deps.Infra.Logger)

	r.Get("/providers/search/metadata", providerHandler.SearchMetadata)
	r.Get("/providers/metadata/{externalId}", providerHandler.GetMetadata)
	r.Get("/providers/images", providerHandler.GetImages)
	r.Get("/providers/search/subtitles", providerHandler.SearchSubtitles)

	// Provider management (migración 055): can_manage_libraries.
	// El sourcing de metadatos es config de instalación de
	// librerías (qué TMDb key usar, qué providers activar), así
	// que cae bajo la misma capability que crear y editar
	// librerías.
	r.Group(func(r chi.Router) {
		if deps.Auth.Permissions != nil {
			r.Use(deps.Auth.Permissions.Require(authmodel.PermManageLibraries))
		} else {
			r.Use(auth.RequireAdmin)
		}
		r.Get("/providers", providerHandler.List)
		r.Put("/providers/{name}", providerHandler.Update)
	})
}

// mountTorrent registra el surface del motor de torrent-streaming legal.
// Gateado por deps.Torrent.Manager (nil cuando torrent.enabled=false en
// config) — sin manager no se monta ninguna ruta. Vive dentro del grupo
// autenticado, así que ambos endpoints exigen sesión.
func mountTorrent(r chi.Router, deps Dependencies) {
	// El motor de streaming y el agregador de fuentes son independientes:
	// si no hay ninguno de los dos, no hay nada que montar.
	if deps.Torrent.Manager == nil && deps.Torrent.Sources == nil {
		return
	}
	// adminCheck nil → default claims-role gate: only admins may START a
	// torrent (spend bandwidth); any authenticated user can play one
	// that's already active. The metadata searcher (TMDb) enriches
	// /discover; nil when no provider is configured.
	var meta torrenthandler.MetadataSearcher
	if deps.Providers.Manager != nil {
		meta = deps.Providers.Manager
	}
	var sources torrenthandler.SourceSearcher
	if deps.Torrent.Sources != nil {
		sources = deps.Torrent.Sources
	}
	var vod torrenthandler.VODPreparer
	if deps.Torrent.VOD != nil {
		vod = deps.Torrent.VOD
	}
	h := torrenthandler.NewHandler(deps.Torrent.Manager, sources, meta, vod, nil, deps.Infra.Logger)
	r.Route("/torrent", func(r chi.Router) {
		// Streaming surface (Internet Archive search + magnet playback).
		if deps.Torrent.Manager != nil {
			r.Get("/search", h.Search)
			r.Get("/stream", h.Stream)
			// Play decision (direct vs HLS remux) + HLS output of the remux.
			r.Get("/play", h.Play)
			if deps.Torrent.VOD != nil {
				r.Get("/hls/{infohash}/index.m3u8", h.HLSPlaylist)
				r.Get("/hls/{infohash}/{segment}", h.HLSSegment)
			}
		}
		// Discovery grid (TMDb posters) — needs a metadata provider.
		if meta != nil {
			r.Get("/discover", h.Discover)
		}
		// Torznab source aggregation: free-text search + by IMDb id.
		if deps.Torrent.Sources != nil {
			r.Get("/sources/search", h.SourcesSearch)
			r.Get("/sources/movie/{imdbId}", h.SourcesMovie)
			r.Get("/sources/series/{imdbId}", h.SourcesSeries)
			// Discovery → sources (resolves TMDb pick to imdbid).
			if meta != nil {
				r.Get("/discover/sources", h.DiscoverSources)
			}
		}
		// Download to library: needs the engine (download) + a library to
		// land in + rescan. Admin-only (enforced in the handler).
		if deps.Torrent.Manager != nil && deps.Catalog.Libraries != nil {
			dh := torrenthandler.NewDownloadHandler(
				deps.Torrent.Manager,
				torrentLibraryTarget{svc: deps.Catalog.Libraries},
				nil, deps.Infra.Logger,
			)
			r.Post("/download", dh.Create)
			r.Get("/downloads", dh.List)
			r.Delete("/downloads/{id}", dh.Delete)
		}
	})

	// Admin indexer management (Prowlarr/Torznab): plug-and-play CRUD +
	// live status + connection tester, persisted in DB. Admin-only.
	if deps.Torrent.IndexerStore != nil {
		var inv torrenthandler.Invalidator
		if deps.Torrent.Sources != nil {
			inv = deps.Torrent.Sources
		}
		ah := torrenthandler.NewIndexerAdminHandler(deps.Torrent.IndexerStore, inv, deps.Infra.Logger)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireAdmin)
			r.Get("/admin/indexers", ah.List)
			r.Post("/admin/indexers", ah.Create)
			r.Put("/admin/indexers/{id}", ah.Update)
			r.Delete("/admin/indexers/{id}", ah.Delete)
			r.Post("/admin/indexers/test", ah.Test)
		})
	}
}
