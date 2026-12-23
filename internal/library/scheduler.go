package library

import (
	"context"
	"log/slog"
	"time"
)

// Scheduler periodically scans libraries based on their scan_interval.
type Scheduler struct {
	service  *Service
	logger   *slog.Logger
	stopCh   chan struct{}
	interval time.Duration
}

// NewScheduler creates a scheduler that checks for due scans at the given tick interval.
func NewScheduler(service *Service, logger *slog.Logger) *Scheduler {
	return &Scheduler{
		service:  service,
		logger:   logger.With("module", "scheduler"),
		stopCh:   make(chan struct{}),
		interval: 15 * time.Minute, // check every 15 minutes
	}
}

// Start begins the scheduling loop in a goroutine. It performs an initial scan
// of all auto-mode libraries on startup (like Jellyfin's scheduled task behavior).
func (s *Scheduler) Start(ctx context.Context) {
	s.logger.Info("library scan scheduler started", "check_interval", s.interval)

	// Scan all libraries on startup (delayed slightly to let server fully start)
	go func() {
		time.Sleep(5 * time.Second)
		s.logger.Info("running startup scan for all auto-mode libraries")
		s.service.ScanAll(ctx)
	}()

	// Periodic scan loop
	go func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				s.runDueScans(ctx)
			case <-s.stopCh:
				s.logger.Info("scheduler stopped")
				return
			case <-ctx.Done():
				s.logger.Info("scheduler context cancelled")
				return
			}
		}
	}()
}

// Stop gracefully stops the scheduler.
func (s *Scheduler) Stop() {
	close(s.stopCh)
}

func (s *Scheduler) runDueScans(ctx context.Context) {
	libs, err := s.service.List(ctx)
	if err != nil {
		s.logger.Error("scheduler: failed to list libraries", "error", err)
		return
	}

	for _, lib := range libs {
		if lib.ScanMode == "manual" {
			continue
		}

		interval, err := time.ParseDuration(lib.ScanInterval)
		if err != nil {
			interval = 6 * time.Hour // default fallback
		}

		if !scanDue(time.Now(), lib.UpdatedAt, s.service.LastScanStart(lib.ID), interval) {
			continue
		}

		s.logger.Info("scheduled scan due", "library", lib.Name, "interval", interval)
		if err := s.service.Scan(ctx, lib.ID); err != nil {
			s.logger.Warn("scheduled scan failed to start", "library", lib.Name, "error", err)
		}
	}
}

// scanDue: ha pasado el intervalo desde lo último que pasó, la edición de
// la biblioteca o su último escaneo. Solo con la edición, una biblioteca
// sin tocar en 6 h se escaneaba en cada pasada (cada 15 min).
func scanDue(now, updated, lastScan time.Time, interval time.Duration) bool {
	last := updated
	if lastScan.After(last) {
		last = lastScan
	}
	return now.Sub(last) >= interval
}
