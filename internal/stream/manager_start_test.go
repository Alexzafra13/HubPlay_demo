package stream

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

// newStartFixture: BD real y un ffmpeg de mentira que escribe un segmento y
// se queda en marcha.
func newStartFixture(t *testing.T) *indexerFixture {
	t.Helper()
	f := newIndexerFixture(t)
	f.m.keyframes = nil
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho x > segment00000.ts\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.m.transcoder.ffmpeg = bin
	t.Cleanup(f.m.Shutdown)
	return f
}

func startReq(itemID string, caps *Capabilities) StartSessionRequest {
	return StartSessionRequest{
		UserID: "u1", ItemID: itemID, ProfileName: "720p", Caps: caps,
		AudioStreamIndex: -1, BurnSubIndex: -1, Viewer: caps.Key(),
	}
}

func mustStart(t *testing.T, m *Manager, req StartSessionRequest) *ManagedSession {
	t.Helper()
	ms, err := m.StartSession(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// La misma cuenta viendo un HEVC en la tele y en un navegador que no lo
// reproduce: el navegador recibía la copia HEVC de la tele.
func TestStartSession_CadaAparatoRecibeLoQueSabeReproducir(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "matroska,webm", "hevc")
	tv := ParseCapabilitiesHeader("video=h264,hevc; audio=aac; container=mp4")

	tele := mustStart(t, f.m, startReq("peli", tv))
	web := mustStart(t, f.m, startReq("peli", nil))

	if !tele.Decision.CopyVideo {
		t.Errorf("la tele sabe HEVC: %+v", tele.Decision)
	}
	if web.Decision.CopyVideo {
		t.Errorf("el navegador no sabe HEVC: %+v", web.Decision)
	}
	if n := f.m.ActiveSessions(); n != 2 {
		t.Errorf("sesiones = %d, quiero 2", n)
	}
}

// Al cerrar y reabrir el mismo título, la sesión vieja termina de pararse
// cuando la nueva ya escribe: borraba su carpeta.
func TestStartSession_ReabrirNoPierdeLaCarpeta(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "matroska,webm", "hevc")
	old := mustStart(t, f.m, startReq("peli", nil))
	f.m.mu.Lock()
	clear(f.m.sessions)
	f.m.mu.Unlock()

	again := mustStart(t, f.m, startReq("peli", nil))
	old.Stop()

	if _, err := os.Stat(again.OutputDir); err != nil {
		t.Fatalf("la carpeta de la sesión nueva ya no está: %v", err)
	}
}

// El arranque se comparte entre peticiones simultáneas: que se vaya la que
// lo empezó no puede tumbar a las que esperan.
func TestStartSession_PeticionCanceladaNoTumbaElArranque(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "matroska,webm", "hevc")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.m.StartSession(ctx, startReq("peli", nil)); err != nil {
		t.Fatalf("StartSession = %v", err)
	}
}

func TestStartSession_ElLimiteCuentaLosArranquesALaVez(t *testing.T) {
	f := newStartFixture(t)
	f.m.cfg.MaxTranscodeSessions = 1
	const n = 8
	for i := range n {
		f.add(t, "peli-"+strconv.Itoa(i), "matroska,webm", "hevc")
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			_, err := f.m.StartSession(context.Background(), startReq("peli-"+strconv.Itoa(i), nil))
			if err != nil && !errors.Is(err, domain.ErrTranscodeBusy) {
				t.Errorf("error inesperado: %v", err)
			}
		})
	}
	wg.Wait()
	if got := f.m.ActiveSessions(); got != 1 {
		t.Errorf("sesiones = %d con límite 1", got)
	}
}

// Quien abre una sesión pide HLS: un MP4 que se podría descargar tal cual
// (p. ej. al elegir otra pista de audio) se sirve remuxado.
func TestStartSession_NuncaDirectPlay(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "mov,mp4,m4a", "h264")
	ms := mustStart(t, f.m, startReq("peli", nil))
	if ms.Decision.Method != MethodDirectStream || !ms.Decision.CopyVideo {
		t.Fatalf("decisión = %+v", ms.Decision)
	}
}

// Elegir calidad no bajaba nada si el vídeo se servía copiado: todas las
// variantes eran la misma copia.
func TestVariants_CalidadElegidaSeConvierte(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "mov,mp4,m4a", "h264")
	ctx := context.Background()
	item, _ := f.m.items.GetByID(ctx, "peli")
	streams, _ := f.m.streams.ListByItem(ctx, "peli")
	req := startReq("peli", nil)

	req.ProfileName = ""
	if got := f.m.Variants(ctx, item, streams, req); len(got) != 1 || got[0] != "1080p" {
		t.Errorf("automática = %v, quiero una sola variante", got)
	}

	req.ProfileName = "480p"
	got := f.m.Variants(ctx, item, streams, req)
	if len(got) != 1 {
		t.Fatalf("elegida = %v, quiero una sola variante", got)
	}
	req.ProfileName = got[0]
	if d := mustStart(t, f.m, req).Decision; d.Method != MethodTranscode || d.CopyVideo || d.Profile.Height != 480 {
		t.Errorf("elegida = %+v, quiero convertir a 480p", d)
	}

	// Con "nunca convertir" en el panel manda el administrador.
	f.m.SetForceDirectPlayLookup(func(context.Context) bool { return true })
	req.ProfileName = "480p"
	if got := f.m.Variants(ctx, item, streams, req); len(got) != 1 || got[0] != "1080p" {
		t.Errorf("sin conversión = %v, quiero la copia", got)
	}
}

func TestCapabilities_Key(t *testing.T) {
	var none *Capabilities
	if none.Key() != DefaultWebCapabilities().Key() {
		t.Error("no declarar nada equivale a los valores por defecto")
	}
	a := ParseCapabilitiesHeader("video=hevc,h264; audio=aac")
	b := ParseCapabilitiesHeader("audio=aac; video=h264,hevc")
	if a.Key() != b.Key() {
		t.Error("el orden no cambia lo que sabe reproducir")
	}
	if a.Key() == none.Key() {
		t.Error("capacidades distintas, claves distintas")
	}
}

// Quemar un subtítulo convierte a H.264 SDR también para un cliente que
// iba a recibir el HDR tal cual.
func TestDecidePlayback_QuemarSobreHDRAdaptaElColor(t *testing.T) {
	item := &librarymodel.Item{Container: "matroska"}
	streams := []*librarymodel.MediaStream{{StreamType: "video", Codec: "hevc", HDRType: "HDR10", IsDefault: true}}
	req := StartSessionRequest{AudioStreamIndex: -1, Caps: &Capabilities{
		VideoCodecs: map[string]bool{"hevc": true}, HDRFormats: map[string]bool{"hdr10": true},
	}}
	m := &Manager{}
	if d := m.decidePlayback(context.Background(), item, streams, req, nil); !d.CopyVideo || d.ToneMap {
		t.Fatalf("sin quemar = %+v, quiero copia", d)
	}
	d := m.decidePlayback(context.Background(), item, streams, req, &BurnSubtitleSpec{Codec: "ass"})
	if d.Method != MethodTranscode || d.CopyVideo || !d.ToneMap {
		t.Errorf("quemando = %+v, quiero transcode con tonemap", d)
	}
}

// Entrar a mitad de una película: el salto llega antes de que el primer
// ffmpeg haga nada, y pararlo no es una avería que cierre la sesión.
func TestReapDeadStart_UnSaltoNoEsUnaMuerte(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "matroska,webm", "hevc")
	if err := os.WriteFile(f.m.transcoder.ffmpeg, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ms := mustStart(t, f.m, startReq("peli", nil))
	p := ms.process()
	p.kill(5 * time.Second)

	f.m.reapDeadStart(startReq("peli", nil).SessionKey(), ms, p)

	if n := f.m.ActiveSessions(); n != 1 {
		t.Errorf("sesiones = %d: se dio por muerta", n)
	}
}
