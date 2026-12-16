package addons

import (
	"context"
	"sync"
	"time"
)

// Saber si un título tiene fuente exige pedir /stream a cada add-on, y
// HdHub y compañía tardan segundos: Inicio no puede esperar a eso. Se
// comprueba en segundo plano y se recuerda; lo que no tiene fuente deja
// de salir a partir de la siguiente carga.

const (
	availYesTTL = 6 * time.Hour
	// Un "no" dura menos: algún add-on da a ratos la lista vacía.
	availNoTTL = time.Hour
	// Un primer "no" se repite pasado este rato antes de ocultar nada:
	// HdHub, tras unas cuantas peticiones seguidas, da listas vacías.
	availRetry = 10 * time.Minute
	// Una comprobación a la vez y con pausa: los add-ons que buscan en
	// vivo se degradan con ráfagas, y eso lo nota quien está reproduciendo.
	availGap     = time.Second
	availTimeout = 30 * time.Second
	availMax     = 5000 // a partir de aquí se purgan las caducadas
)

type availEntry struct {
	has bool
	at  time.Time
	// noes: "no" seguidos; se oculta con dos.
	noes int
}

type availability struct {
	once    sync.Once
	queue   chan [2]string
	pending map[string]bool
	now     map[string]bool // comprobándose ya por CheckNow
	known   map[string]availEntry

	// Enlaces de relleno: el mismo para títulos distintos ("You must sign
	// in", donaciones). No son una fuente aunque sean http.
	firstTitle  map[string]string // URL → primer título que la dio
	placeholder map[string]bool
}

// urlsMax: cuántas URLs se recuerdan para detectar el relleno.
const urlsMax = 20000

// realStream apunta la URL y dice si es una fuente de verdad. Al
// descubrir un relleno se olvidan los "sí", que pudieron salir de él.
// Con s.mu tomado.
func (s *Service) realStream(url, title string) bool {
	a := &s.avail
	if a.placeholder[url] {
		return false
	}
	first, seen := a.firstTitle[url]
	if !seen {
		if len(a.firstTitle) >= urlsMax {
			clear(a.firstTitle)
		}
		a.firstTitle[url] = title
		return true
	}
	if first == title {
		return true
	}
	a.placeholder[url] = true
	for k, e := range a.known {
		if e.has {
			delete(a.known, k)
		}
	}
	return false
}

// Availability dice si el título tiene alguna fuente reproducible. Si no
// se sabe aún (known false), lo encola y vuelve al momento. Lo caducado
// se vuelve a comprobar, pero mientras vale lo último que se supo: así
// lo oculto no reaparece un rato cada hora.
func (s *Service) Availability(typ, id string) (has, known bool) {
	key := typ + "|" + id
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.avail.known[key]
	if ok {
		age := s.now().Sub(e.at)
		fresh := e.has && age < availYesTTL ||
			!e.has && e.noes >= 2 && age < availNoTTL ||
			!e.has && e.noes == 1 && age < availRetry
		if fresh {
			return e.has, e.has || e.noes >= 2
		}
	}
	s.enqueueAvail(typ, id)
	return e.has, ok && (e.has || e.noes >= 2)
}

// Checked dice si el título ya se comprobó alguna vez (aunque un primer
// "no" aún no lo oculte en Inicio).
func (s *Service) Checked(typ, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.avail.known[typ+"|"+id]
	return ok
}

// CanCheck: hay algún add-on de fuentes con el que comprobar. Sin
// ninguno no se sabe nada y Descubrir enseña todo.
func (s *Service) CanCheck(ctx context.Context) bool {
	addons, err := s.Addons(ctx)
	if err != nil {
		return false
	}
	for _, a := range addons {
		if a.Manifest.HasResource("stream") {
			return true
		}
	}
	return false
}

// availNowParallel: al buscar se comprueba en el momento, de dos en dos:
// HdHub y compañía dan listas vacías con ráfagas.
const availNowParallel = 2

// CheckNow comprueba ya los títulos que no se han comprobado nunca, hasta
// que acabe ctx. Lo que quede a medias termina en segundo plano y queda
// apuntado para la siguiente consulta.
func (s *Service) CheckNow(ctx context.Context, titles [][2]string) {
	sem := make(chan struct{}, availNowParallel)
	var wg sync.WaitGroup
launch:
	for _, t := range titles {
		key := t[0] + "|" + t[1]
		s.mu.Lock()
		_, known := s.avail.known[key]
		busy := s.avail.now[key]
		if !known && !busy {
			s.avail.now[key] = true
		}
		s.mu.Unlock()
		if known || busy {
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			s.mu.Lock()
			delete(s.avail.now, key)
			s.mu.Unlock()
			break launch
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			// Su propio plazo: si la búsqueda acaba antes, el resultado
			// sirve igual para la siguiente consulta.
			cctx, cancel := context.WithTimeout(context.Background(), availTimeout)
			defer cancel()
			s.checkAvailability(cctx, t[0], t[1])
			s.mu.Lock()
			delete(s.avail.now, key)
			s.mu.Unlock()
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Con s.mu tomado.
func (s *Service) enqueueAvail(typ, id string) {
	key := typ + "|" + id
	if s.avail.pending[key] {
		return
	}
	s.avail.once.Do(s.startAvailWorkers)
	select {
	case s.avail.queue <- [2]string{typ, id}:
		s.avail.pending[key] = true
	default: // cola llena: se pide en otra carga
	}
}

func (s *Service) startAvailWorkers() {
	go func() {
		for j := range s.avail.queue {
			ctx, cancel := context.WithTimeout(context.Background(), availTimeout)
			s.checkAvailability(ctx, j[0], j[1])
			cancel()
			time.Sleep(availGap)
		}
	}()
}

// checkAvailability pregunta a los add-ons de fuentes. Uno que falla
// cuenta como "nada" (Comet sin debrid da 403 siempre y no puede tapar
// el resto); si fallan todos, o no hay add-ons de fuentes, no se apunta
// nada (no vaciar Inicio solo por tener Cinemeta).
func (s *Service) checkAvailability(ctx context.Context, typ, id string) {
	key := typ + "|" + id
	verdict, ok := s.hasStream(ctx, typ, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.avail.pending, key)
	if !ok {
		return
	}
	if len(s.avail.known) >= availMax {
		for k, e := range s.avail.known {
			if s.now().Sub(e.at) >= availYesTTL {
				delete(s.avail.known, k)
			}
		}
	}
	e := availEntry{has: verdict, at: s.now()}
	if !verdict {
		e.noes = 1
		if prev, ok := s.avail.known[key]; ok && !prev.has {
			e.noes = prev.noes + 1
		}
	}
	s.avail.known[key] = e
}

func (s *Service) hasStream(ctx context.Context, typ, id string) (has, ok bool) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return false, false
	}
	// Una serie se da por servida si tiene el primer episodio.
	sid := id
	if typ == "series" {
		sid = id + ":1:1"
	}
	type res struct {
		has bool
		err error
	}
	out := make(chan res, len(addons))
	n, streamers := 0, 0
	for _, a := range addons {
		if a.Manifest.HasResource("stream") {
			streamers++
		}
		if !a.Manifest.Serves("stream", typ, sid) {
			continue
		}
		n++
		go func() {
			st, err := a.Client.Streams(ctx, typ, sid)
			has := false
			s.mu.Lock()
			for _, x := range st {
				if x.Playable() && s.realStream(x.URL, sid) {
					has = true
				}
			}
			s.mu.Unlock()
			out <- res{has, err}
		}()
	}
	if n == 0 {
		// Sin add-ons de fuentes no se sabe (Inicio no se vacía); si los
		// hay y ninguno entiende este id, no tiene fuente.
		return false, streamers > 0
	}
	answered := 0
	for range n {
		r := <-out
		if r.has {
			return true, true // el resto termina solo: el canal tiene hueco
		}
		if r.err == nil {
			answered++
		}
	}
	return false, answered > 0
}
