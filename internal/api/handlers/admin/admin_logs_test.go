package admin_test

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hubplay/internal/api/handlers/admin"
	"hubplay/internal/logging"
)

// Al reconectar (un proxy corta, el portátil se duerme) el panel repetía
// las últimas 100 líneas. Con Last-Event-ID se sigue donde se quedó.
func TestLogsStream_ResumesAfterLastEventID(t *testing.T) {
	buf := logging.NewBuffer(slog.NewTextHandler(io.Discard, nil), 50)
	log := slog.New(buf)
	srv := httptest.NewServer(http.HandlerFunc(admin.NewAdminLogsHandler(buf, nil).Stream))
	defer srv.Close()

	read := func(lastID string, want int) (ids, msgs []string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		if lastID != "" {
			req.Header.Set("Last-Event-ID", lastID)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck
		sc := bufio.NewScanner(res.Body)
		for len(msgs) < want && sc.Scan() {
			if id, ok := strings.CutPrefix(sc.Text(), "id: "); ok {
				ids = append(ids, id)
			}
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				_, rest, _ := strings.Cut(data, `"msg":"`)
				msg, _, _ := strings.Cut(rest, `"`)
				msgs = append(msgs, msg)
			}
		}
		return ids, msgs
	}

	log.Info("a")
	log.Info("b")
	ids, msgs := read("", 2)
	if strings.Join(msgs, "") != "ab" || len(ids) != 2 {
		t.Fatalf("first connect: ids %v msgs %v", ids, msgs)
	}
	log.Info("c")
	if _, msgs := read(ids[1], 1); strings.Join(msgs, "") != "c" {
		t.Errorf("reconnect got %v, want only c", msgs)
	}
}
