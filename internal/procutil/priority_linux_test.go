//go:build linux

package procutil

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestBackground_BajaCPUyDisco(t *testing.T) {
	cmd := exec.Command("sleep", "5")
	if err := cmd.Start(); err != nil {
		t.Skip("sin sleep:", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	Background(pid)

	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		t.Fatal(err)
	}
	// El campo 19 es el nice; el nombre (campo 2) va entre paréntesis.
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+2:]))
	if nice := fields[16]; nice != "10" {
		t.Errorf("nice %s, quería 10", nice)
	}
	prio, _, errno := syscall.Syscall(syscall.SYS_IOPRIO_GET, ioprioWhoProcess, uintptr(pid), 0)
	if errno != 0 {
		t.Skip("ioprio_get no disponible:", errno)
	}
	if class := prio >> ioprioClassShift; class != ioprioClassIdle {
		t.Errorf("clase de E/S %d, quería idle (%d)", class, ioprioClassIdle)
	}
}

// El proceso corre ya con la prioridad baja, y su salida y su error llegan
// como con cmd.Run.
func TestRunBackground(t *testing.T) {
	var out strings.Builder
	cmd := exec.Command("sh", "-c", "sleep 0.3; cut -d')' -f2 /proc/$$/stat | cut -d' ' -f18")
	cmd.Stdout = &out
	if err := RunBackground(cmd); err != nil {
		t.Fatal(err)
	}
	if nice := strings.TrimSpace(out.String()); nice != "10" {
		t.Errorf("nice %q, quería 10", nice)
	}
	if err := RunBackground(exec.Command("sh", "-c", "exit 3")); err == nil {
		t.Error("el fallo del proceso no llega")
	}
	if err := RunBackground(exec.Command("/no/existe")); err == nil {
		t.Error("no poder arrancarlo no da error")
	}
}
