package stream

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// encodeAndProbe convierte in con BuildFFmpegArgs y devuelve lo que
// ffprobe ve en el primer segmento.
func encodeAndProbe(t *testing.T, req TranscodeRequest) string {
	t.Helper()
	req.OutputDir = t.TempDir()
	req.Profile = Profiles["360p"]
	req.AudioStreamIndex = -1
	runFFmpeg(t, BuildFFmpegArgs(req)...)
	out, err := exec.Command("ffprobe", "-v", "error",
		"-show_entries", "stream=profile,pix_fmt,avg_frame_rate", "-of", "default=nw=1",
		filepath.Join(req.OutputDir, "segment00000.ts")).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(out), "\r\n", "\n") // ffprobe en Windows
}

func runFFmpeg(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
}

// Una fuente de 10 bits salía en H.264 High 10 (no lo lee ningún
// navegador) y todo salía a 30 fps, también el cine a 24.
func TestTranscode_SalidaReproducible(t *testing.T) {
	requireFFmpeg(t)
	for _, c := range []struct{ rate, want string }{
		{"24000/1001", "24000/1001"},
		{"60", "30/1"},
	} {
		src := filepath.Join(t.TempDir(), "src.mkv")
		runFFmpeg(t, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=2:r="+c.rate,
			"-pix_fmt", "yuv420p10le", "-c:v", "libx264", src)
		got := encodeAndProbe(t, TranscodeRequest{Input: src})
		for _, want := range []string{"profile=High\n", "pix_fmt=yuv420p\n", "avg_frame_rate=" + c.want + "\n"} {
			if !strings.Contains(got, want) {
				t.Errorf("fuente a %s: falta %q en\n%s", c.rate, want, got)
			}
		}
	}
}

// Quemar ASS vuelve a abrir el fichero desde el filtro: cualquier nombre
// válido en disco tiene que valer.
func TestTranscode_QuemaASSConNombresRaros(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	runFFmpeg(t, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=1",
		"-f", "lavfi", "-i", "anullsrc=d=1", "-c:v", "libx264", "-c:a", "aac", filepath.Join(dir, "v.mkv"))
	names := []string{"normal.mkv", "It's [BD] a, b.mkv", "50% x;y=z.mkv"}
	if runtime.GOOS != "windows" { // ahí estos nombres no se pueden crear
		names = append(names, "50%: x;y=z.mkv", `barra\invertida.mkv`)
	}
	for _, name := range names {
		src := filepath.Join(dir, name)
		runFFmpeg(t, "-v", "error", "-i", filepath.Join(dir, "v.mkv"),
			"-i", filepath.Join("testdata", "burn.ass"), "-map", "0:v", "-map", "1", "-c", "copy", "file:"+src)
		encodeAndProbe(t, TranscodeRequest{Input: src, BurnSub: &BurnSubtitleSpec{Codec: "ass", InputPath: src}})
	}
}

// HDR en panorámico: al reducirlo antes del tono, 1602 líneas daban una
// altura impar (267) que zscale rechaza.
func TestTranscode_HDRPanoramico(t *testing.T) {
	requireFFmpeg(t)
	if out, _ := exec.Command("ffmpeg", "-hide_banner", "-filters").Output(); !strings.Contains(string(out), " zscale ") {
		t.Skip("ffmpeg sin zscale")
	}
	src := filepath.Join(t.TempDir(), "hdr.mkv")
	// setparams y no -color_trc: ffmpeg 8 lo ignora si el fotograma no lo trae.
	runFFmpeg(t, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=3840x1602:d=0.2:r=24",
		"-vf", "format=yuv420p10le,setparams=color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc:range=tv",
		"-c:v", "libx264", "-preset", "ultrafast", src)
	got := encodeAndProbe(t, TranscodeRequest{Input: src, ToneMap: true})
	if !strings.Contains(got, "pix_fmt=yuv420p\n") {
		t.Errorf("salida: %s", got)
	}
}

// Un DVD o una grabación de TV convertidos salían con rayas en los
// movimientos.
func TestTranscode_QuitaElEntrelazado(t *testing.T) {
	requireFFmpeg(t)
	src := filepath.Join(t.TempDir(), "tv.mkv")
	runFFmpeg(t, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=50:d=3", "-vf", "interlace",
		"-c:v", "libx264", "-preset", "ultrafast", "-flags", "+ildct+ilme", src)
	req := TranscodeRequest{Input: src, OutputDir: t.TempDir(), Profile: Profiles["360p"], AudioStreamIndex: -1}
	runFFmpeg(t, BuildFFmpegArgs(req)...)
	out, err := exec.Command("ffmpeg", "-hide_banner", "-i", filepath.Join(req.OutputDir, "segment00000.ts"),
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

// Con gráfica, los trozos salían de 10 s y el manifiesto anuncia 6.
func TestBuildFFmpegArgs_KeyframesForzadosSonIDR(t *testing.T) {
	for encoder, flag := range map[string]string{"h264_nvenc": "-forced-idr", "h264_qsv": "-forced_idr"} {
		args := BuildFFmpegArgs(TranscodeRequest{Input: "/a.mkv", Profile: Profiles["720p"], Encoder: encoder, AudioStreamIndex: -1})
		if !slices.Contains(args, flag) {
			t.Errorf("%s sin %s", encoder, flag)
		}
	}
}
