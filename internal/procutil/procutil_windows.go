package procutil

import (
	"errors"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SetProcessGroup no hace falta aquí: KillProcessGroup busca a los hijos.
func SetProcessGroup(*exec.Cmd) {}

// Suspend y Resume: aquí no se puede poner en pausa un proceso.
func Suspend(int) error { return errors.ErrUnsupported }

// Resume: ver Suspend.
func Resume(int) error { return errors.ErrUnsupported }

// KillProcessGroup mata el proceso y a sus descendientes. El ffmpeg de
// Chocolatey o Scoop es un lanzador: matando solo ese, el de verdad seguía
// convirtiendo y Wait esperaba a que soltase la salida.
func KillProcessGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	tree := descendants(uint32(cmd.Process.Pid)) //nolint:gosec // los PID de Windows caben
	err := cmd.Process.Kill()
	for _, pid := range tree {
		if h, openErr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); openErr == nil {
			_ = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
		}
	}
	return err
}

// Background baja la prioridad de un proceso ya arrancado y de los que haya
// lanzado, como el nice de Linux. Errores, sin importancia: sigue igual.
func Background(pid int) {
	if pid <= 0 {
		return
	}
	root := uint32(pid) //nolint:gosec // los PID de Windows caben
	for _, pid := range append(descendants(root), root) {
		if h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, pid); err == nil {
			_ = windows.SetPriorityClass(h, windows.BELOW_NORMAL_PRIORITY_CLASS)
			_ = windows.CloseHandle(h)
		}
	}
}

func descendants(root uint32) []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap) //nolint:errcheck
	children := map[uint32][]uint32{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
	}
	var out []uint32
	seen := map[uint32]bool{root: true}
	for queue := []uint32{root}; len(queue) > 0; queue = queue[1:] {
		for _, pid := range children[queue[0]] {
			if !seen[pid] {
				seen[pid] = true
				out = append(out, pid)
				queue = append(queue, pid)
			}
		}
	}
	return out
}
