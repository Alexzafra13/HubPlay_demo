package torrentstream

import (
	"path/filepath"
	"strconv"
)

// buildVODRemuxArgs builds the ffmpeg argv for the remux path: repackage a
// browser-decodable H.264 stream from `inputURL` into a growing HLS playlist
// in `workDir`, copying video byte-for-byte (near-zero CPU). Audio is copied
// or re-encoded as `out` says (AC3/DTS/… do not play in every browser).
//
// Unlike the IPTV transmux (live, sliding window) this is VOD over our own
// localhost torrent reader:
//   - no upstream UA spoofing / reconnect flags — the source is in-process;
//   - `hls_playlist_type event` + `hls_list_size 0` keep every segment so the
//     player can seek across the whole title as it transcodes;
//   - the input reader blocks until the needed pieces land (SetResponsive),
//     so ffmpeg naturally paces with the download.
func buildVODRemuxArgs(inputURL, workDir string, audio int, start float64, out AudioOut) []string {
	args := []string{
		"-hide_banner",
		"-loglevel", "warning",
		"-nostdin",
		"-fflags", "+genpts",
	}
	args = append(args, paceArgs...)
	args = append(args, seekArgs(start)...)
	args = append(args,
		"-i", inputURL,
		"-map", "0:v:0",
		"-map", audioMap(audio),
		"-c:v", "copy",
	)
	args = append(args, out.args()...)
	args = append(args, vodHLSOutputArgs(workDir)...)
	return args
}

// buildVODReencodeArgs is the codec-rescue path (P1b-2): video the browser
// can't decode (HEVC/AV1/XviD…) is transcoded to H.264 + AAC into HLS.
// `encoder` selects the output encoder ("libx264" software, or
// "h264_vaapi"/"h264_nvenc"/"h264_qsv"/"h264_videotoolbox"); `hwAccelInputArgs`
// are the matching `-hwaccel …` decode-side flags that MUST precede `-i` so
// the decoder runs on the same accelerator. Mirrors the IPTV reencode path.
func buildVODReencodeArgs(inputURL, workDir string, audio int, start float64, encoder string, hwAccelInputArgs []string, out AudioOut, limits ReencodeLimits) []string {
	if encoder == "" {
		encoder = "libx264"
	}
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostdin", "-fflags", "+genpts"}
	args = append(args, hwAccelInputArgs...) // decode-side flags BEFORE -i
	args = append(args, paceArgs...)
	args = append(args, seekArgs(start)...)
	args = append(args, "-i", inputURL, "-map", "0:v:0", "-map", audioMap(audio), "-c:v", encoder)
	args = append(args, vodEncoderTuningArgs(encoder, limits.Preset)...)
	// VAAPI encodes from GPU memory: upload the decoded frames first.
	vf := deinterlaceFilter + "," + maxHeightFilter(limits.MaxHeight)
	if limits.ToneMap != "" {
		vf += "," + limits.ToneMap
	}
	if encoder == "h264_vaapi" {
		vf += ",format=nv12,hwupload"
	}
	args = append(args, "-vf", vf)
	args = append(args,
		// Un keyframe cada hls_time, por tiempo: con un GOP fijo de 96 los
		// segmentos solo salían de 4 s a 24 fps (a 25, alguno de 7,68).
		"-force_key_frames", "expr:if(isnan(prev_forced_t),1,gte(t,prev_forced_t+4))",
		// Solo de tope: 4 s a 60 fps.
		"-g", "240",
		"-sc_threshold", "0",
		// Re-encode audio to AAC: mixing a copied audio track with a
		// transcoded video desyncs at startup; AAC encode is ~1% CPU.
	)
	args = append(args, out.args()...)
	return append(args, vodHLSOutputArgs(workDir)...)
}

// vodEncoderTuningArgs returns encoder-specific quality flags for the VOD
// reencode path (a touch higher quality than the IPTV live preset since VOD
// isn't latency-bound). Mirrors the encoder vocabulary in internal/stream and
// the IPTV transmux.
func vodEncoderTuningArgs(encoder, preset string) []string {
	// NVENC y QSV: sin forced-idr el HLS no puede cortar en los keyframes
	// forzados.
	switch encoder {
	case "h264_nvenc":
		return []string{"-preset", "p4", "-rc", "vbr", "-forced-idr", "1", "-pix_fmt", "yuv420p", "-profile:v", "main", "-level", "4.0"}
	case "h264_vaapi":
		return []string{"-quality", "4", "-profile:v", "main", "-level", "40"}
	case "h264_qsv":
		return []string{"-preset", "fast", "-forced_idr", "1", "-pix_fmt", "yuv420p", "-profile:v", "main", "-level", "40"}
	case "h264_videotoolbox":
		return []string{"-allow_sw", "0", "-pix_fmt", "yuv420p", "-profile:v", "main", "-level", "4.0"}
	default: // libx264 + unknown
		if preset == "" {
			preset = "veryfast"
		}
		return []string{"-preset", preset, "-pix_fmt", "yuv420p", "-profile:v", "main", "-level", "4.0"}
	}
}

// vodHLSOutputArgs selects the HLS muxer tuned for VOD-while-downloading: an
// event playlist that keeps all segments (seekable), atomic segment writes
// (`temp_file`) so a half-written `.ts` is never served, and mpegts segments
// (the only container that carries copied H.264 + AAC for HLS).
func vodHLSOutputArgs(workDir string) []string {
	return []string{
		"-f", "hls",
		"-hls_time", "4",
		"-hls_playlist_type", "event",
		"-hls_list_size", "0",
		"-hls_flags", "independent_segments+temp_file",
		"-hls_segment_type", "mpegts",
		"-hls_segment_filename", filepath.Join(workDir, "seg-%05d.ts"),
		filepath.Join(workDir, "index.m3u8"),
	}
}

// audioMap: la pista de audio elegida; "?" para que un fichero sin audio
// no falle.
func audioMap(audio int) string {
	return "0:a:" + strconv.Itoa(audio) + "?"
}

// seekArgs: -ss antes de -i salta en la entrada (rápido, por rangos) y el
// HLS empieza en 0 desde ahí. start ya es un keyframe, así que no hace
// falta el recorte exacto; y con él el audio que se convierte a AAC sale
// recortado de más: el primer segmento quedaba sin audio y hls.js, que
// crea los buffers con él, fallaba al llegar audio en el segundo.
func seekArgs(start float64) []string {
	if start <= 0 {
		return nil
	}
	return []string{"-ss", strconv.FormatFloat(start, 'f', 3, 64), "-noaccurate_seek"}
}

// deinterlaceFilter quita las rayas de lo entrelazado (DVD, TV grabada). Va
// antes de reducir y no toca lo demás.
const deinterlaceFilter = "bwdif=mode=send_frame:deint=interlaced"

// ReencodeLimits ajusta la recodificación a lo que aguanta el equipo.
type ReencodeLimits struct {
	Preset    string // de libx264; vacío: veryfast
	MaxHeight int    // 0: 1080
	ToneMap   string // filtro de HDR a SDR; vacío si no hace falta
}

// maxHeightFilter: al recodificar, como mucho 1080p. Casi todo el 4K es
// HEVC y hay que recodificarlo; a 4K libx264 usaba todos los núcleos
// (medido: la mitad de rápido que a 1080p) y aun así podía no llegar a
// tiempo real. Lo pequeño se queda como está. Los fotogramas decodificados
// por GPU llegan a memoria normal (sin -hwaccel_output_format), así que
// sirve para todos los encoders.
func maxHeightFilter(limit int) string {
	if limit <= 0 || limit > 1080 {
		limit = 1080
	}
	return "scale=-2:'min(" + strconv.Itoa(limit) + ",ih)'"
}

// paceArgs: leer la entrada al doble de la reproducción. Sin freno ffmpeg
// bajaba la fuente a toda velocidad (5,3 GB en 90 s en el servidor) y
// guardaba la película entera aunque se vieran dos minutos. Al doble va
// siempre por delante, hasta pacer.ahead; un salto más allá abre otra conversión (Starter).
// La ráfaga inicial adelanta el arranque donde ffmpeg la admite (6.1+).
var paceArgs = []string{"-readrate", "2", "-readrate_initial_burst", "30"}
