package media

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

// StreamHandler sirve la reproducción: playlists HLS y segmentos
// (stream_segment.go), fichero directo y subtítulos (stream_subtitles.go).
type StreamHandler struct {
	manager        handlers.StreamManagerService
	items          handlers.ItemRepository
	streams        handlers.MediaStreamRepository
	externalIDs    handlers.ExternalIDRepository
	providers      handlers.ProviderManager
	access         handlers.LibraryAccessService
	settings       settingsReader
	baseURLDefault string
	logger         *slog.Logger

	// Vacío = sin caché: se extrae en cada petición.
	subtitleCacheDir string
	// stream.ExtractSubtitlesVTT salvo en tests.
	extractSubtitles func(ctx context.Context, inputPath string, outputs map[int]string) error
	// Un lock por fichero: la segunda petición espera y encuentra la caché llena.
	subtitleLocks sync.Map
}

// NewStreamHandler crea el handler. externalIDs, providers, access y
// settings pueden ser nil (los endpoints que los necesitan responden 503
// o dejan pasar, según el caso).
func NewStreamHandler(
	manager handlers.StreamManagerService,
	items handlers.ItemRepository,
	streams handlers.MediaStreamRepository,
	externalIDs handlers.ExternalIDRepository,
	providers handlers.ProviderManager,
	access handlers.LibraryAccessService,
	settings settingsReader,
	baseURL string,
	logger *slog.Logger,
) *StreamHandler {
	return &StreamHandler{
		manager:        manager,
		items:          items,
		streams:        streams,
		externalIDs:    externalIDs,
		providers:      providers,
		access:         access,
		settings:       settings,
		baseURLDefault: strings.TrimRight(baseURL, "/"),
		logger:         logger.With("module", "stream-handler"),
	}
}

// segmentDurationSeconds es el -hls_time de ffmpeg y la duración que
// declara el manifest sintético: si cambia uno, cambia el otro.
const segmentDurationSeconds float64 = 6

// keyframeWarmer lo implementa *stream.Manager (los fakes de test no).
type keyframeWarmer interface {
	WarmKeyframes(path string)
}

// longResponse quita el límite de escritura de 30 s: un segmento puede
// tardar más con la aceleración por hardware en frío.
func longResponse(w http.ResponseWriter) {
	_ = handlers.DisableWriteDeadline(w)
}

// loadItem lee el item de la ruta y comprueba que el usuario puede ver su
// biblioteca. Sin acceso responde 404, como si no existiera. nil = respuesta
// ya escrita.
func (h *StreamHandler) loadItem(w http.ResponseWriter, r *http.Request) *librarymodel.Item {
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return nil
	}
	item, err := h.items.GetByID(r.Context(), itemID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return nil
	}
	if !h.authorizeItem(w, r, item) {
		return nil
	}
	return item
}

func (h *StreamHandler) authorizeItem(w http.ResponseWriter, r *http.Request, item *librarymodel.Item) bool {
	if h.access == nil || handlers.CanAccessLibrary(r, h.access, h.logger, item.LibraryID) {
		return true
	}
	handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "item not found")
	return false
}

func requireClaims(w http.ResponseWriter, r *http.Request) *auth.Claims {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
	}
	return claims
}

// trackSelection lee ?audio= y ?subtitle= (índices por tipo). -1 si no
// vienen o no son válidos. Tienen que viajar en todas las URLs de la
// sesión: forman parte de su clave.
func trackSelection(r *http.Request) (audio, subtitle int) {
	return queryIndex(r, "audio"), queryIndex(r, "subtitle")
}

func queryIndex(r *http.Request, name string) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && v >= 0 {
		return v
	}
	return -1
}

func trackQuery(audio, subtitle int) string {
	var params []string
	if audio >= 0 {
		params = append(params, fmt.Sprintf("audio=%d", audio))
	}
	if subtitle >= 0 {
		params = append(params, fmt.Sprintf("subtitle=%d", subtitle))
	}
	if len(params) == 0 {
		return ""
	}
	return "?" + strings.Join(params, "&")
}

// effectiveBaseURL: la del panel de ajustes si existe, si no la del YAML.
func (h *StreamHandler) effectiveBaseURL(ctx context.Context) string {
	if h.settings == nil {
		return h.baseURLDefault
	}
	value, err := h.settings.GetOr(ctx, "server.base_url", h.baseURLDefault)
	if err != nil {
		h.logger.Warn("read base_url override", "error", err)
		return h.baseURLDefault
	}
	return strings.TrimRight(value, "/")
}

// Info dice cómo se va a reproducir el item (direct play, remux o transcode).
func (h *StreamHandler) Info(w http.ResponseWriter, r *http.Request) {
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	mediaStreams, err := h.streams.ListByItem(r.Context(), item.ID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	// Debe coincidir con lo que luego elija StartSession, incluido el
	// interruptor force_direct_play y la pista de audio que va a sonar.
	var decision stream.PlaybackDecision
	if h.settings != nil {
		if v, _ := h.settings.GetOr(r.Context(), "playback.force_direct_play", "false"); v == "true" {
			decision = stream.DecideForceDirectPlay(item, mediaStreams)
		}
	}
	if decision.Method == "" {
		decision = stream.Decide(item, mediaStreams, stream.CapabilitiesFromRequest(r), "", queryIndex(r, "audio"))
	}

	// Si va a ser remux, adelantar el índice de keyframes para que la
	// sesión salga ya por segmentos exactos.
	if decision.Method == stream.MethodDirectStream {
		if warmer, ok := h.manager.(keyframeWarmer); ok {
			warmer.WarmKeyframes(item.Path)
		}
	}

	handlers.RespondData(w, http.StatusOK, map[string]any{
		"item_id":     item.ID,
		"method":      decision.Method,
		"video_codec": decision.VideoCodec,
		"audio_codec": decision.AudioCodec,
		"container":   decision.Container,
		"profiles":    stream.ProfileNames(),
	})
}

// MasterPlaylist devuelve la playlist HLS con una variante por calidad.
func (h *StreamHandler) MasterPlaylist(w http.ResponseWriter, r *http.Request) {
	longResponse(w)
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	audio, subtitle := trackSelection(r)

	// No anunciar calidades por encima de la fuente: hls.js gastaría
	// huecos de transcode en reescalados inútiles (PB-10). 0 = sin filtro.
	sourceHeight := 0
	if mediaStreams, err := h.streams.ListByItem(r.Context(), item.ID); err == nil {
		for _, s := range mediaStreams {
			if s.StreamType == "video" && s.Height > sourceHeight {
				sourceHeight = s.Height
			}
		}
	}

	profiles := []string{"1080p", "720p", "480p", "360p"}
	playlist := stream.GenerateMasterPlaylist(item.ID, h.effectiveBaseURL(r.Context()), profiles, audio, subtitle, sourceHeight)
	writePlaylist(w)
	_, _ = fmt.Fprint(w, playlist)
}

// QualityPlaylist arranca (o reutiliza) la sesión de una calidad y
// devuelve su playlist.
func (h *StreamHandler) QualityPlaylist(w http.ResponseWriter, r *http.Request) {
	longResponse(w)
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}
	claims := requireClaims(w, r)
	if claims == nil {
		return
	}
	// Autorizar antes de arrancar nada: el handler de segmentos solo mira
	// que la sesión exista.
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	audio, subtitle := trackSelection(r)
	startTime, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)

	ms, err := h.manager.StartSession(r.Context(), stream.StartSessionRequest{
		UserID:           claims.UserID,
		ItemID:           item.ID,
		ProfileName:      quality,
		Caps:             stream.CapabilitiesFromRequest(r),
		StartTime:        startTime,
		AudioStreamIndex: audio,
		BurnSubIndex:     subtitle,
	})
	if err != nil {
		h.logger.Error("failed to start session", "error", err)
		handlers.HandleServiceError(w, r, err)
		return
	}
	if ms.Decision.Method == stream.MethodDirectPlay {
		http.Redirect(w, r, fmt.Sprintf("%s/api/v1/stream/%s/direct", h.effectiveBaseURL(r.Context()), item.ID), http.StatusTemporaryRedirect)
		return
	}

	// Manifest VOD completo desde el principio: así hls.js deja saltar a
	// cualquier punto y los segmentos que faltan se generan al pedirlos.
	segmentTpl := fmt.Sprintf("/api/v1/stream/%s/%s/segment%%05d.ts%s", item.ID, quality, trackQuery(audio, subtitle))
	if plan := ms.SegmentPlan(); plan != nil {
		// Remux por segmentos: duraciones reales, cortadas en keyframes.
		writePlaylist(w)
		_, _ = w.Write([]byte(plan.Manifest(segmentTpl)))
		return
	}
	if item.DurationTicks > 0 {
		duration := float64(item.DurationTicks) / 10_000_000
		writePlaylist(w)
		_, _ = w.Write([]byte(stream.SynthesizeVODManifest(duration, segmentDurationSeconds, segmentTpl)))
		return
	}

	// Sin duración conocida (raro) no hay manifest sintético: se sirve el
	// que va escribiendo ffmpeg y no se puede saltar.
	manifestPath := ms.ManifestPath()
	if err := waitForFile(r.Context(), manifestPath, 10*time.Second); err != nil {
		handlers.HandleServiceError(w, r, domain.NewTranscodePending())
		return
	}
	writePlaylist(w)
	http.ServeFile(w, r, manifestPath)
}

func writePlaylist(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", handlers.CacheControlNoCache)
}

// DirectPlay sirve el fichero original con soporte de rangos.
func (h *StreamHandler) DirectPlay(w http.ResponseWriter, r *http.Request) {
	longResponse(w)
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	// IsAvailable solo se actualiza al escanear: si el fichero acaba de
	// desaparecer, ServeFile respondería un 404 en texto plano (PB-25).
	if item.Path == "" || !item.IsAvailable {
		handlers.RespondError(w, r, http.StatusNotFound, "FILE_NOT_FOUND", "media file not available")
		return
	}
	if _, err := os.Stat(item.Path); err != nil {
		handlers.RespondError(w, r, http.StatusNotFound, "FILE_NOT_FOUND", "media file not available")
		return
	}
	w.Header().Set("Content-Type", containerToMIME(item.Container))
	http.ServeFile(w, r, item.Path)
}

// StopSession para todas las sesiones del usuario para ese item: el
// reproductor no sabe cuántas variantes (calidad, pista) dejó abiertas.
func (h *StreamHandler) StopSession(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	claims := requireClaims(w, r)
	if claims == nil {
		return
	}
	h.manager.StopSessionsByItem(claims.UserID, itemID)
	w.WriteHeader(http.StatusNoContent)
}

func containerToMIME(container string) string {
	for _, p := range strings.Split(container, ",") {
		switch strings.TrimSpace(p) {
		case "mp4", "mov":
			return "video/mp4"
		case "webm":
			return "video/webm"
		case "matroska", "mkv":
			return "video/x-matroska"
		case "avi":
			return "video/x-msvideo"
		case "mpegts", "ts":
			return "video/mp2t"
		}
	}
	return "video/mp4"
}
