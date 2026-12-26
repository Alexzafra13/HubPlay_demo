//go:build !unix && !windows

package procutil

import (
	"errors"
	"os/exec"
)

// SetProcessGroup is a no-op on platforms without POSIX process groups.
// The single-process kill path below is the best available.
func SetProcessGroup(cmd *exec.Cmd) {}

// Suspend y Resume: aquí no se puede poner en pausa un proceso.
func Suspend(int) error { return errors.ErrUnsupported }

// Resume: ver Suspend.
func Resume(int) error { return errors.ErrUnsupported }

// KillProcessGroup kills the single process; process-group semantics
// aren't available on this platform. Safe on a nil/never-started process.
func KillProcessGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
