package library

import (
	"sync/atomic"
	"time"
)

func (w *FSWatcher) SetDebounce(d time.Duration)       { w.debounce = d }
func (w *FSWatcher) TestDebounce() time.Duration       { return w.debounce }
func (w *FSWatcher) SetReconcileEvery(d time.Duration) { w.reconcileEvery = d }
func (w *FSWatcher) WalksDone() int64                  { return w.walksDone.Load() }
func (w *FSWatcher) ReconcileDone() int64              { return w.reconcileDone.Load() }

func (w *FSWatcher) WaitForWalksDone(n int64, timeout time.Duration) bool {
	return waitForCount(&w.walksDone, w.walksDoneNotify, n, timeout)
}

func (w *FSWatcher) WaitForReconcileDone(n int64, timeout time.Duration) bool {
	return waitForCount(&w.reconcileDone, w.reconcileDoneNotify, n, timeout)
}

func waitForCount(count *atomic.Int64, changed <-chan struct{}, n int64, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for count.Load() < n {
		select {
		case <-changed:
		case <-deadline:
			return count.Load() >= n
		}
	}
	return true
}
