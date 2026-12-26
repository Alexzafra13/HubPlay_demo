//go:build !linux && !windows

package procutil

// Background no hace nada aquí: solo Linux y Windows.
func Background(int) {}
