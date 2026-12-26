package procutil

import "os/exec"

// RunBackground es cmd.Run para una tarea que nadie espera: baja la
// prioridad del proceso para que no le quite CPU ni disco a lo que se está
// viendo. Con la E/S en "idle" puede tardar mucho más: dar tiempo de sobra.
func RunBackground(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	Background(cmd.Process.Pid)
	return cmd.Wait()
}
