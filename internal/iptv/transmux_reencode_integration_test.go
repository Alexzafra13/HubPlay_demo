package iptv

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Con el ffmpeg de verdad y la receta de convertir canales.
func reencodeSample(t *testing.T, sourceArgs ...string) (workDir string) {
	t.Helper()
	if testing.Short() {
		t.Skip("usa ffmpeg")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("sin ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "in.ts")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg %v: %v\n%s", args, err, out)
		}
	}
	run(append(append([]string{"-v", "error", "-f", "lavfi"}, sourceArgs...), src)...)

	workDir = filepath.Join(dir, "hls")
	if err := os.Mkdir(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Las opciones de red solo valen con http: la entrada aquí es un fichero.
	args := buildReencodeArgs(src, workDir, "", "", nil)
	in := 0
	for args[in] != "-i" {
		in++
	}
	run(append([]string{"-v", "error"}, args[in:]...)...)
	return workDir
}

var extinf = regexp.MustCompile(`#EXTINF:([\d.]+)`)

func TestReencode_SegmentosDeDosSegundos(t *testing.T) {
	for _, fps := range []string{"24000/1001", "25", "30", "50"} {
		t.Run(strings.ReplaceAll(fps, "/", "_"), func(t *testing.T) {
			t.Parallel()
			// Como un directo ya empezado: los tiempos no arrancan en 0.
			dir := reencodeSample(t, "-i", "testsrc2=s=320x180:r="+fps, "-t", "13",
				"-c:v", "libx264", "-preset", "ultrafast", "-output_ts_offset", "5000")
			list, err := os.ReadFile(filepath.Join(dir, "index.m3u8"))
			if err != nil {
				t.Fatal(err)
			}
			segs := extinf.FindAllStringSubmatch(string(list), -1)
			if len(segs) != 7 {
				t.Fatalf("%d segmentos de 13 s, quería 7:\n%s", len(segs), list)
			}
			for i, m := range segs[:len(segs)-1] { // el último es lo que sobra
				if d, _ := strconv.ParseFloat(m[1], 64); d < 1.9 || d > 2.1 {
					t.Errorf("segmento %d: %.3f s, quería 2", i, d)
				}
			}
		})
	}
}

func TestReencode_QuitaElEntrelazado(t *testing.T) {
	dir := reencodeSample(t, "-i", "testsrc2=s=1280x720:r=50", "-t", "3", "-vf", "interlace",
		"-c:v", "libx264", "-preset", "ultrafast", "-flags", "+ildct+ilme")
	out, err := exec.Command("ffmpeg", "-hide_banner", "-i", filepath.Join(dir, "seg-00000.ts"),
		"-vf", "idet", "-an", "-f", "null", "-").CombinedOutput()
	if err != nil {
		t.Fatalf("idet: %v\n%s", err, out)
	}
	all := regexp.MustCompile(`Multi frame detection: TFF:\s*(\d+) BFF:\s*(\d+) Progressive:\s*(\d+)`).
		FindAllStringSubmatch(string(out), -1)
	if len(all) == 0 {
		t.Fatalf("idet sin resultado:\n%s", out)
	}
	last := all[len(all)-1]
	tff, _ := strconv.Atoi(last[1])
	bff, _ := strconv.Atoi(last[2])
	prog, _ := strconv.Atoi(last[3])
	if (tff+bff)*10 > prog {
		t.Errorf("sigue entrelazado: %d de %d fotogramas", tff+bff, tff+bff+prog)
	}
}
