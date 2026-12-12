package torrentstream

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// keyframeBefore pregunta a ffprobe por el primer paquete de vídeo desde
// at: al saltar, ffprobe cae en el keyframe anterior, que es donde
// ffmpeg cortará con -c:v copy. Solo lee alrededor del salto (por rangos),
// no el fichero entero: ~4 s en una fuente remota.
func keyframeBefore(ctx context.Context, input string, at float64) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-read_intervals", strconv.FormatFloat(at, 'f', 3, 64)+"%+#1",
		"-select_streams", "V:0",
		"-show_entries", "packet=pts_time,flags",
		"-of", "csv=p=0",
		input,
	).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	return parseKeyframe(string(out))
}

// parseKeyframe lee la primera línea "3591.963000,K__".
func parseKeyframe(out string) (float64, error) {
	for _, line := range strings.Split(out, "\n") {
		pts, _, _ := strings.Cut(strings.TrimSpace(line), ",")
		if pts == "" {
			continue
		}
		return strconv.ParseFloat(pts, 64)
	}
	return 0, errors.New("ffprobe: ningún paquete de vídeo en ese punto")
}
