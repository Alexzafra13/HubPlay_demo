package addons

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"hubplay/internal/imaging"
)

// Torrentio limita por IP con un cupo cada 10 min (de reloj): 100 títulos
// que no tiene en su caché y 30 sin ninguna fuente (el triple con clave
// de debrid), y responde 429 sin Retry-After. Las comprobaciones de una
// búsqueda se lo gastaban y luego no dejaba ver la película. Aquí:
//   - la lista de fuentes de cada título se recuerda un rato: abrir uno
//     recién comprobado no vuelve a preguntar;
//   - las comprobaciones en segundo plano (Inicio) van de una en una por
//     add-on, con pausa y con un cupo por ventana que deja sitio a lo que
//     se abre para ver, que no espera a esa cola;
//   - un 429 pausa ese add-on lo que diga su Retry-After o hasta la
//     siguiente ventana, y no cuenta como "sin fuentes".

const (
	streamsCacheTTL = 10 * time.Minute
	streamsCacheMax = 5000
	checkGapDefault = time.Second // entre comprobaciones a un mismo add-on
	limitWindow     = 10 * time.Minute
	limitMax        = 15 * time.Minute
	// Comprobaciones de fondo por add-on y ventana: un tercio largo del
	// cupo de Torrentio para títulos sin fuente (30; 90 con debrid).
	checkBudget       = 12
	checkBudgetDebrid = 36
)

// errCheckBudget: el cupo de comprobaciones de este add-on se acabó en
// esta ventana; no se sabe si tiene fuente.
var errCheckBudget = errors.New("cupo de comprobaciones agotado")

// ErrRateLimited: el add-on está limitando; se puede volver a pedir más
// tarde. Va envuelto en un *RateLimitedError.
var ErrRateLimited = errors.New("add-on limitando peticiones")

type RateLimitedError struct {
	Addon string
	Until time.Time
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("%s limitando peticiones hasta %s", e.Addon, e.Until.Format(time.TimeOnly))
}

func (e *RateLimitedError) Unwrap() error { return ErrRateLimited }

// Limited: un add-on en pausa por limitar, para avisar en la web.
type Limited struct {
	Addon   string `json:"addon"`
	RetryIn int    `json:"retry_in"` // segundos
}

type addonLimit struct {
	bg    sync.Mutex // una comprobación a la vez por add-on
	last  time.Time  // última comprobación (con bg)
	until time.Time  // en pausa hasta (con Service.mu)
	name  string
	// window y used: comprobaciones en la ventana actual (con bg).
	window time.Time
	used   int
}

type cachedStreams struct {
	list []Stream
	at   time.Time
}

// limit: el estado del add-on. Con s.mu tomado.
func (s *Service) limit(a Addon) *addonLimit {
	l, ok := s.limits[a.ManifestURL]
	if !ok {
		l = &addonLimit{}
		s.limits[a.ManifestURL] = l
	}
	l.name = a.Manifest.Name
	return l
}

// addonStreams: /stream de un add-on, recordado y respetando su límite.
// background: es una comprobación (va a la cola del add-on, con pausa).
func (s *Service) addonStreams(ctx context.Context, a Addon, typ, id string, background bool) ([]Stream, error) {
	key := a.ManifestURL + "|" + typ + "|" + id
	s.mu.Lock()
	hit, ok := s.streamsCache[key]
	l := s.limit(a)
	until := l.until
	s.mu.Unlock()
	if ok && s.now().Sub(hit.at) < streamsCacheTTL {
		return hit.list, nil
	}
	if s.now().Before(until) {
		return nil, &RateLimitedError{Addon: a.Manifest.Name, Until: until}
	}
	if background && s.downNow(a.ManifestURL) {
		// Caído hace poco (p. ej. bloqueo de la operadora): las
		// comprobaciones de fondo no lo martillean; lo pedido a mano sí va.
		return nil, errAddonDown
	}
	if background {
		l.bg.Lock()
		defer l.bg.Unlock()
		if wait := time.Until(l.last.Add(s.checkGap)); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		defer func() { l.last = time.Now() }()
		// Pudo pausarse o responderse mientras esperaba.
		s.mu.Lock()
		hit, ok = s.streamsCache[key]
		until = l.until
		s.mu.Unlock()
		if ok && s.now().Sub(hit.at) < streamsCacheTTL {
			return hit.list, nil
		}
		if s.now().Before(until) {
			return nil, &RateLimitedError{Addon: a.Manifest.Name, Until: until}
		}
		if w := s.now().Truncate(limitWindow); !l.window.Equal(w) {
			l.window, l.used = w, 0
		}
		s.mu.Lock()
		budget := checkBudget
		if s.kinds[a.ManifestURL].kind == KindDebrid {
			budget = checkBudgetDebrid
		}
		s.mu.Unlock()
		if l.used >= budget {
			return nil, errCheckBudget
		}
		l.used++
	}
	list, err := a.Client.Streams(ctx, typ, id)
	var se *imaging.StatusError
	if errors.As(err, &se) && se.Code == http.StatusTooManyRequests {
		pause := min(max(se.RetryAfter, 0), limitMax)
		if pause == 0 {
			// Sin Retry-After (Torrentio): hasta su siguiente ventana.
			pause = s.now().Truncate(limitWindow).Add(limitWindow).Sub(s.now()) + 5*time.Second
		}
		s.mu.Lock()
		l.until = s.now().Add(pause)
		until = l.until
		s.mu.Unlock()
		s.logger.Warn("add-on limitando: en pausa", "addon", a.Manifest.Name, "pausa", pause)
		return nil, &RateLimitedError{Addon: a.Manifest.Name, Until: until}
	}
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].own = a.local
	}
	s.mu.Lock()
	if len(s.streamsCache) >= streamsCacheMax {
		for k, e := range s.streamsCache {
			if s.now().Sub(e.at) >= streamsCacheTTL {
				delete(s.streamsCache, k)
			}
		}
	}
	s.streamsCache[key] = cachedStreams{list: list, at: s.now()}
	s.mu.Unlock()
	return list, nil
}

// Limited: los add-ons de fuentes en pausa ahora mismo.
func (s *Service) Limited() []Limited {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Limited{}
	for _, l := range s.limits {
		if d := l.until.Sub(s.now()); d > 0 {
			out = append(out, Limited{Addon: l.name, RetryIn: int(d.Round(time.Second) / time.Second)})
		}
	}
	return out
}
