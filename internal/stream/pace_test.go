//go:build unix

package stream

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"hubplay/internal/procutil"
)

func readySegments(t *testing.T, s *Session, from, to int) {
	t.Helper()
	for i := from; i < to; i++ {
		if err := os.WriteFile(s.SegmentPath(i), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// processState: "T" si está en pausa.
func processState(t *testing.T, pid int) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", "state=", "-p", fmt.Sprint(pid)).Output()
	if err != nil || len(out) == 0 {
		t.Skip("sin ps:", err)
	}
	return string(out[:1])
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

// Con 5 minutos hechos por delante, la conversión espera; al avanzar el
// reproductor sigue, y en pausa también se puede parar del todo.
func TestSession_NoConvierteMuyPorDelante(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	procutil.SetProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Skip("sin sleep:", err)
	}
	pid := cmd.Process.Pid
	p := &ffmpegProcess{cancel: func() { _ = procutil.KillProcessGroup(cmd) }, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	s := &Session{OutputDir: t.TempDir()}
	s.Requested(100)
	readySegments(t, s, 100, 100+paceAhead)
	go s.pace(p, pid, 5*time.Millisecond)

	eventually(t, "debería esperar", func() bool { return processState(t, pid) == "T" })
	s.Requested(100 + paceAhead - paceResume + 1)
	eventually(t, "el reproductor avanzó: debería seguir", func() bool { return processState(t, pid) != "T" })
	s.Requested(100)
	eventually(t, "debería esperar otra vez", func() bool { return processState(t, pid) == "T" })
	p.kill(5 * time.Second)
	select {
	case <-p.done:
	default:
		t.Fatal("en pausa no se puede parar")
	}
}

// Tras un salto atrás quedan segmentos de antes más adelante: no cuentan
// como adelanto, o el nuevo ffmpeg se pararía sin haber hecho el pedido.
func TestSession_AdelantoSoloDeSegmentosSeguidos(t *testing.T) {
	s := &Session{OutputDir: t.TempDir()}
	readySegments(t, s, 200, 300)
	s.Requested(100)
	if n := s.readyAhead(paceAhead); n != 0 {
		t.Errorf("adelanto %d sin el segmento pedido", n)
	}
	readySegments(t, s, 100, 103)
	if n := s.readyAhead(paceAhead); n != 3 {
		t.Errorf("adelanto %d, quería 3", n)
	}
}
