package procutil

import (
	"bufio"
	"os/exec"
	"testing"
	"time"
)

// Matar solo al lanzador dejaba vivo al hijo, que mantiene abierta la salida.
func TestKillProcessGroup_MataTambienAlHijo(t *testing.T) {
	cmd := exec.Command("cmd", "/c", "ping -n 30 127.0.0.1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	read := bufio.NewScanner(out)
	for read.Scan() && read.Text() == "" { // con la primera línea, ping ya corre
	}
	if err := KillProcessGroup(cmd); err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		for read.Scan() {
		}
		close(closed)
	}()
	select {
	case <-closed:
		_ = cmd.Wait()
	case <-time.After(5 * time.Second):
		t.Fatal("el hijo sigue vivo")
	}
}
