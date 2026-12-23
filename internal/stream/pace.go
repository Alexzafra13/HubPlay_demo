package stream

import (
	"os"
	"time"

	"hubplay/internal/procutil"
)

// Freno de la conversión. Sin él, ffmpeg iba a toda velocidad hasta el
// final de la película aunque se vieran diez minutos: CPU, gráfica y disco
// de más, y menos sitio para lo que ven los demás.

const (
	// paceAhead: trozos (6 s) listos por delante del último pedido con los
	// que se deja de convertir: 5 minutos.
	paceAhead = 50
	// paceResume: con estos se sigue; margen de sobra para volver a arrancar.
	paceResume = 30
	paceEvery  = 2 * time.Second
)

// Requested anota el segmento que acaba de pedir el reproductor.
func (s *Session) Requested(segment int) { s.requested.Store(int64(segment)) }

// pace para y reanuda el proceso según lo que lleve de adelanto, hasta que
// termina. En Windows no hay forma de pararlo y sigue como siempre.
func (s *Session) pace(p *ffmpegProcess, pid int, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	paused := false
	for {
		select {
		case <-p.done:
			return
		case <-tick.C:
		}
		ahead := s.readyAhead(paceAhead)
		switch {
		case !paused && ahead >= paceAhead:
			paused = procutil.Suspend(pid) == nil
		case paused && ahead < paceResume:
			paused = procutil.Resume(pid) != nil
		}
	}
}

// readyAhead: segmentos seguidos ya hechos desde el último pedido, como
// mucho limit. Seguidos: puede haber otros más adelante, de antes de un salto.
func (s *Session) readyAhead(limit int) int {
	from := int(s.requested.Load())
	for n := range limit {
		if _, err := os.Stat(s.SegmentPath(from + n)); err != nil {
			return n
		}
	}
	return limit
}
