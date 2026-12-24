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

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/nowplaying"
	"hubplay/internal/stream"
)

// StreamHandler sirve la reproducción: playlists HLS y segmentos
// (stream_segment.go), fichero directo y subtítulos (stream_subtitles.go).
type StreamHandler struct {
	manager        handlers.StreamManagerService
	items          handlers.ItemRepository
	streams        handlers.MediaStreamRepository
	access         handlers.ItemVisibility
	settings       settingsReader
	baseURLDefault string
	logger         *slog.Logger
	playing        *nowplaying.Tracker

	// Vacío = sin caché: se extrae en cada petición.
	subtitleCacheDir string
	// stream.ExtractSubtitlesVTT salvo en tests.
	extractSubtitles func(ctx context.Context, inputPath string, outputs map[int]string) error
	// Un lock por fichero: la segunda petición espera y encuentra la caché llena.
	subtitleLocks sync.Map
}

// NewStreamHandler crea el handler. access y settings pueden ser nil (los endpoints que los necesitan responden 503
// o dejan pasar, según el caso).
func NewStreamHandler(
	manager handlers.StreamManagerService,
	items handlers.ItemRepository,
	streams handlers.MediaStreamRepository,
	access handlers.ItemVisibility,
	settings settingsReader,
	baseURL string,
	logger *slog.Logger,
) *StreamHandler {
	return &StreamHandler{
		manager:        manager,
		items:          items,
		streams:        streams,
		access:         access,
		settings:       settings,
		baseURLDefault: strings.TrimRight(baseURL, "/"),
		logger:         logger.With("module", "stream-handler"),
	}
}

// keyframeWarmer lo implementa *stream.Manager (los fakes de test no).
type keyframeWarmer interface {
	WarmKeyframes(path string)
}

// longResponse quita el límite de escritura de 30 s: un segmento puede
// tardar más con la aceleración por hardware en frío.
func longResponse(w http.ResponseWriter) {
	_ = handlers.DisableWriteDeadline(w)
}

// loadItem lee el item de la ruta y comprueba que el usuario puede verlo. Sin acceso responde 404, como si no existiera. nil = respuesta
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
	if !authorizeItem(w, r, h.access, h.logger, item.ID) {
		return nil
	}
	return item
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

// capsParam lleva en las URLs de los segmentos la parte de la clave de
// sesión que sale de la cabecera de capacidades: un cliente que solo la
// mande con la playlist no encontraría su sesión.
const capsParam = "caps"

// sharedParam: la conversión vale para todos los que la pidan igual (los
// canales de HubPlay TV: los ven varios a la vez y por el mismo punto).
const sharedParam = "shared"

func isShared(r *http.Request) bool { return r.URL.Query().Get(sharedParam) == "1" }

func segmentQuery(audio, subtitle int, capsKey string, shared bool) string {
	params := []string{capsParam + "=" + capsKey}
	if audio >= 0 {
		params = append(params, fmt.Sprintf("audio=%d", audio))
	}
	if subtitle >= 0 {
		params = append(params, fmt.Sprintf("subtitle=%d", subtitle))
	}
	if shared {
		params = append(params, sharedParam+"=1")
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
	qualities := stream.Qualities(mediaStreams)
	if h.settings != nil {
		if v, _ := h.settings.GetOr(r.Context(), "playback.force_direct_play", "false"); v == "true" {
			decision = stream.DecideForceDirectPlay(item, mediaStreams)
			qualities = []string{}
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
		"profiles":    qualities,
		// La pista que suena en /direct: el navegador no sabe cambiarla, así
		// que para otra la web pide HLS.
		"default_audio": stream.DefaultAudioOrdinal(mediaStreams),
	})
}

// MasterPlaylist devuelve la playlist HLS principal. ?quality=720p fija esa
// calidad; sin él, automática.
func (h *StreamHandler) MasterPlaylist(w http.ResponseWriter, r *http.Request) {
	longResponse(w)
	item := h.loadItem(w, r)
	if item == nil {
		return
	}
	audio, subtitle := trackSelection(r)

	mediaStreams, err := h.streams.ListByItem(r.Context(), item.ID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	variants := h.manager.Variants(r.Context(), item, mediaStreams, stream.StartSessionRequest{
		ProfileName:      r.URL.Query().Get("quality"),
		Caps:             stream.CapabilitiesFromRequest(r),
		AudioStreamIndex: audio,
		BurnSubIndex:     subtitle,
	})
	playlist := stream.GenerateMasterPlaylist(item.ID, h.effectiveBaseURL(r.Context()), variants, audio, subtitle, isShared(r))
	handlers.WritePlaylistHeaders(w)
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
	claims := handlers.RequireClaims(w, r)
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

	caps := stream.CapabilitiesFromRequest(r)
	ms, err := h.manager.StartSession(r.Context(), stream.StartSessionRequest{
		UserID:           claims.UserID,
		ItemID:           item.ID,
		ProfileName:      quality,
		Caps:             caps,
		StartTime:        startTime,
		AudioStreamIndex: audio,
		BurnSubIndex:     subtitle,
		Viewer:           claims.SessionID,
		Shared:           isShared(r),
	})
	if err != nil {
		h.logger.Error("failed to start session", "error", err)
		handlers.HandleServiceError(w, r, err)
		return
	}
	segmentTpl := fmt.Sprintf("/api/v1/stream/%s/%s/segment%%05d.ts%s", item.ID, quality, segmentQuery(audio, subtitle, caps.Key(), isShared(r)))
	handlers.ServeQualityPlaylist(w, r, ms, item.DurationTicks, segmentTpl)
}

// WithNowPlaying apunta quién ve el fichero original: no pasa por el manager.
func (h *StreamHandler) WithNowPlaying(t *nowplaying.Tracker) *StreamHandler {
	h.playing = t
	return h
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
	if claims := auth.GetClaims(r.Context()); claims != nil {
		defer h.playing.Serve(nowplaying.Key{UserID: claims.UserID, Kind: nowplaying.KindItem, ID: item.ID})()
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
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	h.manager.StopSessionsByItem(claims.UserID, itemID, claims.SessionID)
	h.playing.Left(nowplaying.Key{UserID: claims.UserID, Kind: nowplaying.KindItem, ID: itemID})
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
