# Streaming Module — Design Document

## Overview

The streaming module delivers media content to clients. It decides the optimal delivery method per client, handles transcoding when necessary, and manages HLS adaptive streaming for remote playback.

---

## 1. Streaming Decision Waterfall

For every playback request, the server evaluates in order:

```
Client requests playback
    │
    ▼
┌─ 1. Direct Play? ──────────────────────────────┐
│  Client supports container + video + audio codec │
│  AND bandwidth is sufficient                     │
│  → Serve file as-is (zero server load)           │
└──────────────┬───────────────────────────────────┘
               │ No
               ▼
┌─ 2. Direct Stream (Remux)? ─────────────────────┐
│  Client supports codecs but NOT container        │
│  → Re-package into compatible container (MP4)    │
│  → Minimal server load                           │
└──────────────┬───────────────────────────────────┘
               │ No
               ▼
┌─ 3. Transcode ─────────────────────────────────┐
│  Client doesn't support codec, resolution,      │
│  or bitrate exceeds bandwidth                   │
│  → FFmpeg re-encodes in real-time               │
│  → Heavy server load (CPU or GPU)               │
└─────────────────────────────────────────────────┘
```

### Decision Logic
```go
type PlaybackDecision struct {
    Method       PlaybackMethod  // DirectPlay, DirectStream, Transcode
    VideoCodec   string          // Target video codec (or "copy")
    AudioCodec   string          // Target audio codec (or "copy")
    Container    string          // Target container (mp4, ts)
    MaxBitrate   int64           // Target bitrate limit
    Resolution   Resolution      // Target resolution (if downscaling)
    SubtitleMode SubtitleMode    // Embed, burn-in, or external delivery
}

type PlaybackMethod string
const (
    DirectPlay   PlaybackMethod = "direct_play"
    DirectStream PlaybackMethod = "direct_stream"
    Transcode    PlaybackMethod = "transcode"
)

func DecidePlayback(item *MediaItem, profile *ClientProfile) *PlaybackDecision
```

---

## 2. Client Profiles

Each client registers its capabilities. The server stores common profiles.

```go
type ClientProfile struct {
    ID               string
    Name             string          // "Chrome", "Samsung TV 2023", "iOS Safari"
    SupportedCodecs  CodecSupport
    MaxResolution    Resolution
    MaxBitrate       int64           // bps
    SupportsHLS      bool
    SupportsDASH     bool
    SupportsDirectPlay bool
}

type CodecSupport struct {
    VideoCodecs    []string  // ["h264", "hevc", "vp9", "av1"]
    AudioCodecs    []string  // ["aac", "ac3", "eac3", "opus", "flac"]
    Containers     []string  // ["mp4", "mkv", "webm", "ts"]
    SubtitleFormats []string // ["srt", "vtt", "ass", "pgs"]
}

type Resolution struct {
    Width  int
    Height int
}
```

### Built-in Profiles

| Profile | Video | Audio | Container | Max Res |
|---------|-------|-------|-----------|---------|
| Web (Chrome/Firefox) | H.264, VP9, AV1 | AAC, Opus | MP4, WebM | 4K |
| iOS Safari | H.264, HEVC | AAC, AC3 | MP4, TS | 4K |
| Android | H.264, HEVC, VP9 | AAC, Opus | MP4, WebM | 4K |
| Smart TV (generic) | H.264, HEVC | AAC, AC3, EAC3 | MP4, TS | 4K |
| Chromecast | H.264, VP9, HEVC | AAC, Opus, AC3 | MP4, WebM | 4K |

Clients can also self-report capabilities dynamically during session setup.

---

## 3. Transcoding Engine (FFmpeg)

### Architecture
```
┌─────────────────────────────────────────────┐
│           TranscodingManager                 │
│  (Session lifecycle, resource management)    │
├──────────┬──────────────┬───────────────────┤
│ Session  │  FFmpeg      │  Hardware         │
│ Tracker  │  Command     │  Accelerator      │
│          │  Builder     │  Detector         │
└──────────┴──────────────┴───────────────────┘
```

### Transcoding Session
```go
type TranscodeSession struct {
    ID           string
    ItemID       uuid.UUID
    UserID       uuid.UUID
    Process      *os.Process
    OutputDir    string          // Temp directory for HLS segments
    StartedAt    time.Time
    LastAccessed time.Time       // For idle cleanup
    Decision     *PlaybackDecision
    Progress     float64         // 0.0 - 1.0
}

type TranscodingManager interface {
    // Start or resume a transcoding session
    GetOrCreateSession(ctx context.Context, req TranscodeRequest) (*TranscodeSession, error)

    // Get a specific HLS segment (blocks until ready)
    GetSegment(ctx context.Context, sessionID string, segmentIndex int) (io.ReadCloser, error)

    // Seek: kill current session, start new one from position
    SeekTo(ctx context.Context, sessionID string, position time.Duration) error

    // Cleanup idle sessions
    CleanupIdle(maxIdle time.Duration)

    // Kill all sessions (shutdown)
    StopAll()
}
```

### FFmpeg Command Builder
Constructs FFmpeg commands based on the playback decision:

```go
type FFmpegBuilder interface {
    // Build command for HLS output
    BuildHLS(input string, decision *PlaybackDecision, startTime time.Duration) *exec.Cmd

    // Build command for progressive download (direct stream/remux)
    BuildRemux(input string, decision *PlaybackDecision) *exec.Cmd

    // Build command for thumbnail extraction
    BuildThumbnail(input string, timestamp time.Duration, width int) *exec.Cmd
}
```

**Example generated commands:**

Direct Stream (remux MKV → MP4):
```bash
ffmpeg -i input.mkv -c:v copy -c:a copy -movflags +faststart -f mp4 pipe:1
```

Transcode (HEVC 4K → H.264 1080p):
```bash
ffmpeg -i input.mkv -c:v libx264 -preset veryfast -crf 23 \
  -vf "scale=1920:1080" -c:a aac -b:a 192k \
  -f hls -hls_time 6 -hls_list_size 0 -hls_segment_type mpegts \
  output/stream.m3u8
```

Transcode with hardware acceleration (VAAPI):
```bash
ffmpeg -hwaccel vaapi -hwaccel_output_format vaapi \
  -i input.mkv -c:v h264_vaapi -qp 23 \
  -vf "scale_vaapi=w=1920:h=1080" -c:a aac -b:a 192k \
  -f hls -hls_time 6 output/stream.m3u8
```

### Hardware Acceleration Detection
```go
type HWAccelerator interface {
    // Detect available GPU capabilities at startup
    Detect(ctx context.Context) (*HWCapabilities, error)

    // Get FFmpeg flags for the best available encoder
    EncoderFlags(codec string, caps *HWCapabilities) []string
}

type HWCapabilities struct {
    VAAPI      bool    // Linux AMD/Intel
    QSV        bool    // Intel Quick Sync
    NVENC      bool    // NVIDIA
    VideoToolbox bool  // macOS
    Encoders   []string // Available hardware encoders
    Decoders   []string // Available hardware decoders
}
```

Detection runs once at startup:
1. Run `ffmpeg -hwaccels` to list available APIs
2. For each, try a test encode to verify it actually works
3. Cache results — used by FFmpegBuilder when constructing commands

### Hardware Compatibility Matrix

| GPU / Platform | API | Decode | Encode | Config Value | Docker Support |
|---|---|---|---|---|---|
| **Intel (6th gen+)** | VAAPI | H.264, HEVC, VP9, AV1¹ | H.264, HEVC, AV1¹ | `vaapi` | `--device /dev/dri:/dev/dri` |
| **Intel (6th gen+)** | QSV | H.264, HEVC, VP9, AV1¹ | H.264, HEVC, AV1¹ | `qsv` | `--device /dev/dri:/dev/dri` |
| **NVIDIA (GTX 10xx+)** | NVENC/NVDEC | H.264, HEVC, VP9², AV1³ | H.264, HEVC, AV1³ | `nvenc` | `--runtime=nvidia` + NVIDIA Container Toolkit |
| **AMD (RX 400+)** | VAAPI | H.264, HEVC, VP9 | H.264, HEVC | `vaapi` | `--device /dev/dri:/dev/dri` |
| **Apple Silicon** | VideoToolbox | H.264, HEVC, VP9 | H.264, HEVC | `videotoolbox` | N/A (native only) |
| **Raspberry Pi 4/5** | V4L2 | H.264 | H.264 | `v4l2` | `--device /dev/video*` |

¹ AV1: Intel Arc (Alchemist) o 14th gen+
² VP9 decode: NVIDIA 10xx+ (decode only, no encode)
³ AV1: NVIDIA RTX 40xx+ (Ada Lovelace)

### Detection Flow

```
Startup
  │
  ├─ 1. Check ffmpeg -hwaccels → list available APIs
  │
  ├─ 2. For each API, attempt test encode:
  │     ffmpeg -f lavfi -i testsrc=duration=1:size=320x240 \
  │       -c:v h264_vaapi -frames:v 1 -f null -
  │
  ├─ 3. If test succeeds → add to available encoders
  │     If test fails → skip, log warning
  │
  ├─ 4. Select best available:
  │     User preference (config) > NVENC > QSV > VAAPI > VideoToolbox > Software
  │
  └─ 5. Log result:
        [INFO] Hardware acceleration: vaapi (Intel HD Graphics 630)
        [INFO] Available encoders: h264_vaapi, hevc_vaapi
        [INFO] Available decoders: h264, hevc, vp9
```

### Fallback Strategy

```
Hardware encoder selected
    │
    ├─ Encode starts → success → use hardware
    │
    └─ Encode fails (driver crash, unsupported profile, OOM)
         │
         ├─ Log warning: "HW encode failed, falling back to software"
         ├─ Kill failed FFmpeg process
         ├─ Restart with software encoder (libx264/libx265)
         └─ Mark this codec as "software-only" for this session
              (don't retry HW for same profile until restart)
```

### FFmpeg Command Examples per GPU

**Intel VAAPI:**
```bash
ffmpeg -hwaccel vaapi -hwaccel_output_format vaapi \
  -vaapi_device /dev/dri/renderD128 \
  -i input.mkv \
  -c:v h264_vaapi -qp 23 \
  -vf "scale_vaapi=w=1920:h=1080" \
  -c:a aac -b:a 192k \
  -f hls -hls_time 6 output/stream.m3u8
```

**Intel QSV:**
```bash
ffmpeg -hwaccel qsv -hwaccel_output_format qsv \
  -i input.mkv \
  -c:v h264_qsv -preset veryfast -global_quality 23 \
  -vf "scale_qsv=w=1920:h=1080" \
  -c:a aac -b:a 192k \
  -f hls -hls_time 6 output/stream.m3u8
```

**NVIDIA NVENC:**
```bash
ffmpeg -hwaccel cuda -hwaccel_output_format cuda \
  -i input.mkv \
  -c:v h264_nvenc -preset p4 -cq 23 \
  -vf "scale_cuda=w=1920:h=1080" \
  -c:a aac -b:a 192k \
  -f hls -hls_time 6 output/stream.m3u8
```

**macOS VideoToolbox:**
```bash
ffmpeg -hwaccel videotoolbox \
  -i input.mkv \
  -c:v h264_videotoolbox -q:v 60 \
  -vf "scale=1920:1080" \
  -c:a aac -b:a 192k \
  -f hls -hls_time 6 output/stream.m3u8
```

**Software fallback (any platform):**
```bash
ffmpeg -i input.mkv \
  -c:v libx264 -preset veryfast -crf 23 \
  -vf "scale=1920:1080" \
  -c:a aac -b:a 192k \
  -f hls -hls_time 6 output/stream.m3u8
```

### Docker GPU Passthrough

**Intel/AMD (VAAPI):**
```yaml
services:
  hubplay:
    image: hubplay/hubplay:latest
    devices:
      - /dev/dri:/dev/dri
    environment:
      - HUBPLAY_TRANSCODING_HW_ACCEL=vaapi
```

**NVIDIA (NVENC):**
```yaml
services:
  hubplay:
    image: hubplay/hubplay:latest-nvidia
    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
              count: 1
              capabilities: [gpu]
    environment:
      - HUBPLAY_TRANSCODING_HW_ACCEL=nvenc
```

### Performance Comparison (1080p HEVC → 1080p H.264)

| Method | Speed | CPU Usage | Quality | Power |
|---|---|---|---|---|
| Software (libx264 veryfast) | ~30 fps | 100% (all cores) | Good | 65–150W |
| Intel QSV (i7-12700) | ~180 fps | ~5% | Good | ~15W |
| Intel VAAPI (i7-12700) | ~150 fps | ~5% | Good | ~15W |
| NVIDIA NVENC (RTX 3060) | ~250 fps | ~2% | Good+ | ~40W |
| Apple VideoToolbox (M2) | ~120 fps | ~10% | Good | ~10W |
| Raspberry Pi 4 (V4L2) | ~25 fps | ~80% | Acceptable | ~5W |

> Speeds approximate, depend on source resolution, bitrate, and encoding settings.

---

## 4. HLS Adaptive Streaming

For remote/transcoded playback, we serve HLS (HTTP Live Streaming).

### Endpoints
```
GET /api/v1/stream/{itemId}/master.m3u8       → Master playlist (multi-quality)
GET /api/v1/stream/{itemId}/{quality}/index.m3u8  → Quality-specific playlist
GET /api/v1/stream/{itemId}/{quality}/{segment}.ts → Individual segment
GET /api/v1/stream/{itemId}/direct              → Direct play (progressive download)
GET /api/v1/stream/{itemId}/subtitles/{id}.vtt  → Subtitle track
```

### Master Playlist (Adaptive Bitrate)
The master playlist offers multiple quality levels. The client (hls.js) picks the best one based on bandwidth.

```m3u8
#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=8000000,RESOLUTION=3840x2160
/api/v1/stream/{id}/2160p/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=4000000,RESOLUTION=1920x1080
/api/v1/stream/{id}/1080p/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720
/api/v1/stream/{id}/720p/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=854x480
/api/v1/stream/{id}/480p/index.m3u8
```

### Segment Management
- Segment duration: **6 seconds** (standard HLS, good balance between latency and efficiency)
- Format: MPEG-TS (`.ts`) — universal compatibility
- Segments are generated on-demand: FFmpeg starts transcoding and writes segments to a temp dir
- When client requests segment N, the server either serves from cache or waits for FFmpeg to produce it
- **Idle cleanup**: sessions with no segment requests for 5 minutes are killed

### Seek Handling
When user seeks to a new position:
1. Check if the target position has already been transcoded (segment exists)
2. If yes → serve cached segment
3. If no → kill current FFmpeg process, start new one from the seek position using `-ss` flag

This is the **Transcode** path (and the fallback remux path below). It
works because the encoder forces a keyframe every 6 s
(`-force_key_frames`), so the synthetic manifest ("segment N covers
[6N, 6N+6)") is true.

### Segmented Remux (DirectStream with a keyframe index)

With `-c:v copy` ffmpeg can only cut on the file's own keyframes, which
almost never fall on a 6 s grid: measured 2026-11-26, half of the
segments started up to 2 s later than the synthetic manifest claimed.
hls.js corrects with PTS; ExoPlayer (Android TV app) trusts the manifest,
so seeks landed in the wrong place. Remux sessions therefore use real
cuts and independent segments (`internal/stream/keyframes.go`,
`segplan.go`, `remux.go`):

1. **Keyframe index**: from the container's own index when it has one
   (`keyframes_mp4.go`: the moov sample tables stts/ctts/stss plus the
   edit list, exact including Lead; `keyframes_mkv.go`: the Matroska Cues,
   accepted only if 5 short ffprobe windows show closed GOPs and no
   missing keyframe — x265 open GOP falls through). Otherwise
   `ffprobe -select_streams V:0 -show_entries packet=pts_time,flags`
   over the whole file (demux only, packets in decode order). Per
   keyframe it stores `PTS` and `Lead` — the earliest display time of its
   decode-order group (lower than PTS for open-GOP leading/RASL
   pictures). Cached on disk (`<cache>/keyframes/<sha1(path|size|mtime)>.json`)
   and in memory; built in the background with concurrency 2.
   After each library scan, every movie/episode that would be remuxed for
   the web or a federated friend is indexed one file at a time
   (`manager_keyframes.go`; already-indexed files are skipped by a stat).
   `/stream/{id}/info` also pre-warms it; the first play waits at most 3 s
   and otherwise falls back to the continuous remux (next play is segmented).
2. **Segment plan**: group keyframes so each segment lasts ≥ 6 s
   (cut at the first keyframe whose `Lead` is ≥ 6 s after the previous
   cut). The manifest declares the real `EXTINF`s and
   `TARGETDURATION = ceil(max)`.
3. **Per-segment ffmpeg** (~60–90 ms; up to ~0.5 s when audio must be
   transcoded), generated on request, cached in the session dir, with 3
   segments of prefetch. Seeking forward or backward is the same
   operation — no restarts, no rate limiting needed. The recipe and why
   each flag exists is documented in `remux.go`: `-copyts`, input `-ss`
   on the keyframe, `noise=drop` on the display-time window
   `[Lead_i, Lead_{i+1})` (decode-order cut, like HLS), `-to` only as a
   read stop, `-avoid_negative_ts disabled`,
   `*_mp4toannexb,dump_extra=freq=keyframe` (SPS/PPS on every
   keyframe), and for transcoded audio a shared AAC frame grid
   (`aresample=48000,atrim,asetpts`, 2 s warm-up).
4. **MKV without Cues** (`mkv_noindex.go`): there `-ss` makes ffmpeg read
   the whole file up to the target, once per segment. Instead the cluster
   before the target is found by bisection on cluster timestamps and
   ffmpeg reads `concat:<header>|subfile,,start,<offset>…`, with no `-ss`.
   Measured on a 2.7 GB file near the end: 2.7 GB read per segment → 34 MB.
   The continuous path (transcode, burned subtitles) still uses `-ss`.

Verified frame by frame (MKV/MP4, closed/open GOP, B-frames, irregular
keyframes): no frame lost or duplicated, sequential decode without
errors, every segment self-contained. Regression coverage:
`remux_integration_test.go` (real ffmpeg, skipped without it) and
`scripts/seek-check.py` (whole server, out-of-order segment requests).

---

## 5. Subtitles

### Delivery Modes
| Subtitle Type | Delivery | Notes |
|---------------|----------|-------|
| SRT, VTT | External (sidecar) | Client fetches and renders — best quality |
| ASS/SSA | Burn-in during transcode | Complex styling can't be rendered client-side |
| PGS (Blu-ray) | Burn-in during transcode | Bitmap-based, must be burned in |
| Embedded SRT | Extract and serve as VTT | FFmpeg extracts, we convert to WebVTT |

### Subtitle Extraction
```go
type SubtitleService interface {
    // List available subtitles for an item
    ListSubtitles(ctx context.Context, itemID uuid.UUID) ([]SubtitleTrack, error)

    // Extract and convert a subtitle track to WebVTT
    ExtractToVTT(ctx context.Context, itemID uuid.UUID, streamIndex int) (io.ReadCloser, error)
}

type SubtitleTrack struct {
    Index    int
    Language string
    Title    string
    Format   string   // srt, vtt, ass, pgs
    IsForced bool
    IsExternal bool   // From sidecar file vs embedded
}
```

---

## 6. Trickplay (Preview Thumbnails)

Timeline preview thumbnails — when user hovers over the progress bar, they see a thumbnail of that moment.

### Generation
- Triggered by `item.added` event (background task)
- FFmpeg extracts one frame every N seconds (configurable, default 10s)
- Frames are combined into sprite sheets (grid of thumbnails in a single image)
- A BIF or WebVTT file maps timestamps to sprite positions

### Configuration
```go
type TrickplayConfig struct {
    Enabled   bool
    Interval  time.Duration  // One frame every 10s
    Width     int            // Thumbnail width (160px default)
    Columns   int            // Sprites per row in sheet (10)
    MaxWorkers int           // Concurrent generation jobs
}
```

Stored in `~/.hubplay/cache/trickplay/{itemId}/` — never in media directories.

---

## 7. Resource Management

### Concurrent Transcoding Limits

Cada paquete tiene su tope y ninguno sabe lo que gastan los otros:

| Qué | Tope de fábrica | Dónde |
|---|---|---|
| Recodificar de la biblioteca | núcleos/2; NVENC 3, QSV y VAAPI 6; por persona, la mitad | `stream/autotune.go` |
| Remux de la biblioteca | ninguno global; 2 ffmpeg a la vez por sesión | `stream/remux.go` |
| Canales MPEG-TS | 10, la mitad recodificando | `iptv.transmux` |
| Online | 4 torrents; los enlaces, sin tope | `torrentstream` |

Lleno responde error al momento (503 `STREAM_TRANSCODE_BUSY`, `TRANSMUX_BUSY`): no hay
cola. El fichero original no tiene tope. Cuánto aguanta y qué falta: §10.

### Temp File Cleanup
- HLS segments stored in `~/.hubplay/cache/transcode/{sessionId}/`
- Cleanup triggers:
  - Session idle > 5 minutes → kill FFmpeg + delete segments
  - Server startup → clean all stale transcode dirs
  - Cache size exceeds limit → delete oldest sessions first

---

## 8. Directory Structure

```
internal/
├── streaming/
│   ├── manager.go          # TranscodingManager implementation
│   ├── session.go          # TranscodeSession lifecycle
│   ├── decision.go         # Playback decision logic
│   ├── profiles.go         # Built-in client profiles
│   ├── hls.go              # HLS playlist generation + segment serving
│   ├── direct.go           # Direct play / progressive download
│   └── subtitle.go         # Subtitle extraction + conversion
├── ffmpeg/
│   ├── builder.go          # FFmpeg command construction
│   ├── hwaccel.go          # Hardware acceleration detection
│   ├── process.go          # FFmpeg process wrapper + lifecycle
│   └── probe.go            # FFprobe media analysis
└── trickplay/
    ├── generator.go        # Background trickplay generation
    └── sprites.go          # Sprite sheet creation
```

---

## 9. Configuration

```yaml
# hubplay.yaml (streaming section)
streaming:
  segment_duration: 6        # HLS segment length in seconds
  max_transcode_sessions: 2  # Concurrent transcodes
  transcode_preset: veryfast # FFmpeg preset
  default_audio_bitrate: 192k

  hardware_acceleration:
    enabled: true            # Auto-detect and use GPU if available
    preferred: auto          # auto | vaapi | qsv | nvenc | videotoolbox

  trickplay:
    enabled: true
    interval: 10s
    width: 160

  bandwidth_limit: 0         # 0 = unlimited, otherwise Mbps
```

---

## 10. Escala: de 50 a 1.000 espectadores

Auditoría de 2026-12-26 sobre `f594b9f`, midiendo el binario real (cómo:
`docs/operations/perf-measurement.md` §6). Marcas: **existe** (está en el
código), **propuesto** (recomendación, sin hacer) y **pendiente** (falta una
decisión, una medida o un equipo). El plan por fases, en `docs/STATUS.md`.

### Cómo es hoy (existe)

```mermaid
flowchart LR
  V[Espectadores] --> API[API: sesión, permisos, catálogo]
  API --> DB[(SQLite o Postgres)]
  V --> HLS[Proxy de canales HLS]
  HLS -- 1 descarga por trozo para todos --> P[Proveedor IPTV]
  V --> TS[Canales MPEG-TS] --> FT[1 ffmpeg por canal, máx. 10] -- 1 conexión --> P
  V --> BIB[Biblioteca] --> FB[Original, o conversión por persona] --> F[(Ficheros)]
  V --> ON[Online y torrents] --> FO[1 ffmpeg por fuente] --> S[Add-ons y pares]
  subgraph Un solo proceso Go
    API
    HLS
    TS
    FT
    BIB
    FB
    ON
    FO
  end
```

- **Canales HLS:** listas y trozos se piden una vez y se reparten a quienes ven
  el canal, también a quien llega a mitad (`iptv/proxy_share.go`). Hasta 128 MB
  en total y 64 por trozo; si no cabe, cada uno el suyo, como antes. Las
  cifras de abajo son de antes de este cambio.
- **Canales MPEG-TS:** un ffmpeg por canal para todos (`iptv/transmux.go`).
- **Biblioteca:** la clave de sesión lleva a la persona, así que dos personas
  con la misma película la convierten dos veces; solo `?shared=1` (canales de
  HubPlay TV) la comparte (`stream/manager.go:271`).
- **Un solo nodo:** sesiones y trozos en memoria y disco local, y la clave que
  firma los enlaces de canal es nueva en cada arranque (`iptv/proxy.go:115`).
  La federación une servidores de amigos, no es un clúster.

### Lo medido

2 núcleos para HubPlay, sin gráfica, sin HTTPS, red interna. CPU en % de un
núcleo, solo el proceso Go. Cero cortes y cero errores en todas, salvo donde
se dice.

| Prueba | 50 | 250 | 500 | 1.000 |
|---|---|---|---|---|
| Fichero original, 4 Mbit/s: CPU | 0,4 % | 1 % | 3 % | 7 % |
| Un canal HLS, 4 Mbit/s: CPU | 6 % | 22 % | 40 % | 72 % |
| Un canal HLS: conexiones al proveedor | 27 | 131 | 241 | **475** |
| Un canal HLS: entrada, Mbit/s | 213 | 1.056 | 2.089 | **4.182** |
| Canales HLS distintos: CPU | 6 % | 24 % | 39 % | 71 % |
| Canales HLS distintos: RAM | 51 MB | 75 MB | 103 MB | 162 MB |
| Un canal MPEG-TS, 2 Mbit/s: CPU | 5 % | 18 % | 30 % | 45 % |
| Un canal MPEG-TS: conexiones al proveedor | 1 | 1 | 1 | 1 |

- **Canales MPEG-TS distintos:** con el tope de fábrica, de 50 no arrancaron
  40 (503 `TRANSMUX_BUSY`). Con el tope subido, 150 bien: 0,3 % de un núcleo y
  17 MB por ffmpeg.
- **Remux:** 12 personas con la misma película de 8 Mbit/s, 16,9 % de un
  núcleo en ffmpeg y arranque en 447 ms; con `?shared=1`, 1,2 % y 7 ms.
- **Recodificar** es el techo: unas 3 a 1080p a la vez en 4 núcleos.
- **Perfil de CPU** con 500 personas en canales: el 28 % son consultas a la
  base (sesión, usuario, canal y permiso, en cada segmento HLS).
- **sendfile** funciona en el fichero original (visto con strace).
- **Más rato:** solo 4 minutos con 500 personas en canales mezclados: RAM entre
  82 y 91 MB y gorutinas estables (hubo cortes en MPEG-TS porque el proveedor
  falso iba lento; ya corregido). Repetido 1 minuto, 0 cortes, y al irse todas
  quedaron 41 gorutinas (35 al empezar), ningún ffmpeg y ningún trozo en disco.
  El ensayo largo no se terminó.
- **Red:** 1.000 personas son 4 Gbit/s a 4 Mbit/s y 8 Gbit/s a 8 Mbit/s. Una
  tarjeta de 1 Gbit/s se llena con unas 230 o 115. En canales HLS entra tanto
  como sale.

**Sin medir** (pendiente): gráficas, HTTPS, red y proveedores reales, disco
mecánico, más de 150 canales MPEG-TS, más de 12 remux (por regla de tres, 1.000
serían unos 14 núcleos) y larga duración: 12 min, 8 h y 72 h.

### Hacia dónde (propuesto)

```mermaid
flowchart LR
  V[Espectadores] -- 1. pide ver --> C
  subgraph C[Plano de control]
    API[API, sesión, permisos, catálogo, qué nodo atiende]
  end
  C -- permiso firmado y corto --> V
  API --> DB[(SQLite; Postgres con varios nodos)]
  V -- 2. vídeo, sin tocar la base --> D
  subgraph D[Plano de datos: el mismo binario]
    R[Reparto HLS: una petición por trozo] --> M[Caché con tope en bytes]
    T[Canales MPEG-TS, como hoy]
    Q[Un presupuesto de conversiones para todo]
  end
  R -- 1 descarga por canal --> P[Proveedor IPTV]
  T -- 1 conexión por canal --> P
  Q --> F[(Ficheros)]
  D -. si una máquina no basta .-> N[Más nodos; cada canal, siempre al mismo]
```

Primero se separa el código y los permisos dentro del mismo proceso; los nodos
extra solo si la red o las conversiones lo piden. Una caché HTTP o CDN delante
solo sirve cuando los trozos no dependan de la cabecera de sesión.

**Al repartir HLS, cuidado con:** el tope de memoria global (el prototipo sin
tope llegó a 4 GB con 250 canales); las listas con enlaces distintos por
petición (hay que compartir la lista, no solo los trozos); variantes, claves
`EXT-X-KEY` y cabeceras por canal; que el fallo de uno no sea el de todos; y
mantener el permiso por persona en cada petición.

**Al compartir conversiones:** el remux va por trozos sueltos y vale para
quien vaya por cualquier minuto. La recodificación avanza en línea: solo entre
quienes van cerca.

### Go o Rust: seguir en Go

Dos prototipos iguales de reparto (`net/http` contra tokio + hyper), sin sesión
ni base, 1.000 espectadores, media de 3 repeticiones muy parecidas:

| | CPU por Gbit/s, Go | Rust | RAM, Go | Rust |
|---|---|---|---|---|
| Un canal HLS | 4,2 % | 2,8 % | 65 MB | 37 MB |
| 1.000 canales HLS | 12,4 % | 10,5 % | 1.017 MB | 916 MB |
| Un flujo MPEG-TS | 10,5 % | 6,2 % | 46 MB | 18 MB |

Latencia parecida y ningún corte. Rust gasta entre un 15 y un 41 % menos en
algo que ya gasta poco; compartir las descargas baja la CPU unas 4 veces (hoy,
17 % por Gbit/s en un canal; sin sesión ni permisos, así que será algo menos)
y la entrada unas 1.000. Solo volver a mirarlo como nodo de medios aparte si
una medida demuestra que el límite es Go.

### Gráfica: QSV y VAAPI

| | Existe | Propuesto |
|---|---|---|
| VAAPI | descodifica y codifica en la gráfica, pero cada fotograma baja a memoria para los filtros y vuelve a subir (`hwaccel.go:221`) | cadena entera: `scale_vaapi`, `deinterlace_vaapi`, `tonemap_vaapi` |
| QSV | solo codifica; ignora el dispositivo de los ajustes (`hwaccel.go:198`) | `-hwaccel qsv` y `vpp_qsv`, con el dispositivo elegido |
| Varias gráficas | no | repartir sesiones (pendiente) |

Los topes fijos (3 y 6) hay que medirlos en cada gráfica (pendiente).
