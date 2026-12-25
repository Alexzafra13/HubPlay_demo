package stream

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	librarymodel "hubplay/internal/library/model"
)

// withoutCues copia un MKV dejándolo sin índice, como los que se graban en
// una tubería.
func withoutCues(t *testing.T, src string) string {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-v", "error", "-i", src, "-c", "copy", "-f", "matroska", "pipe:1").Output()
	if err != nil {
		t.Fatalf("quitar el índice: %v", err)
	}
	out := filepath.Join(t.TempDir(), "sin índice, 'raro'.mkv")
	if err := os.WriteFile(out, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

func testJumper(t *testing.T, path string) *mkvJumper {
	t.Helper()
	j, err := newMKVJumper(path, t.TempDir(), testLogger())
	if err != nil || j == nil {
		t.Fatalf("newMKVJumper = %v, %v", j, err)
	}
	j.window = 1 // los vídeos de prueba son más pequeños que la ventana
	return j
}

func TestMKVJumper_OnlyWithoutIndex(t *testing.T) {
	for _, name := range []string{"h264.mkv", "hevc.mkv", "h264.mp4"} {
		if j, err := newMKVJumper(filepath.Join("testdata", "keyframes", name), t.TempDir(), testLogger()); j != nil || err != nil {
			t.Errorf("%s: %v, %v", name, j, err)
		}
	}
}

// A medio copiar, la SeekHead apunta a unos Cues que aún no han llegado:
// ffmpeg tampoco puede saltar ahí.
func TestMKVJumper_TruncatedFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "keyframes", "h264.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	half := filepath.Join(t.TempDir(), "half.mkv")
	if err := os.WriteFile(half, b[:len(b)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	j := testJumper(t, half)
	head, err := os.ReadFile(j.header)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(head)) != j.first || bytes.Contains(head, []byte{0x11, 0x4D, 0x9B, 0x74}) {
		t.Errorf("la cabecera (%d bytes, cluster en %d) no debe llevar la SeekHead", len(head), j.first)
	}
}

// La búsqueda da lo mismo que recorrer el fichero cluster a cluster.
func TestMKVJumper_ClusterBefore(t *testing.T) {
	requireFFmpeg(t)
	src := withoutCues(t, makeOpenGOPMovie(t, t.TempDir()))
	j := testJumper(t, src)
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck
	var all []mkvCluster
	for off := j.first; ; off = all[len(all)-1].off + 1 {
		c, err := j.clusterFrom(f, off)
		if err != nil {
			t.Fatal(err)
		}
		if c.off == j.size {
			break
		}
		all = append(all, c)
	}
	if len(all) < 10 {
		t.Fatalf("solo %d clusters", len(all))
	}
	for at := -1.0; at < 50; at += 0.7 {
		want := all[0]
		for _, c := range all {
			if c.time <= at {
				want = c
			}
		}
		if got, err := j.clusterBefore(at); err != nil || got.off != want.off {
			t.Errorf("clusterBefore(%.1f) = %+v, %v; quería %+v", at, got, err, want)
		}
	}
}

// Sin índice no se usa -ss: ffmpeg leería la película entera hasta ahí.
func TestBuildRemuxSegmentArgs_WithoutIndexSkipsSS(t *testing.T) {
	requireFFmpeg(t)
	src := withoutCues(t, makeOpenGOPMovie(t, t.TempDir()))
	spec := remuxSpec{Input: src, VideoCodec: "h264", AudioOrdinal: 0, Jump: testJumper(t, src)}
	args := BuildRemuxSegmentArgs(spec, testPlan(), 2, "/out/seg.tmp")
	if slices.Contains(args, "-ss") || !strings.HasPrefix(args[slices.Index(args, "-i")+1], "concat:") {
		t.Errorf("args = %v", args)
	}
	if args = BuildRemuxSegmentArgs(spec, testPlan(), 0, "/out/seg.tmp"); args[slices.Index(args, "-i")+1] != "file:"+src {
		t.Errorf("el primer segmento no necesita saltar: %v", args)
	}
}

// Al reproducir, la sesión de un MKV sin índice salta por clusters; la de uno
// con índice sigue con -ss.
func TestTrySegmentedRemux_JumpsOnlyWithoutIndex(t *testing.T) {
	requireFFmpeg(t)
	src := makeOpenGOPMovie(t, t.TempDir())
	for path, jumps := range map[string]bool{src: false, withoutCues(t, src): true} {
		m := newTestManager(t)
		m.keyframes = NewKeyframeStore("", "ffprobe", testLogger())
		t.Cleanup(m.keyframes.Close)
		item := &librarymodel.Item{ID: "i", Path: path, DurationTicks: 45 * 10_000_000}
		ms := &ManagedSession{UserID: "u", AudioStreamIndex: -1, Decision: PlaybackDecision{CopyVideo: true, VideoCodec: "h264"}}
		if !m.trySegmentedRemux(context.Background(), "k", item, nil, ms) {
			t.Fatalf("%s: sin remux por segmentos", path)
		}
		t.Cleanup(ms.Stop)
		if got := ms.remux.spec.Jump != nil; got != jumps {
			t.Errorf("%s: salta por clusters = %v", path, got)
		}
	}
}
