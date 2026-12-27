package online

import (
	"cmp"
	"net/http"
	"net/url"
	"regexp"
	"slices"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
)

// pathID: el id de la ruta, decodificado. chi lo da tal cual llega
// (RawPath) y la web lo codifica: "tt1%3A1%3A2" llegaba al add-on como
// "tt1%253A1%253A2" y ningún episodio tenía fuentes.
func pathID(r *http.Request) string {
	v := chi.URLParam(r, "id")
	if u, err := url.PathUnescape(v); err == nil {
		return u
	}
	return v
}

// Streams: GET /addons/streams/{type}/{id}. ?any_lang=1 sin el filtro de
// idiomas (la web lo ofrece si es lo que las quitaba todas).
func (p *Player) Streams(w http.ResponseWriter, r *http.Request) {
	if !p.allowed(w, r) {
		return
	}
	res, err := p.st.StreamsReport(r.Context(), chi.URLParam(r, "type"), pathID(r),
		r.URL.Query().Get("any_lang") == "1")
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if caps := tvCaps(r); p.vod != nil && !p.vod.ReencodeAuto() && (caps == nil || !caps.VideoCodecs["hevc"]) {
		// Sin GPU estas se saltan (o se convierten a mano): al final, para
		// no gastar segundos analizándolas antes que las que van solas.
		slices.SortStableFunc(res.Candidates, func(a, b addons.Candidate) int {
			return cmp.Or(cmpBool(isCam(a), isCam(b)), cmpBool(heavy(a.Label), heavy(b.Label)))
		})
	}
	// limited: add-ons en pausa por limitar (429); found, dropped y failed
	// dicen por qué la lista sale vacía (no es lo mismo que no lo tengan).
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"candidates": res.Candidates, "limited": p.st.Limited(),
		"found": res.Found, "dropped": res.Dropped, "failed": res.Failed,
	}})
}

// heavyLabel: lo que casi seguro hay que recodificar (el navegador no
// decodifica HEVC) o es 4K.
var heavyLabel = regexp.MustCompile(`(?i)\b(hevc|[xh]\.?265|2160p|4k|uhd)\b`)

func isCam(c addons.Candidate) bool { return c.Quality != nil && c.Quality.Source == "CAM" }

func heavy(label string) bool { return heavyLabel.MatchString(label) }

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
