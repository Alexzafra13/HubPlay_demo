package online

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	"hubplay/internal/torrentstream"
)

type fakeStreamer struct {
	err      error
	cands    []addons.Candidate
	torrents map[string]addons.TorrentRef
	limited  []addons.Limited
	langs    []string
	wrong    *[]string
	report   func(anyLang bool) addons.StreamsResult
	gotID    *string
	dead     *[]string
}

func (f fakeStreamer) MarkDead(key string, _ error) {
	if f.dead != nil {
		*f.dead = append(*f.dead, key)
	}
}

func (f fakeStreamer) StreamsReport(_ context.Context, _, id string, anyLang bool) (addons.StreamsResult, error) {
	if f.gotID != nil {
		*f.gotID = id
	}
	if f.report != nil {
		return f.report(anyLang), nil
	}
	c := f.cands
	if c == nil {
		c = []addons.Candidate{{Key: "k1", Addon: "A", Label: "1080p"}}
	}
	return addons.StreamsResult{Candidates: c, Found: len(c), Dropped: map[string]int{}, Failed: []addons.FailedAddon{}}, nil
}
func (f fakeStreamer) Source(context.Context, string) (*addons.HTTPSource, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &addons.HTTPSource{}, nil
}
func (f fakeStreamer) Limited() []addons.Limited    { return f.limited }
func (f fakeStreamer) LanguagesFor(string) []string { return f.langs }
func (f fakeStreamer) WrongLanguage(key string) {
	if f.wrong != nil {
		*f.wrong = append(*f.wrong, key)
	}
}
func (f fakeStreamer) Torrent(key string) (addons.TorrentRef, bool) {
	ref, ok := f.torrents[key]
	return ref, ok
}
func (f fakeStreamer) HLS(_ context.Context, key, ref, rng string) (*addons.HLSResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	h := http.Header{}
	h.Set("Content-Type", "video/mp2t")
	h.Set("Content-Range", "bytes 0-3/10")
	return &addons.HLSResponse{Status: http.StatusPartialContent, Header: h,
		Body: io.NopCloser(strings.NewReader(key + "|" + ref + "|" + rng))}, nil
}

type fakeVOD struct {
	res     torrentstream.PlayResult
	stopped *[]string
	auto    bool
}

func (f fakeVOD) Prepare(_ context.Context, sess torrentstream.Playable) (torrentstream.PlayResult, error) {
	res := f.res
	res.InfoHash = sess.InfoHash()
	if c, ok := sess.(torrentstream.AudioChooser); ok && len(res.Audio) > 0 {
		res.AudioIndex = c.ChooseAudio(res.Audio)
	}
	if st, ok := sess.(torrentstream.Starter); ok && st.StartAt() > 0 {
		res.Start = st.StartAt() - 2.5 // el keyframe anterior
	}
	if fr, ok := sess.(torrentstream.ReencodeForcer); ok && fr.ForceReencode() && res.Forceable {
		res.HLS, res.Forceable = true, false // pedida a mano: se convierte
	}
	return res, nil
}
func (f fakeVOD) Stop(ih string) {
	if f.stopped != nil {
		*f.stopped = append(*f.stopped, ih)
	}
}
func (f fakeVOD) ReencodeAuto() bool                        { return f.auto }
func (f fakeVOD) PlaylistPath(string) (string, bool)        { return "", false }
func (f fakeVOD) SegmentPath(string, string) (string, bool) { return "", false }

func play(t *testing.T, p *Player) *httptest.ResponseRecorder {
	t.Helper()
	return playURL(t, p, "/addons/play/k1")
}

func playURL(t *testing.T, p *Player, url string) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/addons/play/{key}", p.Play)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestPlay_DecideComoSeReproduceYFallaParaPasarALaSiguiente(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		name string
		p    *Player
		code int
		want string
	}{
		{"directo", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayDirect}}, fakeUsers{}, log),
			200, `"url":"/api/v1/addons/stream/k1"`},
		{"remux a hls", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true}}, fakeUsers{}, log),
			200, `"url":"/api/v1/addons/hls/k1/index.m3u8"`},
		{"recodificar apagado", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayReencode}}, fakeUsers{}, log),
			422, "TRANSCODE_DISABLED"},
		{"sin gpu: se puede pedir", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayReencode, Forceable: true}}, fakeUsers{}, log),
			422, "NEEDS_TRANSCODE"},
		{"fuente caída", NewPlayer(fakeStreamer{err: errors.New("status 403")}, nil, fakeUsers{}, log),
			502, "SOURCE_FAILED"},
		{"clave desconocida", NewPlayer(fakeStreamer{err: addons.ErrNoStream}, nil, fakeUsers{}, log),
			404, "NO_STREAM"},
		{"sin ffmpeg va directo", NewPlayer(fakeStreamer{}, nil, fakeUsers{}, log),
			200, `"mode":"direct"`},
		{"lista .m3u8 del add-on", NewPlayer(fakeStreamer{err: addons.ErrHLS}, fakeVOD{}, fakeUsers{}, log),
			200, `{"data":{"mode":"hls","url":"/api/v1/addons/m3u8/k1/index.m3u8"}}`},
		{"perfil infantil", NewPlayer(fakeStreamer{}, nil, fakeUsers{cap: "PG"}, log),
			403, "FORBIDDEN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := play(t, c.p)
			if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
				t.Fatalf("%d %s, quería %d con %s", rec.Code, rec.Body, c.code, c.want)
			}
		})
	}
}

func TestHLSProxy_PasaElRangoYLaRespuestaDelOrigen(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		name string
		st   fakeStreamer
		code int
		want string
	}{
		{"segmento", fakeStreamer{}, 206, "k1|abc.def|bytes=0-3"},
		{"referencia falsa", fakeStreamer{err: addons.ErrNoStream}, 404, "NO_STREAM"},
		{"origen caído", fakeStreamer{err: errors.New("status 403")}, 502, "SOURCE_FAILED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := chi.NewRouter()
			r.Get("/addons/m3u8/{key}/{ref}", NewPlayer(c.st, nil, fakeUsers{}, log).HLSProxy)
			req := httptest.NewRequest(http.MethodGet, "/addons/m3u8/k1/abc.def", nil)
			req.Header.Set("Range", "bytes=0-3")
			req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if c.code == 206 && rec.Header().Get("Content-Range") != "bytes 0-3/10" {
				t.Errorf("cabeceras: %v", rec.Header())
			}
		})
	}
}

func TestPlay_ElAudioPorIdiomaOPedido(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tracks := []torrentstream.AudioTrack{
		{Index: 0, Language: "hin", Codec: "ac3"},
		{Index: 1, Language: "jpn", Codec: "aac", Default: true},
		{Index: 2, Language: "spa-419", Codec: "aac"},
		{Index: 3, Language: "en", Codec: "aac"},
	}
	p := NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true, Audio: tracks}}, fakeUsers{}, log)
	for _, c := range []struct{ query, want string }{
		{"?lang=es", `"url":"/api/v1/addons/hls/k1d`}, // cada idioma, su conversión
		{"?lang=es", `"audio_index":2`},
		{"?lang=fr", `"audio_index":3`}, // sin francés: inglés antes que la predeterminada
		{"?audio=0&lang=es", `"url":"/api/v1/addons/hls/k1a0/index.m3u8"`},
	} {
		r := chi.NewRouter()
		r.Get("/addons/play/{key}", p.Play)
		req := httptest.NewRequest(http.MethodGet, "/addons/play/k1"+c.query, nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %s, quería %s", c.query, rec.Body, c.want)
		}
	}
}

func TestPlay_SaltoAUnPuntoSinConvertir(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true, Duration: 8553}}, fakeUsers{}, log)
	for _, c := range []struct{ query, want string }{
		{"", `"url":"/api/v1/addons/hls/k1/index.m3u8","duration":8553}`},
		{"?start=3600.7", `"url":"/api/v1/addons/hls/k1b3600/index.m3u8","duration":8553,"start":3597.5}`},
		{"?start=3600&audio=1", `"url":"/api/v1/addons/hls/k1a1b3600/index.m3u8"`},
	} {
		r := chi.NewRouter()
		r.Get("/addons/play/{key}", p.Play)
		req := httptest.NewRequest(http.MethodGet, "/addons/play/k1"+c.query, nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%q: %s, quería %s", c.query, rec.Body, c.want)
		}
	}
}

// Cada salto o cambio de audio es otra conversión: la anterior de esa
// fuente se para en vez de seguir bajando y convirtiendo 5 minutos.
func TestPlay_UnSaltoParaLaConversionAnterior(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var stopped []string
	p := NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true}, stopped: &stopped}, fakeUsers{}, log)
	get := func(query string) {
		r := chi.NewRouter()
		r.Get("/addons/play/{key}", p.Play)
		req := httptest.NewRequest(http.MethodGet, "/addons/play/k1"+query, nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
	get("")
	get("") // la misma sesión: no se para
	if len(stopped) != 0 {
		t.Fatalf("misma sesión parada: %v", stopped)
	}
	get("?start=3600")
	get("?start=3600&audio=1")
	if strings.Join(stopped, ",") != "k1,k1b3600" {
		t.Fatalf("paradas: %v", stopped)
	}
}

func TestPlay_ConvertirIgualmenteSinGPU(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayReencode, Forceable: true}}, fakeUsers{}, log)
	r := chi.NewRouter()
	r.Get("/addons/play/{key}", p.Play)
	req := httptest.NewRequest(http.MethodGet, "/addons/play/k1?reencode=1", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"mode":"hls"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// Sin GPU, lo que casi seguro hay que recodificar va al final; con GPU
// se respeta el orden de los add-ons. La grabada en cine, la última.
func TestStreams_SinGPULoPesadoAlFinal(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cands := []addons.Candidate{
		{Key: "a", Label: "4K HDR · HEVC"}, {Key: "b", Label: "1080p x265"},
		{Key: "c", Label: "1080p WEB-DL"}, {Key: "d", Label: "2160p"}, {Key: "e", Label: "720p"},
		{Key: "f", Label: "1080p HDCAM", Quality: &addons.Quality{Source: "CAM"}},
	}
	order := func(auto bool) string {
		p := NewPlayer(fakeStreamer{cands: append([]addons.Candidate(nil), cands...)}, fakeVOD{auto: auto}, fakeUsers{}, log)
		r := chi.NewRouter()
		r.Get("/addons/streams/{type}/{id}", p.Streams)
		req := httptest.NewRequest(http.MethodGet, "/addons/streams/movie/tt1", nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var body struct {
			Data struct{ Candidates []addons.Candidate } `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		keys := ""
		for _, c := range body.Data.Candidates {
			keys += c.Key
		}
		return keys
	}
	if got := order(false); got != "ceabdf" {
		t.Errorf("sin GPU: %s", got)
	}
	if got := order(true); got != "abcdef" {
		t.Errorf("con GPU: %s", got)
	}
}

// Cerrar el reproductor para la conversión ya, sin esperar los 5 min de
// inactividad (seguía bajando y escribiendo ~200 MB de más).
func TestStopHLS_ParaLaConversion(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var stopped []string
	p := NewPlayer(fakeStreamer{}, fakeVOD{stopped: &stopped}, fakeUsers{}, log)
	r := chi.NewRouter()
	r.Delete("/addons/hls/{key}", p.StopHLS)
	req := httptest.NewRequest(http.MethodDelete, "/addons/hls/k1b3600", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || strings.Join(stopped, ",") != "k1b3600" {
		t.Fatalf("%d, paradas %v", rec.Code, stopped)
	}
}

// Directo también dice las pistas, para poder elegir otra en la web.
func TestPlay_DirectoDiceLasPistas(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tracks := []torrentstream.AudioTrack{{Index: 0, Language: "eng", Codec: "aac"}, {Index: 1, Language: "spa", Codec: "aac"}}
	p := NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayDirect, Audio: tracks}}, fakeUsers{}, log)
	rec := play(t, p)
	if !strings.Contains(rec.Body.String(), `"mode":"direct"`) || !strings.Contains(rec.Body.String(), `"language":"spa"`) {
		t.Fatalf("%s", rec.Body)
	}
}

// Una fuente sin rangos se reempaqueta y la web lo sabe (no puede saltar
// más allá de lo convertido).
func TestPlay_FuenteDeCorridoLoDice(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true, Sequential: true}}, fakeUsers{}, log)
	if rec := play(t, p); !strings.Contains(rec.Body.String(), `"sequential":true`) {
		t.Fatalf("%s", rec.Body)
	}
}

// fakeTorrents: el motor, con una "sesión" en memoria.
type fakeTorrents struct {
	got    *addons.TorrentRef
	err    error
	closed *[]string
}

func (f fakeTorrents) Close(ih string) {
	if f.closed != nil {
		*f.closed = append(*f.closed, ih)
	}
}

type memPlayable struct{ touched *int }

func (memPlayable) InfoHash() string { return "d8d05ebec7303f05a7243986e8c7d0e201b0ac0d" }
func (memPlayable) FileName() string { return "Peli.mp4" }
func (memPlayable) Length() int64    { return 4 }
func (memPlayable) Reader() io.ReadSeekCloser {
	return struct {
		io.ReadSeeker
		io.Closer
	}{strings.NewReader("peli"), io.NopCloser(nil)}
}
func (m memPlayable) Touch() { *m.touched++ }

func (f fakeTorrents) Open(_ context.Context, ref addons.TorrentRef) (torrentstream.Playable, error) {
	*f.got = ref
	if f.err != nil {
		return nil, f.err
	}
	n := 0
	return memPlayable{touched: &n}, nil
}

// Una fuente torrent (Torrentio sin debrid) se abre con el motor, con su
// fichero, y pasa por el mismo directo/remux que un enlace; si el motor
// falla (sin espacio, sin pares) la web pasa a la siguiente.
func TestPlay_Torrent(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ref := addons.TorrentRef{Magnet: "magnet:?xt=urn:btih:x", FileIdx: 2, FileName: "Peli.mp4"}
	st := fakeStreamer{err: errors.New("Source no se usa con torrents"), torrents: map[string]addons.TorrentRef{"k1": ref}}

	var got addons.TorrentRef
	p := NewPlayer(st, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true}}, fakeUsers{}, log)
	p.SetTorrents(fakeTorrents{got: &got})
	rec := play(t, p)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"url":"/api/v1/addons/hls/k1/index.m3u8"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got != ref {
		t.Errorf("el motor no recibió el fichero: %+v", got)
	}

	p = NewPlayer(st, fakeVOD{}, fakeUsers{}, log)
	p.SetTorrents(fakeTorrents{got: &got, err: torrentstream.ErrNoSpace})
	if rec := play(t, p); rec.Code != 502 || !strings.Contains(rec.Body.String(), "SOURCE_FAILED") {
		t.Fatalf("sin espacio: %d %s", rec.Code, rec.Body)
	}

	// Sin motor no se ofrece; una clave vieja es desconocida.
	if rec := play(t, NewPlayer(st, fakeVOD{}, fakeUsers{}, log)); rec.Code != 404 {
		t.Fatalf("sin motor: %d %s", rec.Code, rec.Body)
	}
}

// Con un add-on limitando, la lista dice cuál y cuándo reintentar: vacía
// no quiere decir que no haya fuentes.
func TestStreams_DiceQuienLimita(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := NewPlayer(fakeStreamer{cands: []addons.Candidate{}, limited: []addons.Limited{{Addon: "Torrentio", RetryIn: 30}}},
		nil, fakeUsers{}, log)
	r := chi.NewRouter()
	r.Get("/addons/streams/{type}/{id}", p.Streams)
	req := httptest.NewRequest(http.MethodGet, "/addons/streams/movie/tt1", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"limited":[{"addon":"Torrentio","retry_in":30}]`) {
		t.Fatalf("%s", rec.Body)
	}
}

// Con "solo castellano" en el servidor, una fuente que dice "Español" y
// trae solo inglés falla (la web pasa a la siguiente) y no vuelve a salir.
func TestPlay_IdiomaComprobadoEnLasPistas(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := []torrentstream.AudioTrack{{Index: 0, Language: "eng"}}
	cases := []struct {
		name   string
		langs  []string
		audio  []torrentstream.AudioTrack
		code   int
		wrong  bool
		stopHL bool
	}{
		{"solo inglés con castellano pedido", []string{"spa"}, eng, 422, true, true},
		{"tiene castellano", []string{"spa"}, []torrentstream.AudioTrack{{Index: 0, Language: "eng"}, {Index: 1, Language: "es"}}, 200, false, false},
		{"pistas sin etiqueta: vale", []string{"spa"}, []torrentstream.AudioTrack{{Index: 0}}, 200, false, false},
		{"sin idiomas elegidos", nil, eng, 200, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var wrong, stopped []string
			st := fakeStreamer{langs: c.langs, wrong: &wrong}
			p := NewPlayer(st, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true, Audio: c.audio}, stopped: &stopped}, fakeUsers{}, log)
			rec := play(t, p)
			if rec.Code != c.code {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if c.wrong && (len(wrong) != 1 || !strings.Contains(rec.Body.String(), "WRONG_LANGUAGE") || !strings.Contains(rec.Body.String(), "eng")) {
				t.Fatalf("no se apuntó: %v %s", wrong, rec.Body)
			}
			if c.stopHL != (len(stopped) == 1) {
				t.Errorf("conversión parada: %v", stopped)
			}
		})
	}
}

// "Ver en otros idiomas": con any_lang no se miran las pistas, y
// /addons/streams lo pasa al servicio y dice por qué quitó las demás.
func TestStreams_OtrosIdiomas(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var wrong []string
	st := fakeStreamer{langs: []string{"spa"}, wrong: &wrong, report: func(anyLang bool) addons.StreamsResult {
		if anyLang {
			return addons.StreamsResult{Candidates: []addons.Candidate{{Key: "k1"}}, Found: 1, Dropped: map[string]int{}, Failed: []addons.FailedAddon{}}
		}
		return addons.StreamsResult{Candidates: []addons.Candidate{}, Found: 1, Dropped: map[string]int{addons.DropLanguage: 1}, Failed: []addons.FailedAddon{}}
	}}
	p := NewPlayer(st, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, Audio: []torrentstream.AudioTrack{{Index: 0, Language: "eng"}}}}, fakeUsers{}, log)
	r := chi.NewRouter()
	r.Get("/addons/streams/{type}/{id}", p.Streams)
	get := func(url string) string {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if b := get("/addons/streams/series/tt1:1:2"); !strings.Contains(b, `"found":1`) || !strings.Contains(b, `"dropped":{"language":1}`) {
		t.Fatalf("sin motivo: %s", b)
	}
	if b := get("/addons/streams/series/tt1:1:2?any_lang=1"); !strings.Contains(b, `"key":"k1"`) {
		t.Fatalf("any_lang no llegó: %s", b)
	}
	if rec := playURL(t, p, "/addons/play/k1?any_lang=1"); rec.Code != 200 || len(wrong) != 0 {
		t.Fatalf("any_lang miró las pistas: %d %v %s", rec.Code, wrong, rec.Body)
	}
}

// Castellano y latino son dos idiomas: con las dos pistas suena la
// pedida; una pista "es-419" o titulada "Latino" es latina.
func TestTrackLang_CastellanoYLatino(t *testing.T) {
	cases := map[string]torrentstream.AudioTrack{
		"spa": {Language: "spa"},
		"lat": {Language: "es-419"},
	}
	for want, tr := range cases {
		if got := trackLang(tr); got != want {
			t.Errorf("%+v: %s want %s", tr, got, want)
		}
	}
	for _, tr := range []torrentstream.AudioTrack{{Language: "spa", Title: "Latino"}, {Language: "spa-MX"}} {
		if trackLang(tr) != "lat" {
			t.Errorf("%+v debería ser latino", tr)
		}
	}
	if trackLang(torrentstream.AudioTrack{Language: "es-ES", Title: "Castellano"}) != "spa" {
		t.Error("es-ES es castellano")
	}
	dual := []torrentstream.AudioTrack{{Index: 0, Language: "spa", Title: "Latino"}, {Index: 1, Language: "spa", Title: "Castellano"}, {Index: 2, Language: "eng"}}
	if got := (audioChoice{want: -1, lang: "es"}).ChooseAudio(dual); got != 1 {
		t.Errorf("castellano pedido: pista %d", got)
	}
	if got := (audioChoice{want: -1, lang: "lat"}).ChooseAudio(dual); got != 0 {
		t.Errorf("latino pedido: pista %d", got)
	}
	// Solo latino e inglés: con castellano pedido, mejor latino que inglés.
	if got := (audioChoice{want: -1, lang: "spa"}).ChooseAudio(dual[:1:1]); got != 0 {
		t.Errorf("sin castellano: pista %d", got)
	}
	// Solo castellano en el servidor: un fichero solo latino no vale.
	if hasLanguage(dual[:1], []string{"spa"}) || !hasLanguage(dual[:1], []string{"lat"}) {
		t.Error("filtro por pistas")
	}
}

// La web codifica el id (encodeURIComponent) y chi da la ruta tal cual:
// el episodio llegaba al add-on como "tt1%253A1%253A2" y no tenía fuentes.
func TestStreams_IdDeEpisodioCodificado(t *testing.T) {
	var got string
	p := NewPlayer(fakeStreamer{gotID: &got}, nil, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := chi.NewRouter()
	r.Get("/addons/streams/{type}/{id}", p.Streams)
	req := httptest.NewRequest(http.MethodGet, "/addons/streams/series/tt36475261%3A1%3A2", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	r.ServeHTTP(httptest.NewRecorder(), req)
	if got != "tt36475261:1:2" {
		t.Fatalf("id: %q", got)
	}
}

// stallVOD lee el principio y se queda esperando más, como ffprobe con un
// torrent que dejó de llegar.
type stallVOD struct{ fakeVOD }

func (stallVOD) Prepare(ctx context.Context, sess torrentstream.Playable) (torrentstream.PlayResult, error) {
	r := sess.Reader()
	_, _ = r.Read(make([]byte, 2))
	<-ctx.Done()
	return torrentstream.PlayResult{}, ctx.Err()
}

// Un torrent con el primer trozo y luego nada esperaba los 50 s enteros:
// sin datos un rato, se corta y la web oye "sin pares".
func TestPlay_TorrentQueDejaDeLlegar(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ref := addons.TorrentRef{Magnet: "magnet:?xt=urn:btih:x"}
	var dead []string
	st := fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": ref}, dead: &dead}
	var got addons.TorrentRef
	p := NewPlayer(st, stallVOD{}, fakeUsers{}, log)
	p.SetTorrents(fakeTorrents{got: &got})
	p.stall = 100 * time.Millisecond
	start := time.Now()
	rec := play(t, p)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "sin pares") || time.Since(start) > 5*time.Second {
		t.Fatalf("%d %s en %v", rec.Code, rec.Body, time.Since(start))
	}
	// La web la reintentaba: el servidor ya no la ofrece.
	if len(dead) != 1 || dead[0] != "k1" {
		t.Errorf("no se apuntó como muerta: %v", dead)
	}
	// Sin pares desde el principio (motor), igual.
	dead = nil
	p = NewPlayer(st, stallVOD{}, fakeUsers{}, log)
	p.SetTorrents(fakeTorrents{got: &got, err: torrentstream.ErrNoPeers})
	if rec := play(t, p); rec.Code != 502 || len(dead) != 1 {
		t.Errorf("motor sin pares: %d %v", rec.Code, dead)
	}
}

// Una fuente torrent que se descarta (otro idioma, fallo) cierra su sesión
// ya: antes ocupaba el cupo 5 min y la siguiente película fallaba con todas
// sus fuentes. La que se usa sigue abierta.
func TestPlay_TorrentDescartadoCierraSuSesion(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := fakeStreamer{langs: []string{"spa"}, torrents: map[string]addons.TorrentRef{"k1": {Magnet: "magnet:?xt=urn:btih:x"}}}
	eng := []torrentstream.AudioTrack{{Index: 0, Language: "eng"}}
	spa := []torrentstream.AudioTrack{{Index: 0, Language: "spa"}}
	for _, c := range []struct {
		name   string
		audio  []torrentstream.AudioTrack
		code   int
		closed bool
	}{
		{"otro idioma", eng, 422, true},
		{"vale", spa, 200, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got addons.TorrentRef
			var closed []string
			p := NewPlayer(st, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true, Audio: c.audio}}, fakeUsers{}, log)
			p.SetTorrents(fakeTorrents{got: &got, closed: &closed})
			rec := play(t, p)
			if rec.Code != c.code || (len(closed) == 1) != c.closed {
				t.Fatalf("%d %s cerradas=%v", rec.Code, rec.Body, closed)
			}
			if c.closed && closed[0] != "d8d05ebec7303f05a7243986e8c7d0e201b0ac0d" {
				t.Errorf("cerró otra: %v", closed)
			}
		})
	}
}

// Con el cupo de torrents lleno no es culpa de la fuente: un código propio
// para que la web deje de probar las demás (fallaban 12 seguidas).
func TestPlay_CupoDeTorrentsLleno(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": {Magnet: "magnet:?xt=urn:btih:x"}}}
	var got addons.TorrentRef
	p := NewPlayer(st, fakeVOD{}, fakeUsers{}, log)
	p.SetTorrents(fakeTorrents{got: &got, err: torrentstream.ErrTooManySessions})
	if rec := play(t, p); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "TORRENTS_BUSY") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// Cerrar el reproductor (o cambiar de fuente) cierra también el torrent.
func TestStopHLS_CierraElTorrent(t *testing.T) {
	const ih = "d8d05ebec7303f05a7243986e8c7d0e201b0ac0d"
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ref := addons.TorrentRef{Magnet: "magnet:?xt=urn:btih:x"}
	st := fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": ref}}
	for name, res := range map[string]torrentstream.PlayResult{
		"convertido": {Mode: torrentstream.PlayRemux, HLS: true},
		"directo":    {Mode: torrentstream.PlayDirect},
	} {
		t.Run(name, func(t *testing.T) {
			var got addons.TorrentRef
			closed := make(chan string, 4)
			p := NewPlayer(st, sourceKeyVOD{fakeVOD{res: res}}, fakeUsers{}, log)
			p.grace = 50 * time.Millisecond
			p.SetTorrents(chanTorrents{fakeTorrents{got: &got}, closed})
			r := chi.NewRouter()
			r.Delete("/addons/hls/{key}", p.StopHLS)
			stop := func() {
				req := httptest.NewRequest(http.MethodDelete, "/addons/hls/k1", nil)
				r.ServeHTTP(httptest.NewRecorder(), req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"})))
			}
			play(t, p)
			// Un salto: para y vuelve a pedir el mismo torrent; no se cierra.
			stop()
			play(t, p)
			select {
			case <-closed:
				t.Fatal("lo cerró al saltar")
			case <-time.After(150 * time.Millisecond):
			}
			stop()
			select {
			case c := <-closed:
				if c != ih {
					t.Errorf("cerró %q", c)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no soltó el torrent")
			}
		})
	}
}

// Comprobar una descarga no corta a quien está viendo ese torrent.
func TestInspector_NoCierraLoQueSeVe(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ref := addons.TorrentRef{Magnet: "magnet:?xt=urn:btih:x"}
	var got addons.TorrentRef
	var closed []string
	p := NewPlayer(fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": ref}}, sourceKeyVOD{}, fakeUsers{}, log)
	p.SetTorrents(fakeTorrents{got: &got, closed: &closed})
	inspect := p.Inspector(fakeInspect{})
	if _, err := inspect(context.Background(), ref); err != nil || len(closed) != 1 {
		t.Fatalf("sin nadie viéndolo se cierra: %v %v", closed, err)
	}
	play(t, p)
	if _, err := inspect(context.Background(), ref); err != nil || len(closed) != 1 {
		t.Fatalf("cortó a quien lo veía: %v %v", closed, err)
	}
}

type fakeInspect struct{}

func (fakeInspect) Inspect(context.Context, torrentstream.Playable) (torrentstream.MediaInfo, error) {
	return torrentstream.MediaInfo{}, nil
}

// sourceKeyVOD: como el real, la sesión se llama como la fuente y no como
// el torrent.
type sourceKeyVOD struct{ fakeVOD }

func (v sourceKeyVOD) Prepare(ctx context.Context, s torrentstream.Playable) (torrentstream.PlayResult, error) {
	res, err := v.fakeVOD.Prepare(ctx, s)
	res.InfoHash = "k1"
	return res, err
}

type chanTorrents struct {
	fakeTorrents
	ch chan string
}

func (c chanTorrents) Close(ih string) { c.ch <- ih }

// segVOD: una sesión cuyos trozos están en dir.
type segVOD struct {
	fakeVOD
	dir string
}

func (s segVOD) SegmentPath(_, seg string) (string, bool) { return filepath.Join(s.dir, seg), true }

// Un trozo ya borrado por falta de disco no es "no hay sesión": la web
// vuelve a pedir la misma fuente desde ahí.
func TestHLSSegment_BorradoEs410(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "seg-00001.ts"), []byte("ts"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := NewPlayer(fakeStreamer{}, segVOD{dir: dir}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := chi.NewRouter()
	r.Get("/hls/{key}/{segment}", p.HLSSegment)
	for seg, want := range map[string]int{"seg-00001.ts": 200, "seg-00000.ts": 410} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hls/k/"+seg, nil))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", seg, rec.Code, want)
		}
	}
}

const tvHeader = "video=h264,hevc; audio=aac,ac3,eac3; container=mp4,matroska; hdr=hdr10; channels=2"

// La app de TV dice qué sabe reproducir y se le da tal cual; antes se la
// trataba como a un navegador: sin HEVC/4K y todo en estéreo.
func TestPlan_LaTeleDiceLoQuePuede(t *testing.T) {
	info := func(video, hdr, audio string, channels int) torrentstream.MediaInfo {
		return torrentstream.MediaInfo{Container: "matroska,webm", VideoCodec: video, HDR: hdr, AudioCodec: audio,
			Audio: []torrentstream.AudioTrack{{Codec: audio, Channels: channels}}}
	}
	for name, c := range map[string]struct {
		info torrentstream.MediaInfo
		want torrentstream.Plan
	}{
		"4K HDR con Dolby": {info("hevc", "HDR10", "eac3", 6), torrentstream.Plan{Direct: true, Remux: true}},
		"DTS sigue en 5.1": {info("hevc", "", "dts", 8), torrentstream.Plan{Remux: true, Audio: torrentstream.AudioOut{Codec: "ac3", Channels: 6}}},
		"Opus estéreo":     {info("h264", "", "opus", 2), torrentstream.Plan{Remux: true, Audio: torrentstream.AudioOut{Codec: "aac", Channels: 2}}},
		"HDR que no tiene": {info("hevc", "DolbyVision", "aac", 2), torrentstream.Plan{Audio: torrentstream.AudioOut{Codec: "aac", Channels: 2}}},
		"AV1 que no tiene": {info("av1", "", "aac", 2), torrentstream.Plan{Audio: torrentstream.AudioOut{Codec: "aac", Channels: 2}}},
	} {
		req := httptest.NewRequest(http.MethodGet, "/addons/play/k", nil)
		req.Header.Set("X-Hubplay-Client-Capabilities", tvHeader)
		got, ok := newChoice(req, memPlayable{}, "k").Plan(c.info)
		if !ok || got != c.want {
			t.Errorf("%s: %+v (%v), quería %+v", name, got, ok, c.want)
		}
	}
	web := httptest.NewRequest(http.MethodGet, "/addons/play/k", nil)
	web.Header.Set("X-Hubplay-Client-Capabilities", "video=h264,hevc; audio=aac; container=mp4,webm; channels=6")
	if _, ok := newChoice(web, memPlayable{}, "k").Plan(info("hevc", "", "aac", 2)); ok {
		t.Error("la web sigue con sus reglas")
	}
	tv := httptest.NewRequest(http.MethodGet, "/addons/play/k", nil)
	tv.Header.Set("X-Hubplay-Client-Capabilities", tvHeader)
	if newChoice(tv, memPlayable{}, "k").InfoHash() == newChoice(web, memPlayable{}, "k").InfoHash() {
		t.Error("la tele y la web no pueden compartir conversión")
	}
}
