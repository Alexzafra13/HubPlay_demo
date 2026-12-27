package online

import (
	"context"
	"errors"
	"time"

	"hubplay/internal/torrentstream"
)

// spareAfter: lo que se espera a un torrent antes de ir abriendo el
// siguiente. Uno con gente arranca en 2-8 s; uno muerto gastaba 15 s, y tres
// seguidos casi un minuto.
const spareAfter = 5 * time.Second

// errSlower: la de repuesto arrancó antes. No se marca como muerta: puede que
// solo sea lenta.
var errSlower = errors.New("sin pares suficientes: la siguiente fuente ha arrancado antes")

type opened struct {
	src torrentstream.Playable
	err error
}

func (p *Player) openAsync(ctx context.Context, key string) <-chan opened {
	ch := make(chan opened, 1)
	go func() {
		src, err := p.source(ctx, key)
		ch <- opened{src, err}
	}()
	return ch
}

// torrentOrSpare abre el torrent key. Si tarda, abre también next, que es el
// que la web pedirá si este falla: así ya está en marcha.
func (p *Player) torrentOrSpare(ctx context.Context, key, next string) (torrentstream.Playable, error) {
	ref, _ := p.st.Torrent(key)
	// Dos ficheros del mismo torrent arrancan igual, y cerrar uno cierra el otro.
	if spare, ok := p.st.Torrent(next); !ok || spare.Magnet == ref.Magnet {
		return p.source(ctx, key)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	first := p.openAsync(ctx, key)
	select {
	case r := <-first:
		return r.src, r.err
	case <-time.After(p.spareAfter):
	}

	// Sobrevive a esta petición: la usa la siguiente.
	spareCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*torrentStartWait)
	spare := p.openAsync(spareCtx, next)
	select {
	case r := <-first:
		if r.err == nil {
			stop()
			go p.closeOpened(spare, 0)
			return r.src, nil
		}
		go func() {
			defer stop()
			p.closeOpened(spare, p.grace)
		}()
		return nil, r.err
	case s := <-spare:
		stop()
		if s.err != nil {
			r := <-first
			return r.src, r.err
		}
		cancel()
		go p.closeOpened(first, 0)
		time.AfterFunc(p.grace, func() { p.closeTorrent(s.src.InfoHash()) })
		return nil, errSlower
	}
}

// closeOpened cierra lo que se abra si pasado wait no lo ve nadie.
func (p *Player) closeOpened(ch <-chan opened, wait time.Duration) {
	if r := <-ch; r.err == nil {
		time.AfterFunc(wait, func() { p.closeTorrent(r.src.InfoHash()) })
	}
}
