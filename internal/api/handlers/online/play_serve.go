package online

import (
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/torrentstream"
)

// stopUnwatched para una conversión que no ve nadie.
func (p *Player) stopUnwatched(session string) {
	if p.vod != nil && !p.viewers.sessionUsed(session) {
		p.vod.Stop(session)
	}
}

// Stream: GET /addons/stream/{key} — la fuente tal cual, con rangos.
func (p *Player) Stream(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if !p.allowed(w, r) {
		return
	}
	src, err := p.source(r.Context(), chi.URLParam(r, "key"))
	if err != nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NO_STREAM", "fuente no disponible")
		return
	}
	src.Touch()
	if _, ok := p.st.Torrent(chi.URLParam(r, "key")); ok {
		defer p.viewers.hold(src.InfoHash())()
	}
	reader := src.Reader()
	defer reader.Close() //nolint:errcheck
	http.ServeContent(w, r, src.FileName(), time.Time{}, reader)
}

// StopHLS: DELETE /addons/hls/{key} — un aparato cerró el reproductor o
// cambió de fuente: si no la ve otro, la conversión se para ya y no a los
// 5 min sin uso. En directo la clave es la de la fuente: solo hay un
// torrent que soltar.
func (p *Player) StopHLS(w http.ResponseWriter, r *http.Request) {
	if !p.allowed(w, r) {
		return
	}
	session := chi.URLParam(r, "key")
	if ih := p.viewers.leave(viewerID(r), session); ih != "" {
		time.AfterFunc(p.grace, func() { p.closeTorrent(ih) })
	}
	p.stopUnwatched(session)
	w.WriteHeader(http.StatusNoContent)
}

// HLSPlaylist: GET /addons/hls/{key}/index.m3u8.
func (p *Player) HLSPlaylist(w http.ResponseWriter, r *http.Request) {
	if p.vod == nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "sin transcodificación")
		return
	}
	path, ok := p.vod.PlaylistPath(chi.URLParam(r, "key"))
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "no hay sesión para esta fuente")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	http.ServeFile(w, r, path)
}

// HLSSegment: GET /addons/hls/{key}/{segment}.
func (p *Player) HLSSegment(w http.ResponseWriter, r *http.Request) {
	if p.vod == nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "sin transcodificación")
		return
	}
	segment := chi.URLParam(r, "segment")
	if !torrentstream.IsValidSegmentName(segment) {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "segmento inválido")
		return
	}
	path, ok := p.vod.SegmentPath(chi.URLParam(r, "key"), segment)
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "no hay sesión para esta fuente")
		return
	}
	if _, err := os.Stat(path); err != nil {
		// Ya visto y borrado por falta de disco: la web abre otra
		// conversión desde ahí.
		handlers.RespondError(w, r, http.StatusGone, "SEGMENT_GONE", "ese trozo ya no está en el disco")
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeFile(w, r, path)
}

// HLSProxy: GET /addons/m3u8/{key}/{ref} — lista .m3u8 de un add-on (con
// sus URI reescritas) o un segmento suyo, pedidos con sus cabeceras.
func (p *Player) HLSProxy(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if !p.allowed(w, r) {
		return
	}
	res, err := p.st.HLS(r.Context(), chi.URLParam(r, "key"), chi.URLParam(r, "ref"), r.Header.Get("Range"))
	if errors.Is(err, addons.ErrNoStream) {
		handlers.RespondError(w, r, http.StatusNotFound, "NO_STREAM", "fuente desconocida")
		return
	}
	if err != nil {
		p.logger.Info("lista hls no disponible", "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", err.Error())
		return
	}
	defer res.Body.Close() //nolint:errcheck
	for k, v := range res.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(res.Status)
	_, _ = io.Copy(w, res.Body)
}
