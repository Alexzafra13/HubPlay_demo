package upload_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hubplay/internal/auth"
	"hubplay/internal/event"
	"hubplay/internal/upload"
)

// tusServer monta el handler como en producción: detrás de la sesión, con
// StripPrefix y con los topes de tiempo del servidor HTTP.
func tusServer(t *testing.T, svc *upload.Service, writeTimeout time.Duration) string {
	t.Helper()
	tus, err := upload.NewTusdHandler(svc, "/api/v1/uploads/")
	if err != nil {
		t.Fatal(err)
	}
	withUser := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("X-Test-User")
		if user == "" {
			user = "u-alex"
		}
		r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{UserID: user}))
		http.StripPrefix("/api/v1/uploads", tus).ServeHTTP(w, r)
	})
	srv := httptest.NewUnstartedServer(withUser)
	srv.Config.WriteTimeout = writeTimeout
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL
}

func tusDo(t *testing.T, method, url string, body io.Reader, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func tusCreate(t *testing.T, base, name string, size int) string {
	t.Helper()
	resp := tusDo(t, http.MethodPost, base+"/api/v1/uploads/", nil, map[string]string{
		"Upload-Length":   fmt.Sprint(size),
		"Upload-Metadata": "filename " + base64.StdEncoding.EncodeToString([]byte(name)),
	})
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("create: status %d: %s", resp.StatusCode, body)
	}
	return resp.Header.Get("Location")
}

func tusPatch(t *testing.T, url string, body io.Reader, offset int) *http.Response {
	t.Helper()
	return tusDo(t, http.MethodPatch, url, body, map[string]string{
		"Content-Type": "application/offset+octet-stream", "Upload-Offset": fmt.Sprint(offset),
	})
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func fakeMKV(size int) []byte {
	b := make([]byte, size)
	copy(b, []byte{0x1A, 0x45, 0xDF, 0xA3})
	return b
}

// Una subida entera por HTTP: es lo que hace el navegador.
func TestTus_SubidaCompleta(t *testing.T) {
	svc, _, audit, _, stagingRoot, libDir := newServiceFixture(t)
	base := tusServer(t, svc, 0)

	loc := tusCreate(t, base, "Peli.mkv", 2048)
	pr, pw := io.Pipe()
	go func() { _, _ = pw.Write(fakeMKV(2048)); _ = pw.Close() }()
	if resp := tusPatch(t, loc, pr, 0); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("patch: status %d", resp.StatusCode)
	}
	eventually(t, "accepted", func() bool { return audit.lastOutcome() == "accepted" })
	if fi, err := os.Stat(filepath.Join(libDir, "Peli.mkv")); err != nil || fi.Size() != 2048 {
		t.Fatalf("file not in library: %v", err)
	}
	eventually(t, "staging clean", func() bool {
		left, _ := filepath.Glob(filepath.Join(stagingRoot, "*.info"))
		return len(left) == 0
	})
}

// Un trozo que tarda más que el WriteTimeout del servidor.
func TestTus_LineaLenta(t *testing.T) {
	svc, _, audit, _, _, _ := newServiceFixture(t)
	loc := tusCreate(t, tusServer(t, svc, 100*time.Millisecond), "Peli.mkv", 2048)
	pr, pw := io.Pipe()
	go func() {
		data := fakeMKV(2048)
		_, _ = pw.Write(data[:1024])
		time.Sleep(300 * time.Millisecond)
		_, _ = pw.Write(data[1024:])
		_ = pw.Close()
	}()
	if resp := tusPatch(t, loc, pr, 0); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("patch: status %d", resp.StatusCode)
	}
	eventually(t, "accepted", func() bool { return audit.lastOutcome() == "accepted" })
}

// Sin permiso, sin sitio o sin biblioteca es un 403 al empezar: con un 500 el
// navegador reintentaba.
func TestTus_RechazoEs403(t *testing.T) {
	svc, users, _, _, _, _ := newServiceFixture(t)
	users.maxRes = 100
	base := tusServer(t, svc, 0)
	resp := tusDo(t, http.MethodPost, base+"/api/v1/uploads/", nil, map[string]string{
		"Upload-Length":   "2048",
		"Upload-Metadata": "filename " + base64.StdEncoding.EncodeToString([]byte("Peli.mkv")),
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("over quota: status %d, want 403", resp.StatusCode)
	}
}

// Cancelar con todo subido no devuelve la cuota por su lado: ya está Finish.
func TestTus_CancelarYaCompleta(t *testing.T) {
	svc, users, _, bus, stagingRoot, _ := newServiceFixture(t)
	base := tusServer(t, svc, 0)

	half := tusCreate(t, base, "A.mkv", 2048)
	tusPatch(t, half, bytes.NewReader(fakeMKV(1024)), 0)
	if resp := tusDo(t, http.MethodDelete, half, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel half: status %d", resp.StatusCode)
	}
	eventually(t, "aborted", func() bool { return bus.terminalType() == event.UploadError })
	if users.used != 0 {
		t.Errorf("used=%d after cancel", users.used)
	}

	// Offset = tamaño en disco, sin pasar por Finish.
	full := tusCreate(t, base, "B.mkv", 4)
	blob := filepath.Join(stagingRoot, "u-alex", filepath.Base(full), "B.mkv")
	if err := os.WriteFile(blob, []byte("done"), 0o600); err != nil {
		t.Fatal(err)
	}
	if resp := tusDo(t, http.MethodDelete, full, nil, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("cancel complete: status %d, want 409", resp.StatusCode)
	}
}
