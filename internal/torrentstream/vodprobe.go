package torrentstream

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/probe"
)

// loopbackKeyRe matches the /r/{infohash} loopback path.
var loopbackKeyRe = regexp.MustCompile(`^/r/([a-fA-F0-9]+)$`)

// startLoopback binds a 127.0.0.1 server that serves registered torrent
// readers with Range support so ffmpeg/ffprobe can seek. It is loopback-only
// and carries no auth — it is never exposed beyond the host.
func (m *VODTransmux) startLoopback() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("torrentstream: vod loopback listen: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/r/", m.serveReader)
	m.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	m.baseURL = "http://" + ln.Addr().String()
	go func() { _ = m.srv.Serve(ln) }()
	return nil
}

func (m *VODTransmux) serveReader(w http.ResponseWriter, r *http.Request) {
	mm := loopbackKeyRe.FindStringSubmatch(r.URL.Path)
	if mm == nil {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	p := m.readers[strings.ToLower(mm[1])]
	m.mu.Unlock()
	if p == nil {
		http.NotFound(w, r)
		return
	}
	reader := m.paced(r.Context(), strings.ToLower(mm[1]), p) // marca la sesión como usada en cada lectura
	defer reader.Close()                                      //nolint:errcheck
	if isSequential(p) {
		// Sin rangos: entera desde el principio y sin Accept-Ranges, para
		// que ffmpeg y ffprobe la lean de corrido en vez de intentar saltar.
		if rng := r.Header.Get("Range"); rng != "" && rng != "bytes=0-" {
			http.Error(w, "la fuente no admite saltos", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if n := p.Length(); n > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, reader)
		return
	}
	http.ServeContent(w, r, p.FileName(), time.Now(), reader)
}

// Inspect: lo que de verdad trae el fichero (resolución y pistas de audio),
// sin convertir nada. Antes de descargar 12 GB se mira si es lo que dice
// su nombre.
func (m *VODTransmux) Inspect(ctx context.Context, sess Playable) (MediaInfo, error) {
	ih := strings.ToLower(sess.InfoHash())
	m.mu.Lock()
	_, inUse := m.readers[ih]
	if !inUse {
		m.readers[ih] = sess
	}
	m.mu.Unlock()
	if !inUse {
		defer func() {
			m.mu.Lock()
			if m.readers[ih] == sess {
				delete(m.readers, ih)
			}
			m.mu.Unlock()
		}()
	}
	return m.probe(ctx, ih, sess)
}

func (m *VODTransmux) probe(ctx context.Context, ih string, sess Playable) (MediaInfo, error) {
	source := ih
	if k, ok := sess.(ProbeKeyer); ok && k.ProbeKey() != "" {
		source = strings.ToLower(k.ProbeKey())
	}
	m.mu.Lock()
	info, ok := m.probed[source]
	m.mu.Unlock()
	if ok {
		return info, nil
	}
	res, err := m.prober.Probe(ctx, m.baseURL+"/r/"+ih)
	if err != nil {
		return MediaInfo{}, err
	}
	info = mediaInfoFromProbe(res)
	m.mu.Lock()
	if len(m.probed) >= probedMax {
		clear(m.probed)
	}
	m.probed[source] = info
	m.mu.Unlock()
	return info, nil
}

// probedMax: fuentes analizadas que se recuerdan (unos cientos de bytes
// cada una).
const probedMax = 256

// mediaInfoFromProbe extracts the play-decision inputs from a probe result:
// the container and the primary (non-cover-art) video + first audio codec.
func mediaInfoFromProbe(res *probe.Result) MediaInfo {
	mi := MediaInfo{Container: res.Format.FormatName, Duration: res.Format.Duration.Seconds()}
	for _, s := range res.Streams {
		switch s.CodecType {
		case "video":
			if mi.VideoCodec == "" && !s.IsAttachedPic {
				mi.VideoCodec = s.CodecName
				mi.Height = s.Height
				mi.Profile, mi.HDR = s.Profile, s.HDRType
			}
		case "audio":
			if mi.AudioCodec == "" {
				mi.AudioCodec = s.CodecName
			}
			mi.Audio = append(mi.Audio, AudioTrack{
				Index: len(mi.Audio), Language: s.Language, Title: s.Title,
				Codec: s.CodecName, Channels: s.Channels, Default: s.IsDefault,
			})
		}
	}
	return mi
}
