package online

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	"hubplay/internal/torrentstream"
)

type Streamer interface {
	StreamsReport(ctx context.Context, typ, id string, anyLang bool) (addons.StreamsResult, error)
	Source(ctx context.Context, key string) (*addons.HTTPSource, error)
	Torrent(key string) (addons.TorrentRef, bool)
	Limited() []addons.Limited
	// LanguagesFor: los idiomas que se exigen a esa fuente (vacío: todos).
	LanguagesFor(key string) []string
	// WrongLanguage: la fuente no los tenía; no se vuelve a ofrecer.
	WrongLanguage(key string)
	// MarkDead: el torrent no arrancó; no se vuelve a ofrecer un rato.
	MarkDead(key string, err error)
	HLS(ctx context.Context, key, ref, rng string) (*addons.HLSResponse, error)
}

// VOD: lo que se usa del transmux (directo / remux / recodificar).
type VOD interface {
	Prepare(ctx context.Context, sess torrentstream.Playable) (torrentstream.PlayResult, error)
	PlaylistPath(key string) (string, bool)
	SegmentPath(key, segment string) (string, bool)
	Stop(key string)
	// ReencodeAuto: se recodifica sin pedirlo (hay GPU).
	ReencodeAuto() bool
}

// Player sirve las fuentes de streaming de los add-ons. La web pide la
// lista y prueba una tras otra: si una falla, pasa a la siguiente.
type Player struct {
	st       Streamer
	vod      VOD      // nil sin ffmpeg: todo va directo
	torrents Torrents // nil sin torrent.enabled
	users    UserGetter
	logger   *slog.Logger
	stall    time.Duration // torrentStall; los tests lo bajan

	viewers *viewers
	grace   time.Duration // torrentGrace; los tests lo bajan

	spareAfter time.Duration // los tests lo bajan
}

func NewPlayer(st Streamer, vod VOD, users UserGetter, logger *slog.Logger) *Player {
	return &Player{st: st, vod: vod, users: users, logger: logger.With("module", "online-player"),
		stall: torrentStall, viewers: newViewers(), grace: torrentGrace, spareAfter: spareAfter}
}

// source: la fuente de una clave, enlace o torrent.
func (p *Player) source(ctx context.Context, key string) (torrentstream.Playable, error) {
	if ref, ok := p.st.Torrent(key); ok {
		if p.torrents == nil {
			return nil, addons.ErrNoStream // sin motor no se ofrecen
		}
		return p.torrents.Open(ctx, ref)
	}
	src, err := p.st.Source(ctx, key)
	if err != nil {
		return nil, err
	}
	return src, nil
}

// sequential: la fuente no admite rangos (solo un enlace puede).
func sequential(src torrentstream.Playable) bool {
	s, ok := src.(torrentstream.SequentialSource)
	return ok && s.Sequential()
}

func (p *Player) allowed(w http.ResponseWriter, r *http.Request) bool {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.HandleServiceError(w, r, domain.NewUnauthorized(""))
		return false
	}
	u, err := p.users.GetByID(r.Context(), claims.UserID)
	if err == nil && u != nil && u.MaxContentRating != "" {
		handlers.HandleServiceError(w, r, domain.NewForbidden("Contenido online no disponible en este perfil"))
		return false
	}
	return true
}

type playResponse struct {
	Mode string `json:"mode"` // "direct" | "hls"
	URL  string `json:"url"`
	// Las pistas del fichero y la que suena (remux, o directo con la
	// primera); otra se pide con ?audio=N.
	Audio      []torrentstream.AudioTrack `json:"audio,omitempty"`
	AudioIndex int                        `json:"audio_index,omitempty"`
	// Solo con remux: duración del fichero y dónde empieza el HLS en él
	// (el segundo 0 del vídeo es Start).
	Duration float64 `json:"duration,omitempty"`
	Start    float64 `json:"start,omitempty"`
	// Sequential: la fuente no admite rangos y se lee de corrido; solo se
	// puede saltar dentro de lo convertido.
	Sequential bool `json:"sequential,omitempty"`
}

// Play: GET /addons/play/{key} — cómo reproducir esa fuente. Un error
// aquí es la señal para que la web pruebe la siguiente.
func (p *Player) Play(w http.ResponseWriter, r *http.Request) {
	if !p.allowed(w, r) {
		return
	}
	req := playRequest{
		key: chi.URLParam(r, "key"),
		why: r.URL.Query().Get("why"),
	}
	_, req.torrent = p.st.Torrent(req.key)
	ctx, cancel := r.Context(), context.CancelFunc(func() {})
	if req.torrent {
		// Metadatos, primeras piezas y análisis: más que el límite de 30 s.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(torrentWait + 10*time.Second))
		ctx, cancel = context.WithTimeout(ctx, torrentWait)
	}
	defer cancel()

	open := func() (torrentstream.Playable, error) { return p.source(ctx, req.key) }
	if req.torrent {
		open = func() (torrentstream.Playable, error) {
			return p.torrentOrSpare(ctx, req.key, r.URL.Query().Get("next"))
		}
	}
	src, err := open()
	if err != nil {
		p.respondNoSource(w, r, req, err)
		return
	}
	if req.torrent {
		// Si al final no se ve (idioma, pistas, fallo), su sesión se cierra
		// ya y no ocupa el cupo.
		release := p.viewers.hold(src.InfoHash())
		defer func() {
			release()
			p.closeTorrent(src.InfoHash())
		}()
	}
	if p.vod == nil {
		if sequential(src) {
			// Sin ffmpeg no hay cómo servirla: el directo exige rangos.
			handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", "fuente sin rangos y sin ffmpeg")
			return
		}
		p.watchDirect(r, req, src)
		handlers.RespondData(w, http.StatusOK, directResponse(req.key))
		return
	}

	choice := newChoice(r, src, req.key)
	res, err := p.prepare(ctx, cancel, req, choice)
	if err != nil {
		p.respondNotPrepared(w, r, req, err)
		return
	}
	p.logPrepared(req, choice, res)
	if !p.checkLanguage(w, r, req, res) {
		return
	}
	switch {
	case res.HLS:
		p.watchHLS(r, req, src, res.InfoHash)
		handlers.RespondData(w, http.StatusOK, playResponse{
			Mode: "hls", URL: "/api/v1/addons/hls/" + res.InfoHash + "/index.m3u8",
			Audio: res.Audio, AudioIndex: res.AudioIndex,
			Duration: res.Duration, Start: res.Start, Sequential: res.Sequential,
		})
	case res.Mode == torrentstream.PlayReencode && res.Forceable:
		// Sin GPU: la web ofrece "convertir igualmente" (?reencode=1).
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "NEEDS_TRANSCODE", "esta fuente necesita recodificar")
	case res.Mode == torrentstream.PlayReencode:
		// disable_reencode: ni a mano.
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "TRANSCODE_DISABLED", "recodificar está apagado en este servidor")
	default:
		// La web oye la primera pista y pide otra con ?audio=N; la app de
		// TV pone ella la que se dice aquí.
		direct := directResponse(req.key)
		direct.Audio = res.Audio
		if choice.caps != nil {
			direct.AudioIndex, direct.Duration = res.AudioIndex, res.Duration
		}
		p.watchDirect(r, req, src)
		handlers.RespondData(w, http.StatusOK, direct)
	}
}

// playRequest: la fuente que se pide.
type playRequest struct {
	key     string
	why     string // por qué la pide la web (caida, atasco, salto…)
	torrent bool
}

func directResponse(key string) playResponse {
	return playResponse{Mode: "direct", URL: "/api/v1/addons/stream/" + key}
}

// respondNoSource: la fuente no se pudo abrir (o ya es una lista HLS).
func (p *Player) respondNoSource(w http.ResponseWriter, r *http.Request, req playRequest, err error) {
	switch {
	case errors.Is(err, addons.ErrHLS):
		// Ya es HLS: se sirve por el proxy de listas, sin ffmpeg.
		handlers.RespondData(w, http.StatusOK, playResponse{Mode: "hls", URL: "/api/v1/addons/m3u8/" + req.key + "/index.m3u8"})
	case errors.Is(err, torrentstream.ErrTooManySessions):
		// No es la fuente: el servidor ya tiene el cupo de torrents en uso.
		// La web deja de probar fuentes y lo dice.
		p.logger.Info("fuente no disponible: cupo de torrents lleno", "key", req.key)
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "TORRENTS_BUSY",
			"el servidor está viendo demasiados torrents a la vez")
	case errors.Is(err, addons.ErrNoStream):
		handlers.RespondError(w, r, http.StatusNotFound, "NO_STREAM", "fuente desconocida")
	default:
		if errors.Is(err, torrentstream.ErrNoPeers) {
			p.st.MarkDead(req.key, err)
		}
		p.logger.Info("fuente no disponible", "key", req.key, "why", req.why, "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", err.Error())
	}
}

// prepare decide cómo se ve y arranca la conversión si hace falta. Un
// torrent que deja de llegar es ErrNoPeers: la web lo dice y pasa a otra.
func (p *Player) prepare(ctx context.Context, cancel context.CancelFunc, req playRequest, choice audioChoice) (torrentstream.PlayResult, error) {
	if !req.torrent {
		return p.vod.Prepare(ctx, choice)
	}
	watch := newStallWatch(choice.Playable)
	choice.Playable = watch
	defer watch.watch(cancel, p.stall)()
	res, err := p.vod.Prepare(ctx, choice)
	if err != nil && watch.stalled.Load() {
		err = torrentstream.ErrNoPeers
	}
	return res, err
}

func (p *Player) respondNotPrepared(w http.ResponseWriter, r *http.Request, req playRequest, err error) {
	if errors.Is(err, torrentstream.ErrNoPeers) {
		p.st.MarkDead(req.key, err)
		p.logger.Info("fuente no preparada: el torrent dejó de llegar", "key", req.key, "sin_datos", p.stall)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", err.Error())
		return
	}
	p.logger.Info("fuente no preparada", "key", req.key, "error", err)
	handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", "no se pudo preparar la fuente")
}

// logPrepared: qué se pidió y qué suena. Con un idioma que la fuente no
// tiene se usa otro (inglés) y desde el log no se veía.
func (p *Player) logPrepared(req playRequest, choice audioChoice, res torrentstream.PlayResult) {
	lang := ""
	if res.AudioIndex >= 0 && res.AudioIndex < len(res.Audio) {
		lang = res.Audio[res.AudioIndex].Language
	}
	p.logger.Info("fuente preparada", "key", req.key, "why", req.why, "mode", res.Mode, "hls", res.HLS,
		"lang_pedido", choice.lang, "pista", res.AudioIndex, "pista_idioma", lang,
		"pistas", len(res.Audio), "start", res.Start, "de_corrido", res.Sequential)
}

// checkLanguage: el texto de la fuente puede decir "Español" y el fichero
// traer solo inglés. Con idiomas elegidos en el servidor mandan las pistas,
// salvo que se pida en otros a sabiendas (any_lang).
func (p *Player) checkLanguage(w http.ResponseWriter, r *http.Request, req playRequest, res torrentstream.PlayResult) bool {
	want := p.st.LanguagesFor(req.key)
	if len(want) == 0 || r.URL.Query().Get("any_lang") == "1" || hasLanguage(res.Audio, want) {
		return true
	}
	if res.HLS {
		p.stopUnwatched(res.InfoHash)
	}
	p.st.WrongLanguage(req.key)
	has := trackLanguages(res.Audio)
	p.logger.Info("fuente sin los idiomas elegidos", "key", req.key, "quiero", want, "tiene", has)
	handlers.RespondError(w, r, http.StatusUnprocessableEntity, "WRONG_LANGUAGE",
		"esta fuente solo tiene: "+strings.Join(has, ", "))
	return false
}

// watchHLS apunta la conversión que ve el aparato y para la que deja: al
// saltar, la vieja seguía bajando y convirtiendo hasta el reaper (5 min).
func (p *Player) watchHLS(r *http.Request, req playRequest, src torrentstream.Playable, session string) {
	now := watched{session: session}
	if req.torrent {
		now.torrent = src.InfoHash()
	}
	if stale := p.viewers.watch(viewerID(r), req.key, now); stale != "" {
		p.vod.Stop(stale)
	}
}

// watchDirect: en directo no hay conversión; un torrent se apunta para no
// soltarlo mientras se ve.
func (p *Player) watchDirect(r *http.Request, req playRequest, src torrentstream.Playable) {
	if req.torrent {
		p.viewers.watch(viewerID(r), req.key, watched{session: req.key, torrent: src.InfoHash()})
	}
}
