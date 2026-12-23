package online

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	"hubplay/internal/torrentstream"
)

var hlsURL = regexp.MustCompile(`/addons/hls/([^/]+)/index.m3u8`)

// device: un aparato con su sesión; pide y suelta fuentes como la web.
type device struct {
	t      *testing.T
	h      http.Handler
	claims *auth.Claims
}

func newDevices(t *testing.T, p *Player) (salon, movil device) {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/addons/play/{key}", p.Play)
	r.Delete("/addons/hls/{key}", p.StopHLS)
	// La misma cuenta: lo que los distingue es la sesión (sid).
	return device{t, r, &auth.Claims{UserID: "u1", SessionID: "salon"}},
		device{t, r, &auth.Claims{UserID: "u1", SessionID: "movil"}}
}

func (d device) do(method, url string) *httptest.ResponseRecorder {
	d.t.Helper()
	req := httptest.NewRequest(method, url, nil)
	rec := httptest.NewRecorder()
	d.h.ServeHTTP(rec, req.WithContext(auth.WithClaims(req.Context(), d.claims)))
	return rec
}

func (d device) play(url string) string {
	d.t.Helper()
	rec := d.do(http.MethodGet, url)
	m := hlsURL.FindStringSubmatch(rec.Body.String())
	if rec.Code != http.StatusOK || m == nil {
		d.t.Fatalf("%s: %d %s", url, rec.Code, rec.Body)
	}
	return m[1]
}

func (d device) close(session string) { d.do(http.MethodDelete, "/addons/hls/"+session) }

func hlsPlayer(stopped *[]string, audio ...torrentstream.AudioTrack) *Player {
	return NewPlayer(fakeStreamer{}, fakeVOD{
		res:     torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true, Audio: audio},
		stopped: stopped,
	}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// Dos aparatos con la misma película comparten la conversión: cerrar uno
// cortaba al otro.
func TestDosAparatos_CerrarUnoNoCortaAlOtro(t *testing.T) {
	var stopped []string
	salon, movil := newDevices(t, hlsPlayer(&stopped))
	session := salon.play("/addons/play/k1")
	if other := movil.play("/addons/play/k1"); other != session {
		t.Fatalf("no comparten: %s y %s", session, other)
	}
	salon.close(session)
	if len(stopped) != 0 {
		t.Fatalf("cortó al móvil: %v", stopped)
	}
	movil.close(session)
	if !slices.Equal(stopped, []string{session}) {
		t.Fatalf("sin nadie viéndola se para: %v", stopped)
	}
}

// Un salto en un aparato abre su conversión; la del otro sigue.
func TestDosAparatos_SaltarEnUnoNoCortaAlOtro(t *testing.T) {
	var stopped []string
	salon, movil := newDevices(t, hlsPlayer(&stopped))
	first := salon.play("/addons/play/k1")
	movil.play("/addons/play/k1")
	jump := movil.play("/addons/play/k1?start=3600")
	if len(stopped) != 0 {
		t.Fatalf("cortó al salón: %v", stopped)
	}
	salon.play("/addons/play/k1?start=60")
	if !slices.Equal(stopped, []string{first}) {
		t.Fatalf("la que ya no ve nadie se para, la del móvil (%s) no: %v", jump, stopped)
	}
}

// Quien la abría segundo con otro idioma oía el del primero: la conversión
// se compartía sin mirar el idioma.
func TestDosAparatos_CadaUnoEnSuIdioma(t *testing.T) {
	var stopped []string
	salon, movil := newDevices(t, hlsPlayer(&stopped,
		torrentstream.AudioTrack{Index: 0, Language: "eng"}, torrentstream.AudioTrack{Index: 1, Language: "spa"}))
	es := salon.play("/addons/play/k1?lang=es")
	if en := movil.play("/addons/play/k1?lang=en"); en == es {
		t.Fatalf("comparten la conversión (%s) con distinto idioma", en)
	}
	if again := movil.play("/addons/play/k1?lang=es-ES"); again != es {
		t.Errorf("es y es-ES son el mismo idioma: %s y %s", es, again)
	}
}

// El torrent tampoco se suelta mientras lo vea alguien.
func TestDosAparatos_ElTorrentSigueMientrasLoVeaAlguien(t *testing.T) {
	var got addons.TorrentRef
	closed := make(chan string, 4)
	st := fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": {Magnet: "magnet:?xt=urn:btih:x"}}}
	p := NewPlayer(st, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true}}, fakeUsers{},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.grace = 20 * time.Millisecond
	p.SetTorrents(chanTorrents{fakeTorrents{got: &got}, closed})
	salon, movil := newDevices(t, p)
	session := salon.play("/addons/play/k1")
	movil.play("/addons/play/k1")
	salon.close(session)
	select {
	case <-closed:
		t.Fatal("soltó el torrent que ve el móvil")
	case <-time.After(150 * time.Millisecond):
	}
	movil.close(session)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("no soltó el torrent al cerrar los dos")
	}
}

// Al que la abre sin querer otros idiomas se le dice que no los tiene; quien
// la está viendo en otro idioma a sabiendas sigue.
func TestDosAparatos_OtroIdiomaNoCortaAQuienLaVe(t *testing.T) {
	var stopped []string
	p := hlsPlayer(&stopped, torrentstream.AudioTrack{Index: 0, Language: "eng"})
	p.st = fakeStreamer{langs: []string{"spa"}}
	salon, movil := newDevices(t, p)
	salon.play("/addons/play/k1?any_lang=1")
	if rec := movil.do(http.MethodGet, "/addons/play/k1"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(stopped) != 0 {
		t.Fatalf("cortó al salón: %v", stopped)
	}
}
