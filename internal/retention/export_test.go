package retention

import "time"

func (r *Runner) WaitForSweep(n int64, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for r.sweepsDone.Load() < n {
		select {
		case <-r.sweepsDoneNotify:
		case <-deadline:
			return r.sweepsDone.Load() >= n
		}
	}
	return true
}
