package iptv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// upstreamPipe es un proveedor al que el test va dando los bytes.
func upstreamPipe(hits *atomic.Int32) (fetchFunc, *io.PipeWriter) {
	r, w := io.Pipe()
	return func(ctx context.Context) (*http.Response, string, error) {
		hits.Add(1)
		context.AfterFunc(ctx, func() { _ = r.CloseWithError(ctx.Err()) })
		return &http.Response{Header: http.Header{}, Body: r, ContentLength: -1}, "http://x/seg.ts", nil
	}, w
}

func TestProxyURL_UnaSolaDescargaParaTodos(t *testing.T) {
	unblockLoopback(t)
	const viewers = 50
	var hits atomic.Int32
	body := strings.Repeat("TS", 100_000)
	joined := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-joined // nadie recibe nada hasta que estén todos
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	p := newTestProxy(nil)
	var wg sync.WaitGroup
	for range viewers {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			if err := p.ProxyURL(context.Background(), rec, "c", srv.URL+"/seg.ts"); err != nil || rec.Body.String() != body {
				t.Errorf("trozo de %d bytes (%v), quería %d", rec.Body.Len(), err, len(body))
			}
		})
	}
	close(joined)
	wg.Wait()
	if hits.Load() != 1 {
		t.Errorf("%d conexiones al proveedor, quería 1", hits.Load())
	}
}

func TestProxyStream_ListaCompartida(t *testing.T) {
	unblockLoopback(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:4,\nseg1.ts\n")
	}))
	defer srv.Close()

	p := newTestProxy(nil)
	for range 5 {
		rec := httptest.NewRecorder()
		if err := p.ProxyStream(context.Background(), rec, "c", srv.URL+"/live.m3u8"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rec.Body.String(), "/api/v1/channels/c/proxy?url=") {
			t.Fatalf("lista sin reescribir: %q", rec.Body.String())
		}
	}
	if hits.Load() != 1 {
		t.Errorf("%d descargas de la lista, quería 1", hits.Load())
	}
}

// Quien llega con la descarga a medias recibe el trozo entero, y que se vaya
// el que la empezó no la corta.
func TestFanout_LlegarTardeEIrseAntes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits atomic.Int32
		fetch, up := upstreamPipe(&hits)
		f := newFanout(1 << 20)
		starter, _ := f.join(t.Context(), "k", fetch)
		_, _ = io.WriteString(up, "uno ")
		late, first := f.join(t.Context(), "k", fetch)
		f.leave(starter)
		_, _ = io.WriteString(up, "dos")
		_ = up.Close()

		body, err := late.all(t.Context())
		if err != nil || string(body) != "uno dos" || first || hits.Load() != 1 {
			t.Errorf("recibido %q (%v), first %v, conexiones %d", body, err, first, hits.Load())
		}
		f.leave(late)

		synctest.Wait()
		time.Sleep(segmentShareTTL + time.Second)
		if f.bytes != 0 || len(f.fetches) != 0 {
			t.Errorf("quedan %d bytes y %d trozos sin soltar", f.bytes, len(f.fetches))
		}
	})
}

func TestFanout_SinNadieSeCorta(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits atomic.Int32
		fetch, up := upstreamPipe(&hits)
		f := newFanout(1 << 20)
		s, _ := f.join(t.Context(), "k", fetch)
		_, _ = io.WriteString(up, "uno")
		f.leave(s)
		synctest.Wait()
		if _, err := io.WriteString(up, "dos"); err == nil {
			t.Error("la descarga sigue sin que nadie la quiera")
		}
		if f.bytes != 0 || len(f.fetches) != 0 {
			t.Errorf("quedan %d bytes y %d trozos", f.bytes, len(f.fetches))
		}
	})
}

// Un proveedor que se calla a mitad de trozo dejaba esperando al reproductor
// más de 90 s.
func TestFanout_ProveedorColgadoSeSuelta(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits atomic.Int32
		fetch, up := upstreamPipe(&hits)
		f := newFanout(1 << 20)
		s, _ := f.join(t.Context(), "k", fetch)
		defer f.leave(s)
		_, _ = io.WriteString(up, "medio trozo")
		began := time.Now()
		_, err := s.all(t.Context())
		if took := time.Since(began); !errors.Is(err, errUpstreamStalled) || took > 30*time.Second {
			t.Errorf("a los %s: %v", took, err)
		}
	})
}

func TestFanout_TopeDeMemoria(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFanout(10)
		full := func(context.Context) (*http.Response, string, error) {
			return &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader("0123456789"))}, "", nil
		}
		busy, _ := f.join(t.Context(), "a", full)
		synctest.Wait()
		if s, _ := f.join(t.Context(), "b", full); s != nil {
			t.Error("comparte por encima del tope")
		}
		f.leave(busy)
		// Lo que ya nadie lee deja su sitio.
		if s, _ := f.join(t.Context(), "b", full); s == nil {
			t.Error("no recupera la memoria de lo terminado")
		}
	})
}

// Sin memoria para compartir, cada uno descarga lo suyo.
func TestProxyURL_SinMemoriaCadaUnoLoSuyo(t *testing.T) {
	unblockLoopback(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			_, _ = io.WriteString(w, "#EXTM3U\nseg.ts\n")
			return
		}
		_, _ = io.WriteString(w, "TSTS")
	}))
	defer srv.Close()
	p := newTestProxy(nil)
	p.shared = newFanout(0)

	rec := httptest.NewRecorder()
	if err := p.ProxyURL(context.Background(), rec, "c", srv.URL+"/seg.ts"); err != nil || rec.Body.String() != "TSTS" {
		t.Errorf("trozo %q (%v)", rec.Body.String(), err)
	}
	rec = httptest.NewRecorder()
	if err := p.ProxyStream(context.Background(), rec, "c", srv.URL+"/live.m3u8"); err != nil || !strings.Contains(rec.Body.String(), "/proxy?url=") {
		t.Errorf("lista %q (%v)", rec.Body.String(), err)
	}
}

// deadlineRecorder apunta los plazos de escritura que se le ponen.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.deadlines = append(d.deadlines, t)
	return nil
}

// Con el plazo fijo de 30 s del servidor, un trozo de 20 MB llegaba cortado a
// quien tiene una conexión lenta.
func TestClientWriter_RenuevaElPlazo(t *testing.T) {
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	if _, err := newClientWriter(rec).Write(make([]byte, 3*shareWriteChunk)); err != nil {
		t.Fatal(err)
	}
	if len(rec.deadlines) != 3 || rec.Body.Len() != 3*shareWriteChunk {
		t.Errorf("%d plazos para %d bytes, quería 3", len(rec.deadlines), rec.Body.Len())
	}
}

// Con el DNS caído, quien pide la lista de un canal ya en marcha la recibe.
func TestTransmuxManager_SinDNSNoSeCorta(t *testing.T) {
	m, _ := newTestManagerWithOpts(t, "ok", 0, TransmuxManagerConfig{})
	t.Cleanup(m.Shutdown)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const upstream = "http://proveedor.invalid/1.ts" // .invalid no resuelve nunca
	if _, err := m.GetOrStart(ctx, "c", upstream); err != nil {
		t.Fatal(err)
	}
	m.cfg.AllowPrivateUpstreams = false // desde aquí se consulta el DNS
	if _, err := m.GetOrStart(ctx, "c", upstream); err != nil {
		t.Errorf("canal en marcha: %v", err)
	}
	if _, err := m.GetOrStart(ctx, "otro", upstream); err == nil {
		t.Error("un canal nuevo arranca sin comprobar la dirección")
	}
}

func BenchmarkProxyURL_Compartido(b *testing.B) {
	seg := strings.Repeat("x", 2<<20)
	f := newFanout(shareMaxBytes)
	fetch := func(context.Context) (*http.Response, string, error) {
		return &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader(seg)), ContentLength: int64(len(seg))}, "", nil
	}
	b.SetBytes(int64(len(seg)))
	for i := 0; b.Loop(); i++ {
		s, _ := f.join(b.Context(), fmt.Sprint(i/100), fetch)
		_ = s.writeTo(b.Context(), nopResponse{})
		f.leave(s)
	}
}

type nopResponse struct{}

func (nopResponse) Header() http.Header         { return http.Header{} }
func (nopResponse) Write(b []byte) (int, error) { return len(b), nil }
func (nopResponse) WriteHeader(int)             {}
