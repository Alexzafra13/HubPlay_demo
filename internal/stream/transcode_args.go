package stream

import (
	"fmt"
	"path/filepath"
	"strconv"
)

// TranscodeRequest agrupa los parámetros de `BuildFFmpegArgs` en un
// único valor pasable. Cierra el olor F14-2-a del audit 2026-05-14
// (función de 192 LoC con 13 parámetros posicionales): mover a struct
// permite añadir/renombrar campos sin tocar los 18+ callers en tests,
// y deja los call-sites legibles ("CopyVideo: true" vs un `true` en
// la octava posición). Documentación de cada campo en los comentarios
// inline; los detalles del comportamiento ffmpeg viven en
// `BuildFFmpegArgs` justo debajo.
type TranscodeRequest struct {
	// Input es la ruta absoluta al fichero fuente. Se prefija con
	// `file:` en el args para que ffmpeg lo trate como filename
	// aunque empiece por `-`.
	Input string
	// OutputDir es el directorio donde aterrizan `stream.m3u8` +
	// `segmentNNNNN.ts`.
	OutputDir string
	// Profile contiene resolution, video/audio bitrate y framerate
	// del preset elegido (720p, 480p, etc.).
	Profile Profile
	// StartTime es el offset en segundos para `-ss`. 0 = desde el
	// principio (no se emite el flag).
	StartTime float64
	// HWAccel selecciona el acelerador de decode + frame transfer.
	// HWAccelNone para path software; los HW paths añaden flags
	// `-hwaccel ...` antes de `-i`.
	HWAccel HWAccelType
	// HWDevice es el render node para VAAPI/QSV (vacío = default,
	// /dev/dri/renderD128). Transcoder-side, como HWAccel.
	HWDevice string
	// Encoder es el output encoder ("libx264", "h264_nvenc", ...).
	// Empty fallback a "libx264".
	Encoder string
	// Libx264Preset es el `-preset` de libx264. Ignorado para los
	// HW encoders (cada uno tiene su propio namespace de preset).
	// Empty fallback a "veryfast".
	Libx264Preset string
	// CopyVideo / CopyAudio piden stream-copy del track
	// correspondiente. Usado por DirectStream cuando el codec
	// source ya es compatible con el cliente y sólo el container
	// o el track hermano necesitan trabajo. El profile "original"
	// fuerza ambos a true por compatibilidad histórica.
	CopyVideo bool
	CopyAudio bool
	// ToneMap (sólo relevante con CopyVideo=false) prepende un
	// chain zscale → tonemap(hable) → zscale al video filter,
	// convirtiendo HDR PQ/HLG a BT.709 SDR antes del scale + pad.
	// Skipped en stream-copy paths (no hay decoded frame que
	// filtrar). La decisión ya routea HDR-para-SDR-client al
	// branch de full-transcode.
	ToneMap bool
	// StartSegmentNumber es el valor de `-start_number` HLS. Una
	// sesión de first-play pasa 0; una seek-restart pasa el index
	// del segmento que corresponde al nuevo StartTime para que
	// los `.ts` producidos coincidan con la sintetizada VOD
	// manifest ya servida al cliente.
	StartSegmentNumber int
	// AudioStreamIndex < 0 → ffmpeg auto-pick (default audio
	// track del fichero). >= 0 → emite explícito
	// `-map 0:v:0 -map 0:a:<index>` para que la elección de dub
	// del usuario seleccione una pista concreta. Es el index
	// per-type que usa ffmpeg, NO el absolute stream id.
	AudioStreamIndex int
	// AudioChannels es el `-ac` del transcode de audio. <= 0 →
	// estéreo (comportamiento histórico). La decisión lo calcula
	// como min(fuente, cliente, 6) — PB-22.
	AudioChannels int
	// BurnSub (opcional, nil = sin burn-in) controla burn-in de
	// subtítulos para codecs PGS/DVDSUB/ASS que el browser no
	// puede renderer nativamente. Setearlo fuerza CopyVideo=false
	// (overlay necesita decoded frames) y cambia el filter
	// strategy:
	//   - bitmap codecs (PGS, DVDSUB, ...) → -filter_complex
	//     con overlay
	//   - styled text (ASS / SSA)           → -vf con subtitles=
	//     prepended
	// El subtítulo es permanente para los segmentos resultantes,
	// así que el caller DEBE incluir la elección en su session
	// key (sessionKey() ya lo hace para audio; idem extensión
	// para subs).
	BurnSub *BurnSubtitleSpec
}

// BuildFFmpegArgs constructs FFmpeg arguments for HLS transcoding.
//
// La conversión a struct (`TranscodeRequest`) cerró el olor F14-2-a
// del audit 2026-05-14. El cuerpo no cambia: el switch HW/encoder/
// copy/tonemap/subburn sigue ahí, sólo cambia la firma. Ver la
// documentación de cada campo en el doc-comment de `TranscodeRequest`
// arriba; los detalles que sobreviven aquí abajo son los que dependen
// de cómo varios campos interactúan (ej. legacy "original" profile).
func BuildFFmpegArgs(req TranscodeRequest) []string {
	encoder := req.Encoder
	if encoder == "" {
		encoder = "libx264"
	}
	libx264Preset := req.Libx264Preset
	if libx264Preset == "" {
		libx264Preset = "veryfast"
	}
	manifestPath := filepath.Join(req.OutputDir, "stream.m3u8")
	segmentPattern := filepath.Join(req.OutputDir, "segment%05d.ts")

	copyVideo := req.CopyVideo
	copyAudio := req.CopyAudio

	// Legacy shortcut: callers passing the "original" profile expect
	// both streams copied without thinking about the flags.
	if req.Profile.Name == "original" {
		copyVideo = true
		copyAudio = true
	}

	// Burn-in requires re-encoding the video stream — there's no
	// decoded frame to composite onto when we're just remuxing.
	// Force the flag here so callers that flipped both knobs by
	// mistake get the safe behaviour.
	if req.BurnSub != nil {
		copyVideo = false
	}
	useFilterComplex := req.BurnSub != nil && IsImageSubtitleCodec(req.BurnSub.Codec)
	useSubtitlesFilter := req.BurnSub != nil && IsStyledTextSubtitleCodec(req.BurnSub.Codec)

	args := []string{
		"-hide_banner",
		"-loglevel", "warning",
	}

	// Hardware-accelerated decode flags go BEFORE -i. Skipped for
	// libx264 / VideoToolbox (the latter only provides an encoder,
	// no decoder pipeline worth declaring here). For pure stream-copy
	// runs (copyVideo=true) we also skip them — there is no decode
	// happening, so an accel context just adds setup cost for nothing.
	if !copyVideo {
		args = append(args, HWAccelInputArgs(req.HWAccel, req.HWDevice)...)
	}

	// Seek if needed
	if req.StartTime > 0 {
		args = append(args, "-ss", strconv.FormatFloat(req.StartTime, 'f', 3, 64))
	}

	// Prefix the input with `file:` so ffmpeg parses it as a local
	// filename even if the path itself begins with `-`. Without the
	// prefix a media file named e.g. `-loglevel.mp4` (perfectly legal
	// on most filesystems) would be interpreted as the start of a new
	// flag and break or, worse, take effect. The scanner produces
	// absolute paths so this normally can't happen, but the cost of
	// the prefix is one extra word in the args list and the upside is
	// that we never have to think about it again.
	args = append(args, "-i", "file:"+req.Input)

	// Audio + video stream selection.
	//
	// Plain path: when `audioStreamIndex >= 0`, pin both video (always
	// the first stream) and the chosen audio track. ffmpeg's default
	// stream picker gets confused once any -map is present, so we
	// must declare video too.
	//
	// Filter-complex path (bitmap subtitle burn-in): -map "[burned]"
	// is added AFTER the -filter_complex flag is emitted lower down,
	// because the label only exists once the filter graph defines it.
	// Audio still needs an explicit map here (filter_complex disables
	// the default stream picker for ALL streams) — we use 0:a:0? with
	// the trailing `?` so a video-only source doesn't fail the start.
	if useFilterComplex {
		if req.AudioStreamIndex >= 0 {
			args = append(args, "-map", fmt.Sprintf("0:a:%d", req.AudioStreamIndex))
		} else {
			// Default audio, optional. The `?` makes the map non-fatal
			// when the input has no audio track at all (rare but
			// legitimate — silent video).
			args = append(args, "-map", "0:a:0?")
		}
	} else if req.AudioStreamIndex >= 0 {
		args = append(args,
			"-map", "0:v:0",
			"-map", fmt.Sprintf("0:a:%d", req.AudioStreamIndex),
		)
	}

	// Preserve source PTS in the output. Without this flag ffmpeg
	// resets the output's presentation timestamps to 0 on each run,
	// which is fine for a continuous transcode (segments produced in
	// order, manifest entries match) but BREAKS the seek-restart
	// case: a restart at -ss 1776 -start_number 296 produces
	// segment00296.ts with internal PTS [0, 6] while the synthesized
	// VOD manifest has already told the client "segment 296 covers
	// timeline [1776, 1782]". MSE picks up the segment's actual PTS
	// (not the manifest's claim) and ends up with a Frankenstein
	// timeline; hls.js then fires fan-out requests at multiples of
	// the seek target trying to fill what it thinks are buffer holes,
	// which is exactly the +297-segment cadence the user reported on
	// 2026-05-08. -copyts keeps PTS aligned with the source so
	// segment N always lands at timeline N*hls_time, regardless of
	// how many ffmpeg runs produced it. Plex / Jellyfin both apply
	// this for the same reason.
	//
	// Pair this with default `-avoid_negative_ts auto` (already
	// applied by ffmpeg) which corrects the rare case where a
	// keyframe-aligned -ss lands on content with B-frames whose
	// decoder-order PTS is fractionally negative.
	args = append(args, "-copyts")

	// Video
	if copyVideo {
		args = append(args, "-c:v", "copy")
	} else {
		// Encoder-specific tuning. libx264 wants -preset/-tune; the
		// hardware encoders use their own preset names (ffmpeg
		// happily ignores libx264 flags it doesn't understand, but
		// we keep this clean by gating per encoder).
		args = append(args, "-c:v", encoder)
		switch encoder {
		case "h264_nvenc":
			// Sin esto los keyframes forzados no son IDR, el HLS no corta en
			// ellos y salían trozos de 10 s en vez de 6. En QSV, lo mismo.
			args = append(args, "-forced-idr", "1")
		case "h264_qsv":
			args = append(args, "-forced_idr", "1")
		case "libx264":
			// Sin `-tune zerolatency`: desactiva B-frames y lookahead,
			// un knob de live streaming que aquí solo degradaba calidad
			// por bit — en HLS VOD la latencia la dominan hls_time y el
			// arranque de sesión, no el encoder. PB-21 (audit 2026-06-10).
			args = append(args, "-preset", libx264Preset)
		}
		// Keyframe forzado en cada frontera de 6s. El manifest VOD
		// sintético y el seek-restart asumen "segmento N cubre
		// [6N, 6N+6)", pero el muxer HLS solo puede cortar en keyframes:
		// sin esto, el keyint por defecto del encoder (~10s en libx264)
		// produce segmentos de 6-10s y el grid del manifest miente —
		// seeks que aterrizan mal y huecos de buffer. La forma
		// prev_forced_t (y no `gte(t,n_forced*6)`) es deliberada:
		// con -copyts los PTS conservan el tiempo de la fuente, así que
		// en un seek-restart `t` arranca en startSegment*6 y la forma
		// n_forced degeneraría forzando keyframe en cada frame hasta
		// alcanzar el offset. Los restarts siempre empiezan en múltiplo
		// de 6 (manager.startSegment), así que anclar al primer frame
		// forzado mantiene la malla alineada en ambos tipos de run.
		// Funciona igual para libx264 y los encoders HW.
		args = append(args,
			"-force_key_frames", "expr:if(isnan(prev_forced_t),1,gte(t,prev_forced_t+6))",
		)
		args = append(args,
			"-b:v", req.Profile.VideoBitrate,
			"-maxrate", req.Profile.VideoBitrate,
			"-bufsize", req.Profile.VideoBitrate,
		)

		vfChain := buildVideoFilterChain(req.Profile, req.ToneMap)
		// Encoders que solo aceptan frames GPU (h264_vaapi): subir los
		// frames al device como ÚLTIMO paso, después de toda la cadena
		// software (scale, pad, tonemap, burn-in). Sin este upload el
		// encoder muere al arrancar y la sesión caía a software en
		// silencio. Sufijo por rama: en burn-in bitmap el upload va tras
		// el overlay, no dentro de la cadena de escalado. PB-5.
		hwUpload := ""
		if f := HWUploadVideoFilter(encoder); f != "" {
			hwUpload = "," + f
		}

		switch {
		case useFilterComplex:
			// Bitmap subtitle burn-in. Two graph nodes:
			//   1. [0:v] runs through the SDR/HDR vf chain → [scaled]
			//   2. [scaled] + [0:s:N] overlay → [burned]
			// `-map [burned]` here completes the video map that the
			// audio block above already prepared. The subtitle is now
			// permanently baked into the output frames — switching it
			// mid-session requires a fresh transcode (enforced by
			// sessionKey including BurnSubtitleIndex).
			filterComplex := fmt.Sprintf(
				"[0:v]%s,%s[scaled];[scaled][0:s:%d]overlay%s[burned]",
				deinterlaceFilter, vfChain, req.BurnSub.Index, hwUpload,
			)
			args = append(args,
				"-filter_complex", filterComplex,
				"-map", "[burned]",
			)
		case useSubtitlesFilter:
			// Styled-text burn-in (ASS / SSA). The `subtitles` filter
			// re-opens the source file and rasterises the chosen sub
			// stream onto every video frame. Prepended to the chain
			// so it operates on the full-resolution source frames
			// before scale/pad — text stays crisper through the
			// downscale than rendering at output resolution would.
			subPath := filterValueEscape(req.BurnSub.InputPath)
			chain := fmt.Sprintf("%s,subtitles=filename=%s:si=%d,%s%s",
				deinterlaceFilter, subPath, req.BurnSub.Index, vfChain, hwUpload)
			args = append(args, "-vf", chain)
		default:
			args = append(args, "-vf", deinterlaceFilter+","+vfChain+hwUpload)
		}

		// Techo, no valor fijo: con `-r` una película a 24 fps salía a 30
		// repitiendo fotogramas (movimiento a tirones).
		args = append(args, "-fpsmax", strconv.Itoa(req.Profile.MaxFrameRate))
	}

	// Audio
	if copyAudio {
		args = append(args, "-c:a", "copy")
	} else {
		audioChannels := req.AudioChannels
		if audioChannels <= 0 {
			audioChannels = 2
		}
		args = append(args,
			"-c:a", "aac",
			"-b:a", req.Profile.AudioBitrate,
			"-ac", strconv.Itoa(audioChannels),
		)
	}

	// HLS output. `-start_number` is parameterised so seek-restart
	// runs produce segments that line up with the indices the
	// synthesized VOD manifest already advertised to the client.
	// `temp_file`: ffmpeg escribe cada segmento como `*.tmp` y renombra
	// al completarlo. Sin él, los .ts crecen in-place con su nombre
	// final y el handler de segmentos (waitForFile acepta Size()>0)
	// puede servir un TS truncado con Content-Length parcial — glitches
	// y stalls de hls.js, sobre todo en la ventana post-seek. El
	// transmux de IPTV ya usa este flag por la misma razón.
	args = append(args,
		"-f", "hls",
		"-hls_time", "6",
		"-hls_list_size", "0",
		"-hls_segment_filename", segmentPattern,
		"-hls_flags", "independent_segments+temp_file",
		"-start_number", strconv.Itoa(req.StartSegmentNumber),
		manifestPath,
	)

	return args
}

// deinterlaceFilter va lo primero, con los fotogramas enteros: reducidos, las
// rayas de un DVD o de una grabación de TV ya no se pueden quitar. Solo toca
// los marcados como entrelazados.
const deinterlaceFilter = "bwdif=mode=send_frame:deint=interlaced"

// ToneMapFilter pasa de HDR a SDR; va después de reducir (ver abajo).
const ToneMapFilter = "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable,zscale=t=bt709:m=bt709:r=tv"

// buildVideoFilterChain assembles the value passed to ffmpeg's `-vf`.
//
// Without tonemap (the SDR case): the historical scale-and-letterbox
// chain — scale to the profile dimensions preserving aspect ratio,
// then pad with black bars so the encoder sees exactly profile.Width ×
// profile.Height regardless of source aspect.
//
// With tonemap (HDR source for an SDR client): a zscale-based chain
// that converts PQ / HLG / DolbyVision down to BT.709 before the
// regular scale runs:
//
//	scale (solo si reduce)   → antes que nada: el resto trabaja en coma
//	                           flotante y a 4K costaba el doble de CPU, sin
//	                           diferencia a la vista (53 dB entre las dos)
//	zscale=t=linear:npl=100  → linearise PQ/HLG luma at 100-nit display peak
//	format=gbrpf32le         → float pixel format (tonemap requires it)
//	zscale=p=bt709           → swap primaries to Rec.709 colourspace
//	tonemap=hable            → Hable operator; neutral-look default Plex/Jellyfin use
//	zscale=t=bt709:m=bt709:r=tv → repackage as BT.709 SDR with TV-range
//
// Then the same scale+pad as the SDR path. Both end in format=yuv420p: a
// 10-bit source (anime in HEVC) came out as H.264 High 10, which no browser
// or TV decodes. The whole expression is
// one filter string (commas chain filters); the encoder receives
// 8-bit BT.709 frames identical in shape to a non-HDR source.
//
// Requires ffmpeg built with libzimg (zscale). The `hwaccel` Docker
// target ships it; software builds on most distros do too. If a user
// runs against an ffmpeg without zscale they'll see an "Unrecognized
// option" failure in transcode logs — at which point HDR sources
// simply error rather than rendering wrong, which is the safer
// failure mode of the two.
func buildVideoFilterChain(profile Profile, toneMap bool) string {
	scalePad := fmt.Sprintf(
		"scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,format=yuv420p",
		profile.Width, profile.Height, profile.Width, profile.Height,
	)
	if !toneMap {
		return scalePad
	}
	// force_divisible_by: zscale no acepta una altura impar en 4:2:0
	// (3840×1606 a 1080p daba 803).
	shrink := fmt.Sprintf(
		"scale=w='min(iw,%d)':h='min(ih,%d)':force_original_aspect_ratio=decrease:force_divisible_by=2",
		profile.Width, profile.Height,
	)
	return shrink + "," + ToneMapFilter + "," + scalePad
}
