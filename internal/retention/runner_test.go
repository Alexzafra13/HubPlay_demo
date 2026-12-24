package retention_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/retention"
)

type fakeEPG struct {
	mu     sync.Mutex
	calls  int32
	last   time.Duration
	failOn int32 // call number that should error (1-indexed; 0 = never)
}

func (f *fakeEPG) CleanupOldPrograms(_ context.Context, window time.Duration) (int64, error) {
	n := atomic.AddInt32(&f.calls, 1)
	f.mu.Lock()
	f.last = window
	f.mu.Unlock()
	if f.failOn != 0 && n == f.failOn {
		return 0, errors.New("simulated EPG failure")
	}
	return 7, nil
}

type fakeAudit struct {
	calls      int32
	failOn     int32
	mu         sync.Mutex
	lastCutoff time.Time
}

func (f *fakeAudit) PruneAuditBefore(_ context.Context, cutoff time.Time) (int64, error) {
	n := atomic.AddInt32(&f.calls, 1)
	f.mu.Lock()
	f.lastCutoff = cutoff
	f.mu.Unlock()
	if f.failOn != 0 && n == f.failOn {
		return 0, errors.New("simulated audit failure")
	}
	return 3, nil
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(nil, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

// TestRunner_RunsBothCleanersOnStartup pins the contract that the
// initial sweep happens immediately on Start so a fresh restart
// reflects the configured retention window without waiting a full
// interval.
func TestRunner_RunsBothCleanersOnStartup(t *testing.T) {
	epg := &fakeEPG{}
	audit := &fakeAudit{}
	cfg := config.RetentionConfig{
		EPGPrograms:        12 * time.Hour,
		FederationAuditLog: 7 * 24 * time.Hour,
		SweepInterval:      24 * time.Hour,
	}
	r := retention.New(cfg, epg, audit, nil, nil, nil, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	t.Cleanup(r.Stop)

	if !r.WaitForSweep(1, 2*time.Second) {
		t.Fatalf("startup sweep did not run within 2s (epg=%d audit=%d)",
			epg.calls, audit.calls)
	}

	epg.mu.Lock()
	if epg.last != cfg.EPGPrograms {
		t.Errorf("EPG window passed through wrong: want %v, got %v", cfg.EPGPrograms, epg.last)
	}
	epg.mu.Unlock()
}

// TestRunner_DisabledOnZeroInterval guards the operator-disable knob:
// setting sweep_interval <= 0 must NOT spin a 0-duration ticker (Go
// panics) and must NOT invoke either cleaner.
func TestRunner_DisabledOnZeroInterval(t *testing.T) {
	epg := &fakeEPG{}
	audit := &fakeAudit{}
	cfg := config.RetentionConfig{
		EPGPrograms:        24 * time.Hour,
		FederationAuditLog: 30 * 24 * time.Hour,
		SweepInterval:      0,
	}
	r := retention.New(cfg, epg, audit, nil, nil, nil, quietLogger())
	r.Start(context.Background())
	t.Cleanup(r.Stop)

	// Start returns immediately without goroutine when interval=0.
	if got := atomic.LoadInt32(&epg.calls); got != 0 {
		t.Errorf("EPG cleanup must not run when interval=0, got %d calls", got)
	}
	if got := atomic.LoadInt32(&audit.calls); got != 0 {
		t.Errorf("audit prune must not run when interval=0, got %d calls", got)
	}
}

// TestRunner_NilDepsAreSafe — operators who run without IPTV or
// federation must still be able to wire the runner without nil panics.
func TestRunner_NilDepsAreSafe(t *testing.T) {
	cfg := config.RetentionConfig{
		EPGPrograms:        24 * time.Hour,
		FederationAuditLog: 30 * 24 * time.Hour,
		SweepInterval:      24 * time.Hour,
	}
	r := retention.New(cfg, nil, nil, nil, nil, nil, quietLogger())
	r.Start(context.Background())
	t.Cleanup(r.Stop)
	if !r.WaitForSweep(1, 2*time.Second) {
		t.Fatal("startup sweep did not complete — possible panic")
	}
}

// TestRunner_OneCleanerFailureDoesNotBlockTheOther — independent paths
// (EPG and federation audit) must not chain failures.
func TestRunner_OneCleanerFailureDoesNotBlockTheOther(t *testing.T) {
	epg := &fakeEPG{failOn: 1}
	audit := &fakeAudit{}
	cfg := config.RetentionConfig{
		EPGPrograms:        24 * time.Hour,
		FederationAuditLog: 30 * 24 * time.Hour,
		SweepInterval:      24 * time.Hour,
	}
	r := retention.New(cfg, epg, audit, nil, nil, nil, quietLogger())
	r.Start(context.Background())
	t.Cleanup(r.Stop)

	if !r.WaitForSweep(1, 2*time.Second) {
		t.Fatalf("audit prune was skipped after EPG failure (calls=%d)", audit.calls)
	}
}

func TestRunner_AuditCutoffDeterministic(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clk := &clock.Mock{CurrentTime: now}
	audit := &fakeAudit{}
	window := 7 * 24 * time.Hour
	cfg := config.RetentionConfig{
		FederationAuditLog: window,
		SweepInterval:      24 * time.Hour,
	}
	r := retention.New(cfg, nil, audit, nil, nil, clk, quietLogger())
	r.Start(context.Background())
	t.Cleanup(r.Stop)

	if !r.WaitForSweep(1, 2*time.Second) {
		t.Fatal("startup sweep did not run")
	}

	audit.mu.Lock()
	got := audit.lastCutoff
	audit.mu.Unlock()
	want := now.Add(-window)
	if !got.Equal(want) {
		t.Errorf("cutoff = %v, want %v", got, want)
	}
}

type fakeWatchLog struct{ cutoff chan time.Time }

func (f fakeWatchLog) PruneWatchLogBefore(_ context.Context, cutoff time.Time) (int64, error) {
	f.cutoff <- cutoff
	return 1, nil
}

func TestRunner_PrunesWatchLog(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	watch := fakeWatchLog{cutoff: make(chan time.Time, 1)}
	cfg := config.RetentionConfig{WatchLog: 48 * time.Hour, SweepInterval: 24 * time.Hour}
	r := retention.New(cfg, nil, nil, watch, nil, &clock.Mock{CurrentTime: now}, quietLogger())
	r.Start(context.Background())
	t.Cleanup(r.Stop)
	if !r.WaitForSweep(1, 2*time.Second) {
		t.Fatal("el primer barrido no ha corrido")
	}
	if got := <-watch.cutoff; !got.Equal(now.Add(-48 * time.Hour)) {
		t.Errorf("corte = %v", got)
	}
}

type fakeCodes struct {
	mu     sync.Mutex
	cutoff time.Time
}

func (f *fakeCodes) DeleteExpired(_ context.Context, olderThan time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cutoff = olderThan
	return nil
}

// Cada intento de emparejar una tele deja una fila en device_codes: si el
// barrido no las quita, se acumulan para siempre.
func TestRunner_PurgesExpiredDeviceCodes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	codes := &fakeCodes{}
	cfg := config.RetentionConfig{SweepInterval: 24 * time.Hour}
	r := retention.New(cfg, nil, nil, nil, codes, &clock.Mock{CurrentTime: now}, quietLogger())
	r.Start(context.Background())
	t.Cleanup(r.Stop)

	if !r.WaitForSweep(1, 2*time.Second) {
		t.Fatal("el primer barrido no ha corrido")
	}
	codes.mu.Lock()
	defer codes.mu.Unlock()
	if !codes.cutoff.Equal(now) {
		t.Errorf("corte = %v, want %v", codes.cutoff, now)
	}
}
