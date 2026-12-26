package iptvhandler

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	"hubplay/internal/iptv"
	iptvmodel "hubplay/internal/iptv/model"
	"hubplay/internal/nowplaying"
)

// channelBrowseOps es el contrato mínimo para el surface de canales
// (listado, detalle, groups, schedule, streaming).
type channelBrowseOps interface {
	GetChannels(ctx context.Context, libraryID string, activeOnly bool) ([]*iptvmodel.Channel, error)
	GetChannelsForUser(ctx context.Context, libraryID, userID string, activeOnly bool) ([]*iptvmodel.Channel, error)
	GetChannelsForUserPersonalisation(ctx context.Context, libraryID, userID string) ([]*iptvmodel.Channel, error)
	WithoutRepeated(ctx context.Context, libraryID, userID string, canSee func(libraryID string) bool, channels []*iptvmodel.Channel) ([]*iptvmodel.Channel, error)
	GetAllChannelsForUser(ctx context.Context, userID string, canSee func(libraryID string) bool, includeHidden bool) ([]*iptvmodel.Channel, error)
	ChannelsOnAir(ctx context.Context, userID string, canSee func(libraryID string) bool) ([]*iptvmodel.Channel, error)
	GetChannel(ctx context.Context, id string) (*iptvmodel.Channel, error)
	GetGroups(ctx context.Context, libraryID string) ([]string, error)
	GetSchedule(ctx context.Context, channelID string, from, to time.Time) ([]*iptvmodel.EPGProgram, error)
	ChannelLibraries(ctx context.Context, channelIDs []string) (map[string]string, error)
	GetBulkSchedule(ctx context.Context, channelIDs []string, from, to time.Time) (map[string][]*iptvmodel.EPGProgram, error)
	NowPlaying(ctx context.Context, channelID string) (*iptvmodel.EPGProgram, error)
	ListChannelOverrides(ctx context.Context, userID string) ([]iptvmodel.UserChannelOrderEntry, error)
	GetChannelLogoOverride(ctx context.Context, channelID string) (*iptvmodel.ChannelLogoOverride, error)
	GetChannelEPGIcon(ctx context.Context, channelID string) (string, error)
}

type iptvChannelHandler struct {
	svc       channelBrowseOps
	proxy     handlers.IPTVStreamProxyService
	transmux  handlers.IPTVTransmuxer
	logoCache *iptv.LogoCache
	imageDir  string
	access    handlers.LibraryAccessService
	logger    *slog.Logger
	playing   *nowplaying.Tracker
}

// ListChannels returns the channels for a library, with the caller's
// per-user order + hidden overlay applied (admins included — they
// can personalise their view too without losing the global defaults).
//
// `?include_hidden=true` is an opt-in for the personalisation panel
// itself, which needs to show every channel (including the ones the
// user has hidden) so the toggle remains reachable.
func (h *iptvChannelHandler) ListChannels(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, libraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	activeOnly := r.URL.Query().Get("active") != "false"
	includeHidden := r.URL.Query().Get("include_hidden") == "true"

	userID := ""
	if claims := auth.GetClaims(r.Context()); claims != nil {
		userID = claims.UserID
	}

	var (
		channels []*iptvmodel.Channel
		err      error
	)
	switch {
	case userID == "":
		// Admin/system caller sin auth: lista cruda sin overlays.
		channels, err = h.svc.GetChannels(r.Context(), libraryID, activeOnly)
	case includeHidden:
		// Panel /live-tv/customize: necesita TODAS las rows (incluso
		// las hidden por el usuario) ordenadas según SU overlay personal
		// — no según el admin. Antes este path caía al GetChannels
		// crudo y la página mostraba el orden del admin aunque el
		// usuario ya tuviera personalización, que era exactamente lo
		// contrario de lo que el panel debe enseñar.
		channels, err = h.svc.GetChannelsForUserPersonalisation(r.Context(), libraryID, userID)
	default:
		channels, err = h.svc.GetChannelsForUser(r.Context(), libraryID, userID, activeOnly)
	}
	if err == nil && userID != "" {
		channels, err = h.svc.WithoutRepeated(r.Context(), libraryID, userID, libraryAccess(r, h.access, h.logger), channels)
	}
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	handlers.RespondData(w, http.StatusOK, h.channelList(r.Context(), channels, userID, includeHidden))
}

// ListAllChannels son los canales de todas las listas que ve el usuario, en
// un solo orden. `?include_hidden=true` como en ListChannels.
func (h *iptvChannelHandler) ListAllChannels(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondAppError(w, r.Context(), domain.NewUnauthorized("auth required"))
		return
	}
	includeHidden := r.URL.Query().Get("include_hidden") == "true"
	channels, err := h.svc.GetAllChannelsForUser(r.Context(), claims.UserID, libraryAccess(r, h.access, h.logger), includeHidden)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, h.channelList(r.Context(), channels, claims.UserID, includeHidden))
}

// channelList son los canales tal como se mandan. Con includeHidden llevan
// además lo que el usuario ha cambiado en cada uno.
func (h *iptvChannelHandler) channelList(ctx context.Context, channels []*iptvmodel.Channel, userID string, includeHidden bool) []channelDTO {
	own := map[string]iptvmodel.UserChannelOrderEntry{}
	if includeHidden && userID != "" {
		overrides, _ := h.svc.ListChannelOverrides(ctx, userID)
		for _, o := range overrides {
			own[o.ChannelID] = o
		}
	}
	result := make([]channelDTO, 0, len(channels))
	for _, ch := range channels {
		dto := toChannelDTO(ch, "/api/v1/channels/"+ch.ID+"/stream")
		dto.Hidden = own[ch.ID].Hidden
		dto.UserPosition = own[ch.ID].Position
		result = append(result, dto)
	}
	return result
}

// GetChannel returns a single channel.
func (h *iptvChannelHandler) GetChannel(w http.ResponseWriter, r *http.Request) {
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

	// Get now playing
	nowPlaying, _ := h.svc.NowPlaying(r.Context(), channelID)

	// Detail endpoint omits stream_url; clients hit /channels/{id}/stream directly.
	dto := toChannelDTO(ch, "")

	// Use a wrapping map so the now_playing extension lives outside the
	// typed DTO — it's optional per-channel and specific to the detail view.
	resp := map[string]any{
		"id":            dto.ID,
		"name":          dto.Name,
		"number":        dto.Number,
		"group_name":    dto.GroupName,
		"category":      dto.Category,
		"logo_url":      dto.LogoURL,
		"logo_initials": dto.LogoInitials,
		"logo_bg":       dto.LogoBg,
		"logo_fg":       dto.LogoFg,
		"tvg_id":        dto.TvgID,
		"language":      dto.Language,
		"country":       dto.Country,
		"is_active":     dto.IsActive,
	}

	if nowPlaying != nil {
		resp["now_playing"] = map[string]any{
			"title":       nowPlaying.Title,
			"description": nowPlaying.Description,
			"category":    nowPlaying.Category,
			"start_time":  nowPlaying.StartTime,
			"end_time":    nowPlaying.EndTime,
		}
	}

	handlers.RespondData(w, http.StatusOK, resp)
}

// Groups returns channel group names for a library.
func (h *iptvChannelHandler) Groups(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, libraryID) {
		iptvDenyForbidden(w, r)
		return
	}

	groups, err := h.svc.GetGroups(r.Context(), libraryID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	handlers.RespondData(w, http.StatusOK, groups)
}

// ChannelLogo serves the cached upstream logo for a channel through
// a same-origin URL. The frontend always renders <img> against this
// endpoint so a strict img-src CSP doesn't have to whitelist every
// random image-host the M3U happens to use, and no upstream host
// gets to track the user.
//
// 404 is the right status for "no logo to show" — empty upstream
// URL, fetch failure, SSRF rejection, non-image response. The React
// `<ChannelCard>` has an onError handler that swaps to the
// initials/colour avatar, so the UI degrades gracefully without
// any extra client wiring.
func (h *iptvChannelHandler) ChannelLogo(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if h.logoCache == nil {
		// Negative-cache: el estado del cache no cambia sin reiniciar el
		// server, así que el navegador puede recordar el 404.
		w.Header().Set("Cache-Control", handlers.CacheControlNegative)
		handlers.RespondError(w, r, http.StatusNotFound, "NO_LOGO", "logo cache disabled")
		return
	}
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

	// Cascada de resolución del logo:
	//   1. override.logo_file → fichero local subido por el admin
	//   2. override.logo_url  → URL externa pegada por el admin
	//   3. channels.logo_url  → tvg-logo del M3U
	// El override desempata frente al M3U porque la intención del admin
	// (rematch manual) siempre gana.
	effectiveLogoURL := ch.LogoURL
	if override, oErr := h.svc.GetChannelLogoOverride(r.Context(), channelID); oErr == nil && override != nil {
		if override.LogoFile != "" && h.imageDir != "" {
			// Local file route: bypass el cache remoto, sirve directo
			// desde disco. El basename ya fue validado en el upload
			// (IsSafePathSegment) así que no puede ser path traversal.
			serveLocalChannelLogo(w, r, h.imageDir, h.logger, channelID, override.LogoFile)
			return
		}
		if override.LogoURL != "" {
			effectiveLogoURL = override.LogoURL
		}
	}

	// Último fallback antes del 404: el icono que el EPG haya recolectado
	// para programas de este canal (XMLTV `<icon>`). Cubre el caso muy
	// común de feeds M3U sin tvg-logo cuyo XMLTV asociado sí trae
	// iconos por canal. Mismo cache remoto + proxy CSP que el resto.
	if effectiveLogoURL == "" {
		if epgIcon, eErr := h.svc.GetChannelEPGIcon(r.Context(), channelID); eErr == nil && epgIcon != "" {
			effectiveLogoURL = epgIcon
		}
	}

	if effectiveLogoURL == "" {
		// Negative-cache el 404: ver CacheControlNegative. Evita que el
		// navegador re-pida el logo del mismo canal en cada render.
		w.Header().Set("Cache-Control", handlers.CacheControlNegative)
		handlers.RespondError(w, r, http.StatusNotFound, "NO_LOGO", "channel has no upstream logo")
		return
	}

	path, err := h.logoCache.Path(r.Context(), effectiveLogoURL)
	if err != nil {
		// Fetch / SSRF / decode failures collapse to 404 by design:
		// the frontend's onError fallback is the right answer for
		// every "no logo to show" condition. The cache logs at
		// debug, so operators still have visibility.
		//
		// Negative-cache (1h): sin esto cada <img> del mismo canal
		// (hero + rejilla + mini-player) re-pide el 404 y el server
		// reintenta el fetch upstream lento (~3s) en bucle.
		w.Header().Set("Cache-Control", handlers.CacheControlNegative)
		handlers.RespondError(w, r, http.StatusNotFound, "LOGO_UNAVAILABLE", "could not fetch upstream logo")
		return
	}

	h.serveCachedImage(w, r, channelID, path)
}

// ProgramImage sirve la imagen que da la guía para lo que se emite ahora en
// el canal, desde nuestro origen como los logos. 404 si no hay.
func (h *iptvChannelHandler) ProgramImage(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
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
	noImage := func() {
		w.Header().Set("Cache-Control", handlers.CacheControlNegative)
		handlers.RespondError(w, r, http.StatusNotFound, "NO_PROGRAM_IMAGE", "no image for the current program")
	}
	program, err := h.svc.NowPlaying(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if h.logoCache == nil || program == nil || program.IconURL == "" {
		noImage()
		return
	}
	path, err := h.logoCache.ProgramPath(r.Context(), program.IconURL)
	if err != nil {
		noImage()
		return
	}
	h.serveCachedImage(w, r, channelID, path)
}

func (h *iptvChannelHandler) serveCachedImage(w http.ResponseWriter, r *http.Request, channelID, path string) {
	f, err := os.Open(path)
	if err != nil {
		h.logger.Error("logo cache read", "channel", channelID, "path", path, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "LOGO_READ_FAILED", "could not read cached logo")
		return
	}
	defer f.Close() //nolint:errcheck

	info, err := f.Stat()
	if err != nil {
		h.logger.Error("logo cache stat", "channel", channelID, "path", path, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "LOGO_STAT_FAILED", "")
		return
	}

	// Sniff content-type from the first 512 bytes, then rewind.
	// We can't trust the upstream Content-Type (some hosts mis-tag
	// PNGs as octet-stream) and storing the type alongside the
	// cache file would mean a sidecar metadata format we'd have to
	// maintain. Reading 512 bytes is cheaper than that, and
	// http.ServeContent picks up from there.
	var head [512]byte
	n, _ := f.Read(head[:])
	contentType := http.DetectContentType(head[:n])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		h.logger.Error("logo cache seek", "channel", channelID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "LOGO_SEEK_FAILED", "")
		return
	}

	w.Header().Set("Content-Type", contentType)
	// max-age=86400 is a day; channel logos are extremely stable in
	// practice (branding assets, not live data) and a stale logo is
	// the cheapest possible bug. ServeContent honours
	// If-Modified-Since for conditional requests, so the actual
	// bytes are usually only sent once per browser cache lifetime.
	w.Header().Set("Cache-Control", handlers.CacheControlDailyPublic)
	http.ServeContent(w, r, "", info.ModTime(), f)
}
