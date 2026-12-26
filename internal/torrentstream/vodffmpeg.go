package torrentstream

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"hubplay/internal/procutil"
)

// transcodeStarter runs ffmpeg with the given argv (the manager builds them
// for remux or reencode) and returns a stop func plus a wait func. stop kills
// the process and blocks (bounded) until it has exited so the work dir can be
// removed safely; wait blocks until the process exits and returns its error
// (nil on a clean EOF). The default implementation execs ffmpeg; tests
// inject a fake.
type transcodeStarter func(ctx context.Context, args []string, workDir string) (stop func(), wait func() error, err error)

func (m *VODTransmux) startTranscode(ctx context.Context, s *vodSession, mode PlayMode, info MediaInfo, out AudioOut) error {
	ih := s.infoHash
	if free, err := freeDisk(m.workRoot); err == nil && free < diskMargin {
		return ErrNoSpace
	}
	workDir := filepath.Join(m.workRoot, ih)
	// A previous session for this infohash may have left files behind (e.g.
	// a Windows "file in use" during cleanup); start from a clean dir so a
	// stale playlist from the old run can't satisfy waitFirstSegment.
	_ = os.RemoveAll(workDir)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return fmt.Errorf("torrentstream: vod session dir: %w", err)
	}
	inputURL := m.baseURL + "/r/" + ih
	var args []string
	s.pace.ahead = remuxAhead
	if mode == PlayReencode {
		s.pace.ahead = reencodeAhead
		var limits ReencodeLimits
		if m.limits != nil {
			limits = m.limits(info.Height, info.HDR != "")
		}
		args = buildVODReencodeArgs(inputURL, workDir, info.AudioIndex, info.Start, m.encoder, m.hwAccelInputArgs, out, limits)
	} else {
		args = buildVODRemuxArgs(inputURL, workDir, info.AudioIndex, info.Start, out)
	}
	// Detached context: the transcode outlives the request that triggered it
	// (other viewers join the same HLS output); the reaper stops it on idle.
	stop, wait, err := m.start(context.WithoutCancel(ctx), args, workDir)
	if err != nil {
		_ = os.RemoveAll(workDir)
		return fmt.Errorf("torrentstream: vod start: %w", err)
	}
	// The placeholder was registered by Prepare; fill in the live bits under
	// the lock so Stop/reaper see a consistent session.
	m.mu.Lock()
	s.workDir = workDir
	s.stop = stop
	m.mu.Unlock()
	go m.watchExit(s, wait)

	// Wait for the first segment so the handler can return a playable
	// playlist (bounded; the caller's ctx also applies).
	if err := m.waitFirstSegment(ctx, workDir); err != nil {
		m.Stop(ih)
		return err
	}
	return nil
}

// watchExit tears the session down if ffmpeg dies on its own with an error.
// A clean exit (whole file transcoded) keeps the session: the playlist and
// segments on disk stay servable until the idle reaper collects them. A
// kill requested via Stop is not a crash (stopping flag).
func (m *VODTransmux) watchExit(s *vodSession, wait func() error) {
	err := wait()
	if err == nil && s.broken.Load() {
		err = errSourceCut
	}
	if err == nil || s.stopping.Load() {
		return
	}
	m.mu.Lock()
	live := m.sessions[s.infoHash] == s
	m.mu.Unlock()
	if !live {
		return
	}
	m.logger.Warn("torrentstream: vod transcoder exited with error; dropping session",
		"infohash", s.infoHash, "error", err)
	m.Stop(s.infoHash)
}

// waitFirstSegment polls until ffmpeg has written at least one segment and the
// playlist exists, or ctx/timeout fires.
func (m *VODTransmux) waitFirstSegment(ctx context.Context, workDir string) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	playlist := filepath.Join(workDir, "index.m3u8")
	for {
		if fileExists(playlist) && hasSegment(workDir) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("torrentstream: vod transcode produced no segments in time")
		case <-tick.C:
		}
	}
}

// startFFmpeg is the default transcodeStarter: it launches ffmpeg with the
// given argv and returns a stop func that kills it.
func (m *VODTransmux) startFFmpeg(ctx context.Context, args []string, workDir string) (func(), func() error, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	stderr := newVODStderr(m.logger, filepath.Base(workDir))
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stderr.Close()
		return nil, nil, err
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		// Closing the pipe writer lets the stderr scanner goroutine finish;
		// without it one goroutine per transcode stays blocked in Read.
		_ = stderr.Close()
		close(exited)
	}()
	stop := func() {
		_ = procutil.KillProcessGroup(cmd)
		// Kill is asynchronous: wait (bounded) so the caller can remove the
		// work dir without racing a still-writing ffmpeg (Windows would
		// fail with "file in use"; Linux could leak a late .tmp segment).
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			m.logger.Warn("torrentstream: vod ffmpeg did not exit after kill", "workDir", workDir)
		}
	}
	wait := func() error {
		<-exited
		return waitErr
	}
	return stop, wait, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func hasSegment(workDir string) bool {
	entries, err := os.ReadDir(workDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && IsValidSegmentName(e.Name()) {
			return true
		}
	}
	return false
}
