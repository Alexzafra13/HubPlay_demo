package library

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/procutil"
)

// Encontrar los créditos finales en la imagen: letras claras sobre fondo
// negro durante un buen rato y hasta (casi) el final del fichero.

// creditsFrame: un fotograma clave del final de la película.
type creditsFrame struct {
	at time.Duration
	// black: % de la imagen en negro puro. max: lo más claro que hay (0-255).
	black, max int
}

const (
	// Con texto denso a dos columnas queda en negro bastante más que esto;
	// en una escena de noche, casi nunca.
	creditsBlackPct = 75
	// Letras: algo claro sobre ese negro.
	creditsTextLuma = 120
	// Menos seguido que esto puede ser una escena a oscuras.
	creditsMinRun = 60 * time.Second
	// Un logo o un fotograma suelto no parte los créditos (los fotogramas
	// clave suelen ir cada 2-10 s).
	creditsMaxBreak = 25 * time.Second
	// Lo que puede venir detrás: la escena de después de los créditos.
	creditsMaxTail = 4 * time.Minute
	// Tramo final que se mira.
	creditsWindowPct = 15
	creditsWindowMax = 20 * time.Minute
	creditsTimeout   = 10 * time.Minute
)

// findCredits: dónde empieza el tramo de créditos; ok=false si no hay uno
// claro. Ante la duda no los hay: cortar el final de una película es mucho
// peor que emitir los créditos.
func findCredits(frames []creditsFrame, duration time.Duration) (time.Duration, bool) {
	var best, cur struct {
		start, end   time.Duration
		frames, text int
	}
	other := false // hubo imagen desde el último negro
	for _, f := range frames {
		if f.black < creditsBlackPct {
			other = true
			continue
		}
		if cur.frames == 0 || other && f.at-cur.end > creditsMaxBreak {
			cur.start, cur.frames, cur.text = f.at, 0, 0
		}
		other = false
		cur.end = f.at
		cur.frames++
		if f.max >= creditsTextLuma {
			cur.text++
		}
		if cur.end-cur.start > best.end-best.start {
			best = cur
		}
	}
	ok := best.end-best.start >= creditsMinRun &&
		best.text*2 >= best.frames &&
		duration-best.end <= creditsMaxTail
	return best.start, ok
}

// creditsWindow: desde dónde se mira el fichero.
func creditsWindow(duration time.Duration) time.Duration {
	return duration - min(duration*creditsWindowPct/100, creditsWindowMax)
}

// tailFrames mide los fotogramas clave desde `from`. Solo decodifica esos,
// en pequeño: el coste es leer el final del fichero.
func tailFrames(ctx context.Context, path string, from time.Duration) ([]creditsFrame, error) {
	ctx, cancel := context.WithTimeout(ctx, creditsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-nostdin", "-v", "error",
		"-threads", "2",
		"-skip_frame", "nokey",
		"-ss", strconv.FormatFloat(from.Seconds(), 'f', 0, 64),
		"-i", "file:"+path,
		"-map", "0:V:0",
		"-vf", "scale=640:-2,format=yuv420p,signalstats,blackframe=amount=0:threshold=24,metadata=print:file=-",
		"-f", "null", "-",
	)
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	// Que no le quite disco ni CPU a una reproducción.
	procutil.Background(cmd.Process.Pid)
	frames := parseCreditsFrames(out, from)
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("ffmpeg credits: %w", err)
	}
	return frames, nil
}

// parseCreditsFrames lee la salida de `metadata=print`: una línea
// "frame:N pts:N pts_time:S" y debajo sus medidas "clave=valor".
func parseCreditsFrames(r io.Reader, from time.Duration) []creditsFrame {
	var out []creditsFrame
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if _, sec, ok := strings.Cut(line, "pts_time:"); ok {
			s, err := strconv.ParseFloat(strings.TrimSpace(sec), 64)
			if err != nil {
				s = 0
			}
			out = append(out, creditsFrame{at: from + time.Duration(s*float64(time.Second))})
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || len(out) == 0 {
			continue
		}
		n, err := strconv.ParseFloat(value, 64)
		if err != nil {
			continue
		}
		f := &out[len(out)-1]
		switch key {
		case "lavfi.blackframe.pblack":
			f.black = int(n)
		case "lavfi.signalstats.YMAX":
			f.max = int(n)
		}
	}
	return out
}
