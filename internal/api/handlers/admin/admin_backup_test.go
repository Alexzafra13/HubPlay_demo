package admin_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hubplay/internal/api/handlers/admin"
	"hubplay/internal/db"
)

// deadlineRecorder apunta si se quitan los topes de tiempo del servidor.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	noRead, noWrite bool
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error {
	d.noRead = t.IsZero()
	return nil
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.noWrite = t.IsZero()
	return nil
}

func restore(t *testing.T, dir, field, content string) *deadlineRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("otro", "x")
	part, err := form.CreateFormFile(field, "copia.db")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, content)
	_ = form.Close()

	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	admin.NewAdminBackupHandler(db.DriverSQLite, nil, filepath.Join(dir, "hubplay.db"), nil, newSilentLogger()).Upload(rec, req)
	return rec
}

func TestBackup_Restaurar(t *testing.T) {
	dir := t.TempDir()
	content := "SQLite format 3\x00" + strings.Repeat("x", 5000)
	rec := restore(t, dir, "backup", content)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	got, err := os.ReadFile(filepath.Join(dir, db.PendingRestoreFilename))
	if err != nil || string(got) != content {
		t.Errorf("copia guardada: %d bytes, %v", len(got), err)
	}
	// Una copia de más de 15 s de subida se cortaba.
	if !rec.noRead || !rec.noWrite {
		t.Error("siguen puestos los topes de tiempo del servidor")
	}
}

func TestBackup_RestaurarRechaza(t *testing.T) {
	for name, tc := range map[string]struct{ field, content string }{
		"otro fichero": {"backup", "no soy una base de datos"},
		"sin campo":    {"copia", "SQLite format 3\x00"},
	} {
		dir := t.TempDir()
		if rec := restore(t, dir, tc.field, tc.content); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, rec.Code)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: queda %v", name, left)
		}
	}
}

func TestAdminDB_Migrate_SinTopeDeTiempo(t *testing.T) {
	h, saver, _, _ := newTestAdminDBHandler(t)
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h.Migrate(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"target_dsn":"postgres://127.0.0.1:1/x"}`)))
	if !rec.noWrite {
		t.Error("a los 30 s se cortaría la copia")
	}
	if !strings.Contains(rec.Body.String(), `"event":"error"`) || saver.CallCount() != 0 {
		t.Errorf("respuesta: %s", rec.Body)
	}
}
