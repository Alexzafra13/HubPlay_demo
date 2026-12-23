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
func (s *Session) pace(p *ffmpegProcess, pid, start int, every time.Duration) {
	since := time.Now()
	next := start // el siguiente que tiene que hacer este ffmpeg
	tick := time.NewTicker(every)
	defer tick.Stop()
	paused := false
	for {
		select {
		case <-p.done:
			return
		case <-tick.C:
		}
		// Solo los suyos: tras un salto atrás puede haber otros de antes, y
		// si contaran se pararía sin haber llegado a donde acababan.
		for s.madeSince(next, since) {
			next++
		}
		ahead := next - int(s.requested.Load())
		switch {
		case !paused && ahead >= paceAhead:
			paused = procutil.Suspend(pid) == nil
		case paused && ahead < paceResume:
			paused = procutil.Resume(pid) != nil
		}
	}
}

func (s *Session) madeSince(segment int, t time.Time) bool {
	st, err := os.Stat(s.SegmentPath(segment))
	return err == nil && !st.ModTime().Before(t)
}
