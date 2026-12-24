// Package nowplaying apunta en memoria quién está viendo qué, para el panel
// "Reproduciendo ahora". El gestor de streaming solo conoce lo que pasa por
// ffmpeg; aquí entra lo demás: el fichero original, los canales, lo de los
// servidores amigos y lo de los add-ons.
package nowplaying

import (
	"sort"
	"sync"
	"time"

	"hubplay/internal/clock"
)

type Kind string

const (
	KindItem    Kind = "item"
	KindChannel Kind = "channel"
	KindPeer    Kind = "peer"
	KindOnline  Kind = "online"
)

// ttl: los reproductores avisan cada 10 o 15 s. Con dos avisos perdidos, o
// en pausa sin conexión abierta, deja de contar.
const ttl = 35 * time.Second

type Key struct {
	UserID string
	Kind   Kind
	ID     string
}

type Playing struct {
	Key
	// Solo lo que no está en el catálogo (KindPeer y KindOnline).
	Title     string
	Subtitle  string
	PosterURL string

	PositionTicks int64
	DurationTicks int64
	StartedAt     time.Time
	LastSeen      time.Time // último aviso; ahora, si se está enviando
	// Served: el vídeo sale de aquí. En falso solo se sabe la posición: lo
	// está sirviendo el gestor de streaming.
	Served bool
}

type entry struct {
	Playing
	seen time.Time
	open int // respuestas largas en curso
}

// Tracker: un *Tracker nil no apunta nada (handlers montados en tests).
type Tracker struct {
	clock clock.Clock
	mu    sync.Mutex
	live  map[Key]*entry
}

func New(clk clock.Clock) *Tracker {
	return &Tracker{clock: clk, live: map[Key]*entry{}}
}

// Position apunta por dónde va. No basta para darlo por reproducido desde
// aquí: también llega al ver algo por HLS.
func (t *Tracker) Position(k Key, ticks int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.touchLocked(k).PositionTicks = ticks
}

// Seen: un aviso de que se está viendo p.
func (t *Tracker) Seen(p Playing) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.touchLocked(p.Key)
	p.StartedAt, p.Served = e.StartedAt, true
	e.Playing = p
}

// Serve: se está enviando el vídeo; dura hasta llamar a done. El original
// puede ir en una sola respuesta que dure toda la película.
func (t *Tracker) Serve(k Key) (done func()) {
	if t == nil {
		return func() {}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.touchLocked(k)
	e.Served = true
	e.open++
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		e.open--
		e.seen = t.clock.Now()
	}
}

// Left: el reproductor avisa de que se ha cerrado.
func (t *Tracker) Left(k Key) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.live, k)
}

// List: lo que se está viendo, lo último en empezar primero.
func (t *Tracker) List() []Playing {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked()
	out := make([]Playing, 0, len(t.live))
	for _, e := range t.live {
		p := e.Playing
		p.LastSeen = e.seen
		if e.open > 0 {
			p.LastSeen = t.clock.Now()
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out
}

func (t *Tracker) touchLocked(k Key) *entry {
	t.pruneLocked()
	now := t.clock.Now()
	e, ok := t.live[k]
	if !ok {
		e = &entry{Playing: Playing{Key: k, StartedAt: now}}
		t.live[k] = e
	}
	e.seen = now
	return e
}

func (t *Tracker) pruneLocked() {
	limit := t.clock.Now().Add(-ttl)
	for k, e := range t.live {
		if e.open == 0 && e.seen.Before(limit) {
			delete(t.live, k)
		}
	}
}
