package stream

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// goldenIndex: el índice que sale de ffprobe (los .packets.csv los generó
// ffprobe -select_streams V:0 -show_entries packet=pts_time,flags sobre
// cada vídeo de testdata/keyframes).
func goldenIndex(t *testing.T, name string) *KeyframeIndex {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "keyframes", name+".packets.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck
	idx, err := parseKeyframePackets(f)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func sameIndex(t *testing.T, got, want *KeyframeIndex) {
	t.Helper()
	if len(got.Points) != len(want.Points) {
		t.Fatalf("%d keyframes, ffprobe da %d", len(got.Points), len(want.Points))
	}
	for i := range want.Points {
		g, w := got.Points[i], want.Points[i]
		if math.Abs(g.PTS-w.PTS) > 1e-5 || math.Abs(g.Lead-w.Lead) > 1e-5 {
			t.Fatalf("keyframe %d: %+v, ffprobe da %+v", i, g, w)
		}
	}
	if math.Abs(got.MaxPTS-want.MaxPTS) > 1e-5 {
		t.Errorf("MaxPTS %v, ffprobe da %v", got.MaxPTS, want.MaxPTS)
	}
}

// El MP4 se indexa con su tabla de muestras, sin leer el vídeo, y da lo
// mismo que ffprobe: también el adelanto de los GOP abiertos de x265 y
// la moov al final (h264) o al principio (hevc, faststart).
func TestMP4Keyframes_IgualQueFFprobe(t *testing.T) {
	for _, name := range []string{"h264.mp4", "hevc.mp4"} {
		t.Run(name, func(t *testing.T) {
			got, err := mp4Keyframes(filepath.Join("testdata", "keyframes", name))
			if err != nil {
				t.Fatal(err)
			}
			sameIndex(t, got, goldenIndex(t, name))
		})
	}
}

func TestMP4Keyframes_NoEsMP4(t *testing.T) {
	if _, err := mp4Keyframes(filepath.Join("testdata", "keyframes", "h264.mkv")); err == nil {
		t.Fatal("un MKV no es MP4")
	}
}

// Los Cues del MKV son sus keyframes, sin leer el vídeo.
func TestMKVCues_SonLosKeyframes(t *testing.T) {
	for _, name := range []string{"h264.mkv", "hevc.mkv"} {
		t.Run(name, func(t *testing.T) {
			cues, dur, err := mkvCues(filepath.Join("testdata", "keyframes", name))
			if err != nil {
				t.Fatal(err)
			}
			want := goldenIndex(t, name)
			if len(cues) != len(want.Points) {
				t.Fatalf("%d cues, %d keyframes", len(cues), len(want.Points))
			}
			for i, p := range want.Points {
				if math.Abs(cues[i]-p.PTS) > 1e-3 {
					t.Fatalf("cue %d = %v, keyframe en %v", i, cues[i], p.PTS)
				}
			}
			if dur < want.MaxPTS {
				t.Errorf("duración %v menor que el último paquete %v", dur, want.MaxPTS)
			}
		})
	}
}

func TestCuesMatchWindow(t *testing.T) {
	cues := []float64{0, 2, 4, 6, 8}
	kp := func(pts, lead float64) KeyPoint { return KeyPoint{PTS: pts, Lead: lead} }
	cases := []struct {
		name           string
		w              []KeyPoint
		ok, comprobado bool
	}{
		{"GOP cerrado", []KeyPoint{kp(2, 2), kp(4, 4), kp(6, 5.9)}, true, true},
		{"GOP abierto", []KeyPoint{kp(2, 2), kp(4, 3.9), kp(6, 6)}, false, false},
		// Cues incompletos (uno de cada varios keyframes): vale, se corta
		// solo en los que hay.
		{"keyframe sin cue", []KeyPoint{kp(2, 2), kp(3, 3), kp(4, 4)}, true, true},
		{"cue sin keyframe", []KeyPoint{kp(2, 2), kp(6, 6)}, false, false},
		{"solo uno: nada que comprobar", []KeyPoint{kp(2, 2)}, true, false},
	}
	for _, c := range cases {
		why, done := cuesMatchWindow(cues, &KeyframeIndex{Points: c.w})
		if (why == "") != c.ok || done != c.comprobado {
			t.Errorf("%s: motivo=%q comprobado=%v", c.name, why, done)
		}
	}
}

// Con ffprobe: el MKV de x264 (GOP cerrado) usa sus Cues; el de x265 (GOP
// abierto, el adelanto cambia en cada keyframe) se lee entero. Los dos
// acaban con el mismo índice que ffprobe.
func TestExtractKeyframes_MKVConFFprobe(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("sin ffprobe")
	}
	ctx := context.Background()
	h264 := filepath.Join("testdata", "keyframes", "h264.mkv")
	idx, err := mkvKeyframes(ctx, "ffprobe", h264)
	if err != nil {
		t.Fatalf("x264 debería ir por los Cues: %v", err)
	}
	want := goldenIndex(t, "h264.mkv")
	idx.MaxPTS = want.MaxPTS // los Cues dan la duración, ffprobe el último paquete
	sameIndex(t, idx, want)

	hevc := filepath.Join("testdata", "keyframes", "hevc.mkv")
	if _, err := mkvKeyframes(ctx, "ffprobe", hevc); err == nil {
		t.Fatal("x265 con GOP abierto no puede ir por los Cues")
	}
	// El log del indexado dice cómo y por qué.
	full, method, reason, err := extractKeyframesHow(ctx, "ffprobe", hevc)
	if err != nil {
		t.Fatal(err)
	}
	if method != keyframesFromScan || !strings.Contains(reason, "GOP abierto") {
		t.Errorf("método %q, motivo %q", method, reason)
	}
	sameIndex(t, full, goldenIndex(t, "hevc.mkv"))
	if _, method, reason, _ := extractKeyframesHow(ctx, "ffprobe", h264); method != keyframesFromIndex || reason != "" {
		t.Errorf("x264: método %q, motivo %q", method, reason)
	}
}

func TestMaxCueGap(t *testing.T) {
	if g := maxCueGap([]float64{0, 2, 4, 20, 22}); g != 16 {
		t.Fatalf("hueco %v", g)
	}
}
