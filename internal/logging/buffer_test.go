package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
)

func newTestBuffer(capacity int) (*slog.Logger, *Buffer) {
	b := NewBuffer(slog.NewTextHandler(io.Discard, nil), capacity)
	return slog.New(b), b
}

// Casi todos los módulos registran con un logger hijo: sus entradas no
// salían en el historial del panel, y en vivo salían sin módulo.
func TestBuffer_ChildLoggersShareTheRing(t *testing.T) {
	root, buf := newTestBuffer(10)
	child := root.With("module", "scanner")

	ch, cancel := buf.Subscribe()
	defer cancel()
	root.Info("uno")
	child.Info("dos", "path", "/x")

	got := buf.Snapshot(0)
	if len(got) != 2 || got[0].Message != "uno" || got[1].Message != "dos" {
		t.Fatalf("snapshot = %+v", got)
	}
	if got[1].Attrs["module"] != "scanner" || got[1].Attrs["path"] != "/x" {
		t.Errorf("attrs = %v", got[1].Attrs)
	}
	<-ch
	if live := <-ch; live.Attrs["module"] != "scanner" {
		t.Errorf("live attrs = %v", live.Attrs)
	}
}

func TestBuffer_WrapsAcrossLoggers(t *testing.T) {
	root, buf := newTestBuffer(4)
	loggers := []*slog.Logger{root, root.With("module", "a"), root.With("module", "b")}
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() { loggers[i%3].Info(fmt.Sprint(i)) })
	}
	wg.Wait()
	root.Info("última")
	got := buf.Snapshot(0)
	if len(got) != 4 || got[3].Message != "última" {
		t.Fatalf("snapshot = %+v", got)
	}
}

// El panel lo lee cualquier admin: ni claves ni listas con contraseña.
func TestBuffer_RedactsAndShowsErrors(t *testing.T) {
	root, buf := newTestBuffer(10)
	root.With("token", "abc").Warn("x",
		"m3u_url", "http://h/get.php?username=u&password=p",
		"error", errors.New("boom"))

	attrs := buf.Snapshot(0)[0].Attrs
	want := map[string]any{
		"token":   "[REDACTED]",
		"m3u_url": "http://h/get.php?username=REDACTED&password=REDACTED",
		"error":   "boom",
	}
	for k, v := range want {
		if attrs[k] != v {
			t.Errorf("%s = %v, want %v", k, attrs[k], v)
		}
	}
}
