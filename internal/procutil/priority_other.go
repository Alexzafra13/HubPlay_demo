//go:build !linux

package procutil

// Background no hace nada fuera de Linux: los servidores de HubPlay son
// Linux (Docker) y la E/S en clase idle es propia de Linux.
func Background(pid int) {}
