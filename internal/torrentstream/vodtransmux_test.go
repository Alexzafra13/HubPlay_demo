package torrentstream

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hubplay/internal/probe"
)

type fakePlayable struct {
	ih      string
	touched atomic.Int32
}

func (f *fakePlayable) InfoHash() string { return f.ih }
func (f *fakePlayable) FileName() string { return "movie.mkv" }
func (f *fakePlayable) Length() int64    { return 1024 }
func (f *fakePlayable) Touch()           { f.touched.Add(1) }
func (f *fakePlayable) Reader() io.ReadSeekCloser {
	return nopCloser{bytes.NewReader([]byte("fake media bytes"))}
}

type nopCloser struct{ io.ReadSeeker }

func (nopCloser) Close() error { return nil }

type fakeProber struct {
	res *probe.Result
	err error
}

func (f fakeProber) Probe(context.Context, string) (*probe.Result, error) { return f.res, f.err }

func newTestVOD(t *testing.T, p probe.Prober) *VODTransmux {
	t.Helper()
	m, err := NewVODTransmux(VODConfig{
		WorkRoot:    t.TempDir(),
		Prober:      p,
		IdleTimeout: time.Minute,
	}, nil)
	if err != nil {
		t.Fatalf("NewVODTransmux: %v", err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

// fakeStarter writes a playlist + one segment so waitFirstSegment succeeds,
// and records whether stop was called.
func fakeStarter(stopped *atomic.Bool) transcodeStarter {
	return func(_ context.Context, _ []string, workDir string) (func(), func() error, error) {
		_ = os.WriteFile(filepath.Join(workDir, "index.m3u8"), []byte("#EXTM3U\n"), 0o644)
		_ = os.WriteFile(filepath.Join(workDir, "seg-00000.ts"), []byte("ts"), 0o644)
		exited := make(chan struct{})
		var once sync.Once
		stop := func() {
			stopped.Store(true)
			once.Do(func() { close(exited) })
		}
		wait := func() error { <-exited; return nil }
		return stop, wait, nil
	}
}

func probeResult(container, vcodec, acodec string) *probe.Result {
	return &probe.Result{
		Format:  probe.Format{FormatName: container},
		Streams: []probe.Stream{{CodecType: "video", CodecName: vcodec}, {CodecType: "audio", CodecName: acodec}},
	}
}

func TestVODPrepare_Direct(t *testing.T) {
	m := newTestVOD(t, fakeProber{res: probeResult("mov,mp4,m4a", "h264", "aac")})
	res, err := m.Prepare(context.Background(), &fakePlayable{ih: "abc"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if res.Mode != PlayDirect {
		t.Fatalf("mode: got %v want direct", res.Mode)
	}
	if _, ok := m.PlaylistPath("abc"); ok {
		t.Error("direct play must not create a remux session")
	}
}

func TestVODPrepare_Remux(t *testing.T) {
	var stopped atomic.Bool
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "h264", "ac3")})
	m.start = fakeStarter(&stopped)

	res, err := m.Prepare(context.Background(), &fakePlayable{ih: "dead"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if res.Mode != PlayRemux {
		t.Fatalf("mode: got %v want remux", res.Mode)
	}
	pl, ok := m.PlaylistPath("dead")
	if !ok || !fileExists(pl) {
		t.Fatalf("playlist should exist: %q ok=%v", pl, ok)
	}
	if _, ok := m.SegmentPath("dead", "seg-00000.ts"); !ok {
		t.Error("valid segment should resolve")
	}
	if _, ok := m.SegmentPath("dead", "../etc/passwd"); ok {
		t.Error("path traversal segment must be rejected")
	}

	// Re-Prepare reuses the running session (no new probe needed).
	if r2, err := m.Prepare(context.Background(), &fakePlayable{ih: "dead"}); err != nil || r2.Mode != PlayRemux {
		t.Errorf("re-prepare should reuse session: %v %v", r2.Mode, err)
	}

	m.Stop("dead")
	if !stopped.Load() {
		t.Error("Stop should kill the transcoder")
	}
	if _, ok := m.PlaylistPath("dead"); ok {
		t.Error("session should be gone after Stop")
	}
}

func TestVODPrepare_Reencode(t *testing.T) {
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "hevc", "aac")})
	res, err := m.Prepare(context.Background(), &fakePlayable{ih: "ff"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if res.Mode != PlayReencode || res.HLS {
		t.Fatalf("disabled reencode: got mode=%v hls=%v want reencode/false", res.Mode, res.HLS)
	}
	if _, ok := m.PlaylistPath("ff"); ok {
		t.Error("disabled reencode must not create a session")
	}
}

func TestVODPrepare_ReencodeEnabled(t *testing.T) {
	var stopped atomic.Bool
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "hevc", "ac3")})
	m.allowReencode = true
	m.start = fakeStarter(&stopped)

	res, err := m.Prepare(context.Background(), &fakePlayable{ih: "ee"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if res.Mode != PlayReencode || !res.HLS {
		t.Fatalf("enabled reencode: got mode=%v hls=%v want reencode/true", res.Mode, res.HLS)
	}
	if _, ok := m.PlaylistPath("ee"); !ok {
		t.Error("enabled reencode should create an HLS session")
	}
}

// forcedPlayable pide recodificar aunque no se haga de oficio.
type forcedPlayable struct{ fakePlayable }

func (*forcedPlayable) ForceReencode() bool { return true }

// Sin GPU: no se recodifica de oficio, pero sí si la fuente lo pide.
func TestVODPrepare_ReencodeSoloSiSePide(t *testing.T) {
	var stopped atomic.Bool
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "hevc", "ac3")})
	m.reencodeOnRequest = true
	m.start = fakeStarter(&stopped)

	res, err := m.Prepare(context.Background(), &fakePlayable{ih: "aa"})
	if err != nil || res.HLS || !res.Forceable {
		t.Fatalf("de oficio no, pero se puede pedir: %+v %v", res, err)
	}
	res, err = m.Prepare(context.Background(), &forcedPlayable{fakePlayable{ih: "aa"}})
	if err != nil || !res.HLS {
		t.Fatalf("pedida: %+v %v", res, err)
	}

	// Con disable_reencode ni se ofrece.
	off := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "hevc", "ac3")})
	if res, _ := off.Prepare(context.Background(), &forcedPlayable{fakePlayable{ih: "bb"}}); res.HLS || res.Forceable {
		t.Fatalf("apagado del todo: %+v", res)
	}
}

func TestVODReapIdle(t *testing.T) {
	var stopped atomic.Bool
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "h264", "aac")})
	m.start = fakeStarter(&stopped)
	if _, err := m.Prepare(context.Background(), &fakePlayable{ih: "aa"}); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	// Force the session well past the idle window.
	m.reapIdle(time.Now().Add(2 * time.Hour))
	if _, ok := m.PlaylistPath("aa"); ok {
		t.Error("idle session should be reaped")
	}
	if !stopped.Load() {
		t.Error("reaped session's transcoder should be stopped")
	}
}

func TestMediaInfoFromProbe_SkipsAttachedPic(t *testing.T) {
	res := &probe.Result{
		Format: probe.Format{FormatName: "mov,mp4"},
		Streams: []probe.Stream{
			{CodecType: "video", CodecName: "mjpeg", IsAttachedPic: true},
			{CodecType: "video", CodecName: "h264"},
			{CodecType: "audio", CodecName: "aac"},
		},
	}
	mi := mediaInfoFromProbe(res)
	if mi.VideoCodec != "h264" {
		t.Errorf("cover-art mjpeg should be skipped, got %q", mi.VideoCodec)
	}
	if mi.AudioCodec != "aac" {
		t.Errorf("audio: got %q", mi.AudioCodec)
	}
}

type choosyPlayable struct {
	fakePlayable
	saw []AudioTrack
}

func (c *choosyPlayable) ChooseAudio(tracks []AudioTrack) int {
	c.saw = tracks
	return 1
}

func TestVODPrepare_LaFuenteEligeElAudio(t *testing.T) {
	res := &probe.Result{
		Format: probe.Format{FormatName: "matroska,webm"},
		Streams: []probe.Stream{
			{CodecType: "video", CodecName: "h264"},
			{CodecType: "audio", CodecName: "ac3", Language: "hin", Channels: 6, IsDefault: true},
			{CodecType: "subtitle", CodecName: "subrip"},
			{CodecType: "audio", CodecName: "aac", Language: "spa", Title: "Castellano", Channels: 2},
		},
	}
	m := newTestVOD(t, fakeProber{res: res})
	var args []string
	var stopped atomic.Bool
	start := fakeStarter(&stopped)
	m.start = func(ctx context.Context, a []string, dir string) (func(), func() error, error) {
		args = a
		return start(ctx, a, dir)
	}
	src := &choosyPlayable{fakePlayable: fakePlayable{ih: "beef"}}
	got, err := m.Prepare(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	// La pista elegida es AAC: se copia, aunque la primera sea AC3.
	if !strings.Contains(joined, "-map 0:a:1") || !strings.Contains(joined, "-c:a copy") {
		t.Fatalf("args: %s", joined)
	}
	want := []AudioTrack{
		{Index: 0, Language: "hin", Codec: "ac3", Channels: 6, Default: true},
		{Index: 1, Language: "spa", Title: "Castellano", Codec: "aac", Channels: 2},
	}
	if !reflect.DeepEqual(src.saw, want) || !reflect.DeepEqual(got.Audio, want) || got.AudioIndex != 1 {
		t.Fatalf("pistas: vio %+v, resultado %+v (%d)", src.saw, got.Audio, got.AudioIndex)
	}
}

type startingPlayable struct {
	fakePlayable
	at float64
}

func (s *startingPlayable) StartAt() float64 { return s.at }

func TestVODPrepare_EmpiezaEnElKeyframeAnteriorAlSalto(t *testing.T) {
	res := probeResult("matroska,webm", "h264", "aac")
	res.Format.Duration = 8553 * time.Second
	m := newTestVOD(t, fakeProber{res: res})
	var args []string
	var stopped atomic.Bool
	start := fakeStarter(&stopped)
	m.start = func(ctx context.Context, a []string, dir string) (func(), func() error, error) {
		args = a
		return start(ctx, a, dir)
	}
	var askedAt float64
	m.keyframe = func(_ context.Context, _ string, at float64) (float64, error) {
		askedAt = at
		return 597.5, nil
	}
	got, err := m.Prepare(context.Background(), &startingPlayable{fakePlayable: fakePlayable{ih: "cafe"}, at: 600})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	// -noaccurate_seek: sin él, el audio convertido a AAC se recorta y el
	// primer segmento sale sin audio (hls.js crea solo el buffer de vídeo y
	// falla al llegar el audio en el segundo).
	if askedAt != 600 || !strings.Contains(joined, "-ss 597.500 -noaccurate_seek -i ") {
		t.Fatalf("pidió %v; args: %s", askedAt, joined)
	}
	if got.Start != 597.5 || got.Duration != 8553 {
		t.Fatalf("resultado: %+v", got)
	}

	// Sin salto no se busca keyframe ni se pone -ss.
	askedAt = -1
	got, err = m.Prepare(context.Background(), &fakePlayable{ih: "f00d"})
	if err != nil {
		t.Fatal(err)
	}
	if askedAt != -1 || strings.Contains(strings.Join(args, " "), "-ss") || got.Start != 0 || got.Duration != 8553 {
		t.Fatalf("sin salto: %v %+v %s", askedAt, got, strings.Join(args, " "))
	}
}

func TestParseKeyframe(t *testing.T) {
	for in, want := range map[string]float64{"3591.963000,K__\n": 3591.963, "\n12.5,K_\n": 12.5} {
		if got, err := parseKeyframe(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	if _, err := parseKeyframe(""); err == nil {
		t.Error("sin paquetes (salto más allá del final) debe fallar")
	}
}

// Las conversiones no sobreviven a un reinicio: lo que quedó en disco (en
// el servidor, 3,3 GB de segmentos) se borra al arrancar.
func TestNewVODTransmux_BorraLoQueQuedoDeAntes(t *testing.T) {
	root := t.TempDir()
	viejo := filepath.Join(root, "abc123b2216")
	if err := os.MkdirAll(viejo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(viejo, "seg-00001.ts"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewVODTransmux(VODConfig{WorkRoot: root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	if _, err := os.Stat(viejo); !os.IsNotExist(err) {
		t.Fatalf("la conversión de antes sigue en disco: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("la carpeta raíz debe seguir: %v", err)
	}
}

// countingProber cuenta las veces que se analiza la fuente.
type countingProber struct {
	res *probe.Result
	n   *atomic.Int32
}

func (c countingProber) Probe(context.Context, string) (*probe.Result, error) {
	c.n.Add(1)
	return c.res, nil
}

// samePlayable: otra sesión (salto, otra pista) de la misma fuente.
type samePlayable struct {
	fakePlayable
	source string
}

func (s *samePlayable) ProbeKey() string { return s.source }

// Cada salto o cambio de audio es una sesión nueva, pero la fuente es la
// misma: analizarla otra vez con ffprobe por la red costaba segundos en
// cada salto (17 s en el servidor).
func TestVODPrepare_NoReanalizaLaMismaFuente(t *testing.T) {
	var n atomic.Int32
	var stopped atomic.Bool
	m := newTestVOD(t, countingProber{res: probeResult("matroska,webm", "h264", "aac"), n: &n})
	m.start = fakeStarter(&stopped)
	m.keyframe = func(context.Context, string, float64) (float64, error) { return 100, nil }
	for _, ih := range []string{"aa", "aab3600", "aaa1b3600"} {
		if _, err := m.Prepare(context.Background(), &samePlayable{fakePlayable{ih: ih}, "aa"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := n.Load(); got != 1 {
		t.Fatalf("la misma fuente se analizó %d veces", got)
	}
	// Otra fuente sí se analiza.
	if _, err := m.Prepare(context.Background(), &samePlayable{fakePlayable{ih: "bb"}, "bb"}); err != nil {
		t.Fatal(err)
	}
	if got := n.Load(); got != 2 {
		t.Fatalf("otra fuente: %d análisis", got)
	}
}

// pickAudio elige la pista n (como el idioma de la app en online).
type pickAudio struct {
	fakePlayable
	n int
}

func (p *pickAudio) ChooseAudio([]AudioTrack) int { return p.n }

// Un MP4 que va directo suena con su primera pista: si se eligió otra (el
// castellano), servirlo directo la ignoraba y sonaba en inglés. Con otra
// pista, remux (copiando vídeo y audio); con la primera, directo. Directo
// también dice las pistas, para poder cambiarlas en la web.
func TestVODPrepare_DirectoConOtraPistaPasaARemux(t *testing.T) {
	two := probeResult("mov,mp4,m4a", "h264", "aac")
	two.Streams = append(two.Streams, probe.Stream{CodecType: "audio", CodecName: "aac", Language: "spa"})
	var stopped atomic.Bool

	m := newTestVOD(t, fakeProber{res: two})
	m.start = fakeStarter(&stopped)
	res, err := m.Prepare(context.Background(), &pickAudio{fakePlayable{ih: "aa"}, 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != PlayRemux || !res.HLS || res.AudioIndex != 1 {
		t.Fatalf("castellano en la pista 2: %+v", res)
	}

	res, err = m.Prepare(context.Background(), &pickAudio{fakePlayable{ih: "bb"}, 0})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != PlayDirect || len(res.Audio) != 2 {
		t.Fatalf("primera pista: directo y con la lista de pistas: %+v", res)
	}
}

// seqPlayable: una fuente sin rangos (se lee de corrido).
type seqPlayable struct {
	fakePlayable
	start float64
}

func (*seqPlayable) Sequential() bool   { return true }
func (s *seqPlayable) StartAt() float64 { return s.start }
func (s *seqPlayable) Reader() io.ReadSeekCloser {
	return struct {
		io.Reader
		io.Seeker
		io.Closer
	}{strings.NewReader("datos de la peli"), nil, io.NopCloser(nil)}
}

// Sin rangos: siempre remux (directo exige saltar), sin buscar keyframe
// (no se puede saltar en la fuente) y el resultado lo dice.
func TestVODPrepare_FuenteDeCorrido(t *testing.T) {
	var stopped atomic.Bool
	m := newTestVOD(t, fakeProber{res: probeResult("mov,mp4,m4a", "h264", "aac")})
	m.start = fakeStarter(&stopped)
	m.keyframe = func(context.Context, string, float64) (float64, error) {
		t.Fatal("una fuente de corrido no busca keyframe")
		return 0, nil
	}
	res, err := m.Prepare(context.Background(), &seqPlayable{fakePlayable{ih: "aa"}, 1800})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != PlayRemux || !res.HLS || !res.Sequential || res.Start != 0 {
		t.Fatalf("%+v", res)
	}
}

// El loopback la sirve entera desde el principio y sin anunciar rangos:
// ffmpeg y ffprobe la leen de corrido. Pedir un trozo del medio, no.
func TestVODLoopback_FuenteDeCorrido(t *testing.T) {
	m := newTestVOD(t, fakeProber{res: probeResult("matroska,webm", "h264", "aac")})
	m.mu.Lock()
	m.readers["aa"] = &seqPlayable{fakePlayable: fakePlayable{ih: "aa"}}
	m.mu.Unlock()

	rec := httptest.NewRecorder()
	m.serveReader(rec, httptest.NewRequest(http.MethodGet, "/r/aa", nil))
	if rec.Code != 200 || rec.Body.String() != "datos de la peli" || rec.Header().Get("Accept-Ranges") != "" {
		t.Fatalf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/r/aa", nil)
	req.Header.Set("Range", "bytes=100-")
	m.serveReader(rec, req)
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("un trozo del medio: %d", rec.Code)
	}
}

// Comprobar antes de descargar: la altura y las pistas reales, sin convertir
// nada ni dejar la fuente registrada.
func TestVODInspect(t *testing.T) {
	res := probeResult("matroska,webm", "hevc", "ac3")
	res.Streams[0].Height = 1600
	res.Streams[1].Language = "spa"
	m := newTestVOD(t, fakeProber{res: res})
	info, err := m.Inspect(context.Background(), &fakePlayable{ih: "ABC"})
	if err != nil {
		t.Fatal(err)
	}
	if info.Height != 1600 || len(info.Audio) != 1 || info.Audio[0].Language != "spa" {
		t.Fatalf("%+v", info)
	}
	if len(m.readers) != 0 || len(m.sessions) != 0 {
		t.Errorf("dejó algo: %d lectores, %d sesiones", len(m.readers), len(m.sessions))
	}
}

type tvPlayable struct {
	fakePlayable
	plan  Plan
	audio int
}

func (p *tvPlayable) Plan(MediaInfo) (Plan, bool)  { return p.plan, true }
func (p *tvPlayable) ChooseAudio([]AudioTrack) int { return p.audio }

// Un aparato que elige pista ve el fichero tal cual aunque no sea la
// primera; si hay que convertir, el audio sale como él puede oírlo.
func TestVODPrepare_ConPlanDelAparato(t *testing.T) {
	res := probeResult("matroska,webm", "hevc", "eac3")
	res.Streams = append(res.Streams, probe.Stream{CodecType: "audio", CodecName: "dts", Channels: 6})
	m := newTestVOD(t, fakeProber{res: res})
	got, err := m.Prepare(context.Background(), &tvPlayable{fakePlayable{ih: "a1"}, Plan{Direct: true, Remux: true}, 1})
	if err != nil || got.Mode != PlayDirect || got.HLS || got.AudioIndex != 1 {
		t.Fatalf("directo: %+v %v", got, err)
	}
	var args []string
	var stopped atomic.Bool
	start := fakeStarter(&stopped)
	m.start = func(ctx context.Context, a []string, dir string) (func(), func() error, error) {
		args = a
		return start(ctx, a, dir)
	}
	got, err = m.Prepare(context.Background(), &tvPlayable{fakePlayable{ih: "a2"}, Plan{Remux: true, Audio: AudioOut{Codec: "ac3", Channels: 6}}, 1})
	if err != nil || got.Mode != PlayRemux {
		t.Fatalf("remux: %+v %v", got, err)
	}
	if s := strings.Join(args, " "); !strings.Contains(s, "-c:v copy -c:a ac3 -ac 6") {
		t.Errorf("args: %s", s)
	}
}

// Un HDR se recodifica con sus límites (cuesta el triple) y sin adelantar
// tanto como al copiar.
func TestVODPrepare_LimitesDelHDR(t *testing.T) {
	res := probeResult("matroska,webm", "hevc", "aac")
	for i := range res.Streams {
		if res.Streams[i].CodecType == "video" {
			res.Streams[i].HDRType = "HDR10"
		}
	}
	m := newTestVOD(t, fakeProber{res: res})
	m.allowReencode = true
	var stopped atomic.Bool
	m.start = fakeStarter(&stopped)
	var hdr bool
	m.limits = func(_ int, h bool) ReencodeLimits { hdr = h; return ReencodeLimits{} }
	if _, err := m.Prepare(context.Background(), &fakePlayable{ih: "aa"}); err != nil {
		t.Fatal(err)
	}
	if ahead := m.sessions["aa"].pace.ahead; !hdr || ahead != reencodeAhead {
		t.Errorf("hdr=%v, adelanto %d", hdr, ahead)
	}
}
