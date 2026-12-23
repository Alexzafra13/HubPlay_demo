package online

import (
	"net/http"
	"sync"

	"hubplay/internal/auth"
)

// viewers: qué está viendo cada aparato. Dos con la misma fuente comparten
// conversión y torrent; solo se paran cuando no queda nadie.
type viewers struct {
	mu       sync.Mutex
	watching map[viewing]watched
	// holding: peticiones en curso de cada torrent, que aún no son de nadie.
	holding map[string]int
}

// viewing: un aparato y una fuente. Saltar o cambiar de audio es otra
// conversión de la misma, y la anterior deja de verse.
type viewing struct{ viewer, source string }

type watched struct {
	session string // la conversión; en directo, la clave de la fuente
	torrent string // su infohash, si es un torrent
}

func newViewers() *viewers {
	return &viewers{watching: map[viewing]watched{}, holding: map[string]int{}}
}

// viewerID: el aparato que pide. La misma cuenta en la tele y en el móvil
// son dos; los tokens antiguos no llevan sesión.
func viewerID(r *http.Request) string {
	c := auth.GetClaims(r.Context())
	if c == nil {
		return ""
	}
	if c.SessionID != "" {
		return c.SessionID
	}
	return c.UserID
}

// watch apunta lo que ve ese aparato de esa fuente y devuelve la conversión
// que deja, si ya no la ve nadie ("" si no hay que parar ninguna).
func (v *viewers) watch(viewer, source string, w watched) (stale string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	k := viewing{viewer, source}
	prev := v.watching[k].session
	v.watching[k] = w
	if v.sessionUsedLocked(prev) {
		return ""
	}
	return prev
}

// leave: ese aparato dejó de ver la conversión. torrent, el que usaba.
func (v *viewers) leave(viewer, session string) (torrent string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, w := range v.watching {
		if k.viewer == viewer && w.session == session {
			torrent = w.torrent
			delete(v.watching, k)
		}
	}
	return torrent
}

func (v *viewers) sessionUsed(session string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.sessionUsedLocked(session)
}

func (v *viewers) sessionUsedLocked(session string) bool {
	for _, w := range v.watching {
		if w.session == session {
			return true
		}
	}
	return false
}

// hold: el torrent se usa mientras dure una petición.
func (v *viewers) hold(torrent string) (release func()) {
	v.mu.Lock()
	v.holding[torrent]++
	v.mu.Unlock()
	return func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.holding[torrent]--; v.holding[torrent] <= 0 {
			delete(v.holding, torrent)
		}
	}
}

func (v *viewers) torrentUsed(torrent string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.holding[torrent] > 0 {
		return true
	}
	for _, w := range v.watching {
		if w.torrent == torrent {
			return true
		}
	}
	return false
}
