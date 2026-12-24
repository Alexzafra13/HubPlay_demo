package online

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/torrentstream"
)

// Descargar a la biblioteca desde una fuente de un add-on: solo el fichero
// (el episodio de un pack), con el nombre y la carpeta que el escáner
// reconoce a la primera ("Título (Año) [tmdbid-N]"), y escaneo al acabar.

// FileDownloader: el motor BitTorrent de los add-ons.
type FileDownloader interface {
	StartFileDownload(src string, ft torrentstream.FileTarget, onDone func(error)) torrentstream.DownloadJob
	Downloads() []torrentstream.DownloadJob
	RemoveDownload(id string) (bool, error)
	RetryDownload(id string) (torrentstream.DownloadJob, error)
}

// LibraryRoots: la carpeta de la biblioteca de películas o series.
type LibraryRoots interface {
	Root(ctx context.Context, series bool) (libraryID, dir string, err error)
	Scan(ctx context.Context, libraryID string) error
}

type ItemChildren interface {
	GetChildren(ctx context.Context, parentID string) ([]*librarymodel.Item, error)
}

// DownloadDeps: lo que hace falta para descargar; sin él no hay rutas.
type DownloadDeps struct {
	Torrents interface {
		Torrent(key string) (addons.TorrentRef, bool)
	}
	Engine   func() FileDownloader // nil: el motor está apagado
	Library  LibraryRoots
	Children ItemChildren
	// Spare: la carpeta donde bajar dentro de una biblioteca, "" si no se
	// puede escribir (torrentstream.SpareDir).
	Spare func(libraryRoot string) string
	// Inspect: abre la fuente, mira el fichero (resolución, pistas) y la
	// cierra; nil sin ffmpeg.
	Inspect func(ctx context.Context, ref addons.TorrentRef) (torrentstream.MediaInfo, error)
}

type checkRequest struct {
	Key        string `json:"key"`
	Lang       string `json:"lang"`       // el audio que se quiere ("es", "spa", "lat")
	Resolution string `json:"resolution"` // la que dice su nombre ("2160p")
}

// checkResponse: lo que trae de verdad el fichero.
type checkResponse struct {
	Height       int      `json:"height"`
	Resolution   string   `json:"resolution"` // la de su altura
	Audio        []string `json:"audio"`      // idiomas de sus pistas
	LangOK       bool     `json:"lang_ok"`
	ResolutionOK bool     `json:"resolution_ok"`
}

// checkWait: lo que se espera para mirar el fichero (metadatos, primeras
// piezas y ffprobe).
const checkWait = 60 * time.Second

// CheckDownload: POST /addons/download/check (admin). Antes de bajar 12 GB,
// mira si el fichero es lo que dice su nombre: la resolución y si trae
// audio en el idioma pedido. El nombre puede mentir.
func (h *Handler) CheckDownload(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil || claims.Role != "admin" {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN", "solo un administrador puede descargar")
		return
	}
	var req checkRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	ref, ok := h.dl.Torrents.Torrent(req.Key)
	if !ok {
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "NOT_TORRENT", "por ahora solo se descargan torrents")
		return
	}
	if h.dl.Inspect == nil || h.dl.Engine() == nil {
		handlers.RespondError(w, r, http.StatusConflict, "CHECK_UNAVAILABLE", "no se puede comprobar en este servidor")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkWait)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(checkWait + 10*time.Second))
	info, err := h.dl.Inspect(ctx, ref)
	if err != nil {
		h.logger.Info("comprobación de descarga fallida", "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "CHECK_FAILED", err.Error())
		return
	}
	res := checkResponse{Height: info.Height, Resolution: resolutionOf(info.Height), Audio: trackLanguages(info.Audio)}
	// Pistas sin idioma: no se puede decir que no.
	res.LangOK = req.Lang == "" || len(res.Audio) == 0 || slices.Contains(res.Audio, wantedLang(req.Lang))
	res.ResolutionOK = req.Resolution == "" || res.Resolution == "" || res.Resolution == req.Resolution
	h.logger.Info("descarga comprobada", "height", res.Height, "audio", res.Audio, "lang_ok", res.LangOK, "resolution_ok", res.ResolutionOK)
	handlers.RespondData(w, http.StatusOK, res)
}

// resolutionOf: la resolución de un alto de vídeo (un 4K recortado mide
// 1600, no 2160).
func resolutionOf(h int) string {
	switch {
	case h >= 1500:
		return "2160p"
	case h >= 900:
		return "1080p"
	case h >= 600:
		return "720p"
	case h > 0:
		return "480p"
	}
	return ""
}

// wantedLang: el idioma pedido como lo dan las pistas (castellano "spa",
// latino "lat").
func wantedLang(l string) string {
	if strings.EqualFold(l, "lat") {
		return "lat"
	}
	return normLang(l)
}

type downloadRequest struct {
	Type string `json:"type"` // movie | series
	ID   string `json:"id"`   // película o episodio ("tt1:1:2")
	Key  string `json:"key"`  // la fuente
}

// Download: POST /addons/download. Solo admin: gasta disco y red.
func (h *Handler) Download(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil || claims.Role != "admin" {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN", "solo un administrador puede descargar")
		return
	}
	var req downloadRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	ep, ok := parseTarget(req.Type, req.ID)
	if !ok {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_ID", "id no válido")
		return
	}
	ref, ok := h.dl.Torrents.Torrent(req.Key)
	if !ok {
		// Los enlaces (debrid) aún no: solo se descargan torrents.
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "NOT_TORRENT", "por ahora solo se descargan torrents")
		return
	}
	eng := h.dl.Engine()
	if eng == nil {
		handlers.RespondError(w, r, http.StatusConflict, "TORRENTS_OFF", "el motor de torrents está apagado (Admin → Fuentes)")
		return
	}
	dest, libID, root, info, err := h.downloadDest(r.Context(), claims.UserID, ep)
	if err != nil {
		h.logger.Info("descarga sin destino", "type", ep.typ, "id", req.ID, "error", err)
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "NO_LIBRARY", err.Error())
		return
	}
	job := eng.StartFileDownload(ref.Magnet, torrentstream.FileTarget{
		Spec: torrentstream.FileSpec{Index: ref.FileIdx, Name: ref.FileName, SizeHint: ref.Size},
		Dest: dest,
		// Baja en el disco de la biblioteca: al acabar solo se mueve (ni el
		// disco del sistema ni el doble de sitio). Si no se puede escribir
		// ahí, en el scratch.
		ScratchDir: h.dl.Spare(root),
		Info:       info,
		LibraryID:  libID,
	}, func(derr error) {
		if derr != nil {
			return
		}
		// La petición ya acabó: contexto nuevo.
		if err := h.dl.Library.Scan(context.Background(), libID); err != nil {
			h.logger.Warn("descarga: escaneo fallido", "library", libID, "error", err)
		}
	})
	h.logger.Info("descarga a la biblioteca", "type", ep.typ, "id", req.ID, "job", job.ID, "name", job.Name)
	handlers.RespondData(w, http.StatusAccepted, job)
}

// Downloads: GET /addons/downloads — cómo van (admin).
func (h *Handler) Downloads(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil || claims.Role != "admin" {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN", "solo un administrador")
		return
	}
	eng := h.dl.Engine()
	if eng == nil {
		handlers.RespondData(w, http.StatusOK, []torrentstream.DownloadJob{})
		return
	}
	handlers.RespondData(w, http.StatusOK, eng.Downloads())
}

// CancelDownload: DELETE /addons/downloads/{id} (admin).
func (h *Handler) CancelDownload(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil || claims.Role != "admin" {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN", "solo un administrador")
		return
	}
	eng := h.dl.Engine()
	if eng == nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "no existe")
		return
	}
	found, err := eng.RemoveDownload(chi.URLParam(r, "id"))
	if errors.Is(err, torrentstream.ErrDownloadActive) {
		handlers.RespondError(w, r, http.StatusConflict, "COPYING", "está copiando a la biblioteca")
		return
	}
	if err != nil || !found {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "no existe")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RetryDownload: POST /addons/downloads/{id}/retry (admin). Una que falló al
// pasarla a la biblioteca: lo bajado se comprueba y no se baja otra vez.
func (h *Handler) RetryDownload(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil || claims.Role != "admin" {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN", "solo un administrador")
		return
	}
	eng := h.dl.Engine()
	if eng == nil {
		handlers.RespondError(w, r, http.StatusConflict, "TORRENTS_OFF", "el motor de torrents está apagado (Admin → Fuentes)")
		return
	}
	job, err := eng.RetryDownload(chi.URLParam(r, "id"))
	switch {
	case errors.Is(err, torrentstream.ErrNoDownload):
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "no existe")
	case errors.Is(err, torrentstream.ErrNotRetryable):
		handlers.RespondError(w, r, http.StatusConflict, "NOT_RETRYABLE", "esa descarga no se puede reintentar")
	case err != nil:
		handlers.HandleServiceError(w, r, err)
	default:
		h.logger.Info("descarga reintentada", "job", job.ID, "name", job.Name)
		handlers.RespondData(w, http.StatusAccepted, job)
	}
}

// target: qué se descarga. En series, el episodio.
type target struct {
	typ             string
	id              string // película o serie
	season, episode int
}

func parseTarget(typ, id string) (target, bool) {
	if !idRe.MatchString(id) {
		return target{}, false
	}
	switch typ {
	case "movie":
		return target{typ: typ, id: id}, !strings.Contains(id, ":")
	case "series":
		parts := strings.Split(id, ":")
		if len(parts) != 3 {
			return target{}, false
		}
		s, err1 := strconv.Atoi(parts[1])
		e, err2 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || s < 0 || e < 1 {
			return target{}, false
		}
		return target{typ: typ, id: parts[0], season: s, episode: e}, true
	}
	return target{}, false
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9:._-]{1,80}$`)

// downloadDest: la ruta (sin extensión) donde queda el fichero.
//   - Película: <biblioteca>/Título (Año) [tmdbid-N]/Título (Año) [tmdbid-N]
//   - Serie: <carpeta de la serie>/Season 01/Título S01E02; si la serie ya
//     está en la biblioteca, su carpeta (otra crearía la serie dos veces).
func (h *Handler) downloadDest(ctx context.Context, userID string, t target) (dest, libID, root string, info torrentstream.DownloadInfo, err error) {
	meta, err := h.disc.Meta(ctx, t.typ, t.id)
	if err != nil {
		return "", "", "", info, fmt.Errorf("sin datos del título: %w", err)
	}
	name := safeName(meta.Name)
	if name == "" {
		return "", "", "", info, errors.New("el título no tiene nombre")
	}
	folder := name
	// Lo que enseña la lista de descargas: póster, título y año o episodio,
	// y su ficha al pulsarla.
	info = torrentstream.DownloadInfo{Title: meta.Name, PosterURL: h.imageURL(meta.Poster),
		Link: "/online/" + t.typ + "/" + t.id}
	if y := leadingYear(meta.ReleaseInfo); y > 0 {
		folder += " (" + strconv.Itoa(y) + ")"
		info.Subtitle = strconv.Itoa(y)
	}
	if t.typ == "series" {
		info.Subtitle = fmt.Sprintf("T%d · E%d", t.season, t.episode)
	}
	imdb := meta.IMDbID
	if imdb == "" && strings.HasPrefix(meta.ID, "tt") {
		imdb = meta.ID
	}
	tmdb := string(meta.TMDbID)
	if f := h.tmdb(); f != nil && tmdb == "" && imdb != "" {
		if loc, err := f.FindByIMDb(ctx, imdb, itemType(t.typ), ""); err == nil && loc != nil {
			tmdb = loc.ExternalID
		}
	}
	if tmdb != "" {
		folder += " [tmdbid-" + tmdb + "]"
	}
	libID, root, err = h.dl.Library.Root(ctx, t.typ == "series")
	if err != nil {
		return "", "", "", info, err
	}
	if t.typ == "movie" {
		return filepath.Join(root, folder, folder), libID, root, info, nil
	}
	dir := filepath.Join(root, folder)
	if local := h.localSeriesDir(ctx, userID, imdb, tmdb); local != "" {
		dir = local
	}
	file := fmt.Sprintf("%s S%02dE%02d", name, t.season, t.episode)
	return filepath.Join(dir, fmt.Sprintf("Season %02d", t.season), file), libID, root, info, nil
}

// localSeriesDir: la carpeta de la serie si ya está en la biblioteca, por
// la ruta de uno de sus episodios.
func (h *Handler) localSeriesDir(ctx context.Context, userID, imdb, tmdb string) string {
	m, err := h.matcher(ctx, userID)
	if err != nil {
		return ""
	}
	seriesID := m.find("series", imdb, tmdb)
	if seriesID == "" {
		return ""
	}
	seasons, err := h.dl.Children.GetChildren(ctx, seriesID)
	if err != nil {
		return ""
	}
	for _, season := range seasons {
		eps, err := h.dl.Children.GetChildren(ctx, season.ID)
		if err != nil {
			continue
		}
		for _, e := range eps {
			if e.Path == "" {
				continue
			}
			dir := filepath.Dir(e.Path)
			if seasonDir.MatchString(filepath.Base(dir)) {
				dir = filepath.Dir(dir)
			}
			return dir
		}
	}
	return ""
}

// seasonDir: "Season 01", "Temporada 1", "S01" (como el escáner).
var seasonDir = regexp.MustCompile(`(?i)^(?:season|temporada|saison|staffel)[\s._-]*\d{1,3}$|^s\d{1,3}$`)

// safeName: el título sin lo que no vale en un nombre de fichero (ni "..").
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return ' '
		}
		return r
	}, s)
	return strings.Trim(strings.Join(strings.Fields(s), " "), ". ")
}

// SetDownloads: con motor y biblioteca, se puede descargar.
func (h *Handler) SetDownloads(d DownloadDeps) { h.dl = d }
