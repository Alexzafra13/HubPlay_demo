package addons

import (
	"context"
	"errors"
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
	// inLang: alguna en los idiomas elegidos. has sin inLang es "solo en
	// otro idioma": sale en Inicio, con aviso (antes se ocultaba).
	inLang bool
	at     time.Time
	// noes: "no" seguidos; se oculta con dos.
	noes int
}

type availability struct {
	once    sync.Once
	queue   chan [2]string
	pending map[string]bool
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
	if isLocalID(id) {
		return true, true // está en la lista de la cuenta
	}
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
	verdict, inLang, ok := s.hasStream(ctx, typ, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.avail.pending, key)
	if !ok {
		return
	}
	s.noteAvail(key, verdict, inLang)
}

// noteAvail apunta lo sabido de un título. Con s.mu tomado.
func (s *Service) noteAvail(key string, verdict, inLang bool) {
	if len(s.avail.known) >= availMax {
		for k, e := range s.avail.known {
			if s.now().Sub(e.at) >= availYesTTL {
				delete(s.avail.known, k)
			}
		}
	}
	e := availEntry{has: verdict, inLang: inLang, at: s.now()}
	if !verdict {
		e.noes = 1
		if prev, ok := s.avail.known[key]; ok && !prev.has {
			e.noes = prev.noes + 1
		}
	}
	s.avail.known[key] = e
}

// OtherLanguageOnly: se sabe que el título solo tiene fuentes en otros
// idiomas que los elegidos. No encola nada: la tarjeta lo dice si ya se
// sabe (por su ficha o por la comprobación de fondo).
func (s *Service) OtherLanguageOnly(typ, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.avail.known[typ+"|"+id]
	return ok && len(s.langs) > 0 && e.has && !e.inLang && s.now().Sub(e.at) < availYesTTL
}

// hasStream: si tiene fuente (en cualquier idioma: lo que solo está en
// otro no se oculta) y si alguna está en los idiomas elegidos.
func (s *Service) hasStream(ctx context.Context, typ, id string) (has, inLang, ok bool) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return false, false, false
	}
	// Una serie se da por servida si tiene el primer episodio.
	sid := id
	if typ == "series" {
		sid = id + ":1:1"
	}
	type res struct {
		has, inLang bool
		err         error
	}
	out := make(chan res, len(addons))
	n, streamers := 0, 0
	for _, a := range addons {
		if a.Manifest.HasResource("stream") {
			streamers++
		}
		if !a.serves("stream", typ, sid) {
			continue
		}
		n++
		go func() {
			st, err := s.addonStreams(ctx, a, typ, sid, true)
			has, inLang := false, false
			s.mu.Lock()
			for _, x := range st {
				if s.dropReason(x, sid, false) == "" {
					has, inLang = true, true
				} else if s.dropReason(x, sid, true) == "" {
					has = true
				}
			}
			s.mu.Unlock()
			out <- res{has, inLang, err}
		}()
	}
	if n == 0 {
		// Sin add-ons de fuentes no se sabe (Inicio no se vacía); si los
		// hay y ninguno entiende este id, no tiene fuente.
		return false, false, streamers > 0
	}
	answered, limited, has := 0, false, false
	for range n {
		r := <-out
		if r.inLang {
			return true, true, true // el resto termina solo: el canal tiene hueco
		}
		has = has || r.has
		if r.err == nil {
			answered++
		}
		limited = limited || errors.Is(r.err, ErrRateLimited) || errors.Is(r.err, errCheckBudget)
	}
	if has {
		return true, false, true
	}
	// Uno que limita (o sin cupo) no ha dicho que no: el resto no basta.
	return false, false, answered > 0 && !limited
}
