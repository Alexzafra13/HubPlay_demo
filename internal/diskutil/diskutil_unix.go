//go:build linux || darwin || freebsd || netbsd || openbsd

package diskutil

import (
	"syscall"
)

// FreeBytes (Unix): los bytes libres en el disco del directorio dir, con
// Statfs. Bavail (lo disponible sin ser root) y no Bfree, que contaría la
// reserva de root y daría una cifra demasiado optimista.
func FreeBytes(dir string) (uint64, error) {
	if dir == "" {
		dir = "."
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
