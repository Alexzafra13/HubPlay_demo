package iptv

// Test-only hooks that live outside the production binary. Go's
// build system only compiles *_test.go files during `go test`, so
// these functions are invisible to callers outside tests and don't
// appear in the shipped binary.

import (
	"context"
	"time"
)

// TickOnce runs exactly one polling pass. Used by tests to avoid
// sleeping for tickInterval; production uses the internal loop.
func (s *Scheduler) TickOnce(ctx context.Context) { s.tick(ctx) }

// SetTickInterval lets tests speed up the loop without spawning a
// real ticker-based wait.
func (s *Scheduler) SetTickInterval(d time.Duration) { s.tickInterval = d }

func (m *TransmuxManager) WaitForActiveSessions(want int, timeout time.Duration) bool {
	return m.waitFor(timeout, func() bool { return m.ActiveSessions() == want })
}

func (m *TransmuxManager) WaitForDecodeMode(channelID string, want decodeMode, timeout time.Duration) bool {
	return m.waitFor(timeout, func() bool { return m.pickDecodeMode(channelID) == want })
}

func (m *TransmuxManager) waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.After(timeout)
	for !cond() {
		select {
		case <-m.changes:
		case <-deadline:
			return cond()
		}
	}
	return true
}
