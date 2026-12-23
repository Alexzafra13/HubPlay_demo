//go:build linux

package procutil

import "syscall"

const (
	ioprioWhoProcess = 1
	ioprioClassIdle  = 3
	ioprioClassShift = 13
)

// Background baja la prioridad de un proceso ya arrancado: nice 10 y E/S
// en clase "idle" (solo usa el disco cuando nadie más lo pide). Para las
// tareas de fondo que leen ficheros enteros (indexar keyframes) en un
// disco compartido con Plex, Jellyfin o una reproducción. Errores, sin
// importancia: el proceso sigue igual.
func Background(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 10)
	_, _, _ = syscall.Syscall(syscall.SYS_IOPRIO_SET, ioprioWhoProcess, uintptr(pid),
		ioprioClassIdle<<ioprioClassShift)
}
