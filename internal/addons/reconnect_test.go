package addons

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// flakyServer: a partir de la mitad, `bad` peticiones acaban cortadas o se
// quedan calladas (mute); las siguientes van bien.
func flakyServer(t *testing.T, body []byte, bad int32, mute bool) *httptest.Server {
	t.Helper()
	var left atomic.Int32
	left.Store(bad)
	half := len(body) / 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" {
			http.ServeContent(w, r, "p.mp4", time.Time{}, bytes.NewReader(body))
			return
		}
		var from int
		_, _ = fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
		if left.Add(-1) < 0 {
			http.ServeContent(w, r, "p.mp4", time.Time{}, bytes.NewReader(body))
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(body)-from))
		w.WriteHeader(http.StatusPartialContent)
		if from < half {
			_, _ = w.Write(body[from:half])
		}
		w.(http.Flusher).Flush()
		if mute {
			<-r.Context().Done()
			return
		}
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func flakySource(t *testing.T, srv *httptest.Server) *HTTPSource {
	t.Helper()
	prevIdle, prevBackoff := sourceIdle, sourceBackoff
	sourceIdle, sourceBackoff = 100*time.Millisecond, time.Millisecond
	t.Cleanup(func() { sourceIdle, sourceBackoff = prevIdle, prevBackoff })
	src, err := openHTTPSource(context.Background(), http.DefaultClient, "k", srv.URL, "p.mp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// Si el origen corta o se calla a mitad, se retoma donde iba.
func TestSource_RetomaSiElOrigenCortaOSeCalla(t *testing.T) {
	body := []byte(strings.Repeat("0123456789", 5000))
	for name, mute := range map[string]bool{"corta": false, "se calla": true} {
		t.Run(name, func(t *testing.T) {
			r := flakySource(t, flakyServer(t, body, 2, mute)).Reader()
			defer r.Close() //nolint:errcheck
			got, err := io.ReadAll(r)
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("leídos %d de %d: %v", len(got), len(body), err)
			}
		})
	}
}

// Una fuente muerta acaba en error, no en espera eterna ni en un final
// normal.
func TestSource_MuertaAcabaEnError(t *testing.T) {
	body := []byte(strings.Repeat("0123456789", 5000))
	r := flakySource(t, flakyServer(t, body, 1000, true)).Reader()
	defer r.Close() //nolint:errcheck
	got, err := io.ReadAll(r)
	if err == nil || len(got) != len(body)/2 {
		t.Fatalf("leídos %d, err=%v", len(got), err)
	}
}

// Con debrid el enlace del add-on tarda en redirigir: solo se pasa por él
// al abrir, y otra vez si la dirección directa caduca.
func TestSource_RecuerdaLaDireccionFinal(t *testing.T) {
	var links, valid atomic.Int32
	valid.Store(1)
	var leaked atomic.Bool
	file := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
		if r.URL.Path != fmt.Sprintf("/v%d/p.mp4", valid.Load()) {
			http.Error(w, "caducado", http.StatusForbidden)
			return
		}
		http.ServeContent(w, r, "p.mp4", time.Time{}, strings.NewReader("0123456789"))
	}))
	defer file.Close()
	link := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		links.Add(1)
		http.Redirect(w, r, fmt.Sprintf("%s/v%d/p.mp4", strings.Replace(file.URL, "127.0.0.1", "localhost", 1), valid.Load()), http.StatusFound)
	}))
	defer link.Close()
	src, err := openHTTPSource(context.Background(), http.DefaultClient, "k", link.URL, "p.mp4", map[string]string{"Authorization": "secreto"})
	if err != nil {
		t.Fatal(err)
	}
	read := func() {
		t.Helper()
		r := src.Reader()
		defer r.Close() //nolint:errcheck
		if _, err := r.Seek(5, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(r); err != nil || string(got) != "56789" {
			t.Fatalf("%q %v", got, err)
		}
	}
	before := links.Load()
	read()
	read()
	if n := links.Load() - before; n != 0 {
		t.Errorf("los saltos pasaron %d veces por el enlace", n)
	}
	valid.Store(2)
	read()
	if n := links.Load() - before; n != 1 {
		t.Errorf("caducada: %d veces por el enlace, quería 1", n)
	}
	if leaked.Load() {
		t.Error("las claves del add-on llegaron al otro servidor")
	}
}
