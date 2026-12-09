package handlers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// FileReady dice si path existe y ya tiene datos.
func FileReady(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

// WaitForFile espera a que ffmpeg escriba path. Corta si el cliente se va.
func WaitForFile(ctx context.Context, path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for !FileReady(path) {
		if !time.Now().Before(deadline) {
			return fmt.Errorf("timeout waiting for %s", filepath.Base(path))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil
}
