package addons

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"hubplay/internal/imaging"
)

// Candidate: una fuente reproducible para la web. La URL real se queda
// en el servidor (puede llevar claves); la web solo ve la clave.
type Candidate struct {
	Key      string `json:"key"`
	Addon    string `json:"addon"`
	Label    string `json:"label"`
	WebReady bool   `json:"web_ready"`
	// Langs: idiomas de audio que dice el texto de la fuente (ISO 639-2,
	// "mul" = varios); la web pone primero las del idioma elegido.
	Langs []string `json:"langs"`
	// Torrent: se ve con el motor BitTorrent del servidor (tarda más en
	// arrancar que un enlace).
	Torrent bool `json:"torrent,omitempty"`
	// BingeGroup: la release (behaviorHints.bingeGroup). En el siguiente
	// episodio se prueba antes la de la misma: mismo idioma y calidad.
	BingeGroup string `json:"binge_group,omitempty"`
	// Quality: lo que dice su nombre (resolución, origen, códec, HDR,
	// audio, grupo); Release: ese nombre entero; AudioLangs: los idiomas
	// que confirma (Langs son todos los que cita, también subtítulos).
	Quality    *Quality `json:"quality,omitempty"`
	Release    string   `json:"release,omitempty"`
	AudioLangs []string `json:"audio_langs"`
	// Size: bytes, si se sabe (para elegir qué descargar).
	Size int64 `json:"size,omitempty"`
	// Seeders: pares que comparten el torrent, si se sabe.
	Seeders int `json:"seeders,omitempty"`

	seeders int // para ordenar los torrents (-1: no se sabe)
}

var ErrNoStream = errors.New("addon stream unknown")

// ErrHLS: la fuente es una lista .m3u8; se sirve con Service.HLS.
var ErrHLS = errors.New("addon stream is hls")

// ErrTorrent: la fuente es un torrent; se ve con el motor (Service.Torrent).
var ErrTorrent = errors.New("addon stream is a torrent")

// StreamsResult: las fuentes y, si no queda ninguna, por qué.
type StreamsResult struct {
	Candidates []Candidate `json:"candidates"`
	// Found: las que dieron los add-ons, sin repetir; 0 es que no tienen
	// el título (o no respondieron: Failed).
	Found int `json:"found"`
	// Dropped: las que no se ofrecen, por motivo (Drop*).
	Dropped map[string]int `json:"dropped"`
	// Failed: add-ons que no respondieron y por qué (los que limitan van
	// en Limited): no es lo mismo que no tener el título.
	Failed []FailedAddon `json:"failed"`
}

// Streams: las fuentes que se ofrecen (ver StreamsReport).
func (s *Service) Streams(ctx context.Context, typ, id string) ([]Candidate, error) {
	r, err := s.StreamsReport(ctx, typ, id, false)
	return r.Candidates, err
}

// StreamsReport pide /stream a todos los add-ons que lo sirven, a la vez,
// y devuelve las fuentes en orden: primero los enlaces, por add-on (el
// orden de Ajustes) y en el orden que da cada uno; luego los torrents,
// que tardan más en arrancar. Uno caído no tapa al resto. anyLang: sin
// el filtro de idiomas (la web lo pide a mano y luego /addons/play con
// any_lang, que no mira las pistas).
func (s *Service) StreamsReport(ctx context.Context, typ, id string, anyLang bool) (StreamsResult, error) {
	res := StreamsResult{Candidates: []Candidate{}, Dropped: map[string]int{}, Failed: []FailedAddon{}}
	addons, down, err := s.addonsReport(ctx)
	if err != nil {
		return res, err
	}
	res.Failed = append(res.Failed, down...)
	got := make([][]Stream, len(addons))
	failed := make([]string, len(addons)) // motivo, si no respondió
	var wg sync.WaitGroup
	for i, a := range addons {
		if !a.Manifest.Serves("stream", typ, id) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			st, err := s.addonStreams(ctx, a, typ, id, false)
			if err != nil {
				// Los que limitan ya los dice Limited (y su propio aviso).
				if !errors.Is(err, ErrRateLimited) && ctx.Err() == nil {
					failed[i] = failReason(err)
					s.mu.Lock()
					s.noteStreamFail(a.ManifestURL, err)
					s.mu.Unlock()
				}
				s.logger.Warn("fuentes sin responder", "addon", a.Manifest.Name, "host", addonHost(a),
					"type", typ, "id", id, "ms", time.Since(start).Milliseconds(), "motivo", failReason(err), "error", err)
				return
			}
			s.mu.Lock()
			s.noteOK(a.ManifestURL)
			s.mu.Unlock()
			s.logger.Info("fuentes del add-on", "addon", a.Manifest.Name, "host", addonHost(a),
				"type", typ, "id", id, "streams", len(st), "ms", time.Since(start).Milliseconds())
			got[i] = st
			s.noteKind(a.ManifestURL, st)
		}()
	}
	wg.Wait()
	for i, why := range failed {
		if why != "" {
			res.Failed = append(res.Failed, FailedAddon{Addon: addons[i].Manifest.Name, Reason: why})
		}
	}

	links, torrents := []Candidate{}, []Candidate{}
	seen, found := map[string]bool{}, map[string]bool{} // ofrecidas, vistas
	var langSamples []string
	s.mu.Lock()
	langs := slices.Clone(s.langs)
	s.mu.Unlock()
	// matches: por qué cuenta cada ofrecida como del idioma; si luego suena
	// en otro, el log dice qué marca engañó.
	var matches []string
	otherOK := false // alguna quitada por idioma se podría ver
	for i, list := range got {
		for _, st := range list {
			// El mismo enlace con otra etiqueta (u otro add-on) es la misma
			// fuente: se probaba varias veces la misma caída.
			sid := streamID(st)
			if seen[sid] {
				continue
			}
			first := !found[sid]
			found[sid] = true
			s.mu.Lock()
			why := s.dropReason(st, id, anyLang)
			s.mu.Unlock()
			if why == "" {
				seen[sid] = true
				key := s.registerStream(st)
				s.mu.Lock()
				if s.wrongLang[key] && !anyLang {
					why = DropWrongLang
				}
				if bad, ok := s.badSources[key]; ok && s.now().Sub(bad.at) < badSourceTTL {
					why = DropDead
				}
				s.mu.Unlock()
				if why == "" {
					c := Candidate{
						Key:      key,
						Addon:    addons[i].Manifest.Name,
						Label:    streamLabel(st),
						WebReady: st.BehaviorHints == nil || !st.BehaviorHints.NotWebReady,
						Langs:    streamLangs(st),
						Torrent:  st.Torrent(),
						seeders:  seeders(st),
					}
					if st.BehaviorHints != nil {
						c.BingeGroup = st.BehaviorHints.BingeGroup
					}
					c.Size = max(torrentSize(st), 0)
					c.Quality, c.Release, c.AudioLangs = streamQuality(st), streamRelease(st), audioLangs(st)
					c.Seeders = max(c.seeders, 0)
					if len(langs) > 0 && !anyLang {
						matches = append(matches, truncate(c.Label, 50)+" → "+langMatch(st, langs))
					}
					if c.Torrent {
						torrents = append(torrents, c)
					} else {
						links = append(links, c)
					}
					continue
				}
			}
			if !first {
				continue
			}
			if why == DropLanguage && !otherOK {
				s.mu.Lock()
				otherOK = s.dropReason(st, id, true) == ""
				s.mu.Unlock()
			}
			res.Dropped[why]++
			if why == DropLanguage && len(langSamples) < 3 {
				langSamples = append(langSamples, truncate(streamLabel(st), 80))
			}
		}
	}
	// Los torrents con más gente arrancan antes y no se quedan sin pares
	// a mitad (5 de 10 caían sin pares). Torrentio los da por calidad.
	slices.SortStableFunc(torrents, func(a, b Candidate) int { return b.seeders - a.seeders })
	res.Candidates = append(links, torrents...)
	res.Found = len(found)
	// Lo visto al abrir la ficha vale para la tarjeta ("otro idioma"). Un
	// "no hay nada" no se apunta: ocultar es cosa de la comprobación de
	// fondo, que lo exige dos veces.
	if len(langs) > 0 && !anyLang && (len(res.Candidates) > 0 || otherOK) {
		title := id
		if typ == "series" {
			title, _, _ = strings.Cut(id, ":") // el episodio vale por la serie
		}
		s.mu.Lock()
		s.noteAvail(typ+"|"+title, true, len(res.Candidates) > 0)
		s.mu.Unlock()
	}
	s.logger.Info("fuentes filtradas", "type", typ, "id", id, "found", res.Found,
		"offered", len(res.Candidates), "dropped", res.Dropped, "langs", langs,
		"any_lang", anyLang, "lang_samples", langSamples, "match", matches)
	return res, nil
}

// addonHost: solo el host; la ruta de un add-on configurable lleva su
// configuración (y la clave del debrid).
func addonHost(a Addon) string {
	if u, err := url.Parse(a.ManifestURL); err == nil {
		return u.Host
	}
	return ""
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// streamID: lo que identifica una fuente. Un torrent es su hash y el
// fichero (cada episodio de un pack es otra fuente).
func streamID(st Stream) string {
	if !st.Torrent() {
		return st.URL
	}
	idx := -1
	if st.FileIdx != nil {
		idx = *st.FileIdx
	}
	return "bt:" + strings.ToLower(st.InfoHash) + ":" + strconv.Itoa(idx)
}

// streamLabel: "name" suele ser la calidad ("1080p") y "title" el
// fichero con detalles en varias líneas; la primera línea basta.
func streamLabel(st Stream) string {
	parts := []string{}
	for _, p := range []string{st.Name, st.Title, st.Description} {
		if p = strings.TrimSpace(strings.SplitN(p, "\n", 2)[0]); p != "" {
			parts = append(parts, p)
		}
		if len(parts) == 2 {
			break
		}
	}
	return strings.Join(parts, " · ")
}

// Cada ficha abierta apunta sus fuentes; sin purga, un servidor que no
// se reinicia acumula todas las vistas. Lo que lleva streamsTTL sin
// usarse se olvida al llegar a streamsMax (una ficha abierta desde
// entonces vuelve a pedir la lista).
const (
	streamsMax = 5000
	streamsTTL = 6 * time.Hour
)

// badSourceTTL: una fuente que falló no se vuelve a probar en este rato
// (el reproductor la pedía varias veces seguidas, ~1 s cada una).
const badSourceTTL = 10 * time.Minute

type badSource struct {
	err error
	at  time.Time
}

type knownStream struct {
	st Stream
	at time.Time // última vez que se entregó o se usó
}

func (s *Service) registerStream(st Stream) string {
	sum := sha256.Sum256([]byte(streamID(st)))
	key := hex.EncodeToString(sum[:16])
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.streams) >= streamsMax {
		for k, e := range s.streams {
			if s.now().Sub(e.at) >= streamsTTL {
				delete(s.streams, k)
				delete(s.sources, k)
				delete(s.hls, k)
				delete(s.badSources, k)
				delete(s.wrongLang, k)
			}
		}
	}
	s.streams[key] = knownStream{st: st, at: s.now()}
	return key
}

// stream: la fuente de una clave, marcándola como usada. Con s.mu tomado.
func (s *Service) stream(key string) (Stream, bool) {
	e, ok := s.streams[key]
	if ok {
		e.at = s.now()
		s.streams[key] = e
	}
	return e.st, ok
}

// Source abre una fuente ya entregada por Streams para reproducirla.
func (s *Service) Source(ctx context.Context, key string) (*HTTPSource, error) {
	if !isKey(key) {
		return nil, ErrNoStream
	}
	s.mu.Lock()
	st, ok := s.stream(key)
	open := s.sources[key]
	hls := s.hls[key]
	bad, isBad := s.badSources[key]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNoStream
	}
	if st.Torrent() {
		return nil, ErrTorrent
	}
	if isBad && s.now().Sub(bad.at) < badSourceTTL {
		return nil, bad.err
	}
	if open != nil {
		return open, nil // cada salto de la web no repite la petición de prueba
	}
	if hls {
		return nil, ErrHLS
	}
	name := ""
	if st.BehaviorHints != nil {
		name = st.BehaviorHints.Filename
	}
	if name == "" {
		if u, err := url.Parse(st.URL); err == nil {
			name = path.Base(u.Path)
		}
	}
	if u, err := url.Parse(st.URL); err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".m3u8") {
		return nil, ErrHLS
	}
	src, err := openHTTPSource(ctx, s.httpClient, key, st.URL, name, st.requestHeaders())
	if errors.Is(err, ErrHLS) {
		s.mu.Lock()
		s.hls[key] = true
		s.mu.Unlock()
	}
	if err != nil {
		if !errors.Is(err, ErrHLS) && ctx.Err() == nil {
			s.mu.Lock()
			s.badSources[key] = badSource{err: err, at: s.now()}
			s.mu.Unlock()
		}
		return nil, err
	}
	s.mu.Lock()
	s.sources[key] = src
	s.mu.Unlock()
	return src, nil
}

// streamClient: sin timeout total (cortaría la película); la IP se
// valida al conectar, también tras redirecciones (mismo patrón que el
// proxy de IPTV).
func streamClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: %s", imaging.ErrUnsafeURL, address)
			}
			if ip := net.ParseIP(host); ip == nil || imaging.BlockedIP(ip) {
				return fmt.Errorf("%w: %s", imaging.ErrUnsafeURL, host)
			}
			return nil
		},
	}
	return &http.Client{Transport: userAgent{&http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   4,
		ForceAttemptHTTP2:     true,
	}}}
}

// userAgent pone el nuestro si el add-on no pidió otro (proxyHeaders):
// con el de Go las fuentes de Torrentio con debrid daban 403.
type userAgent struct{ next http.RoundTripper }

func (u userAgent) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") != "" {
		return u.next.RoundTrip(req)
	}
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", imaging.UserAgent)
	return u.next.RoundTrip(req)
}

// HTTPSource es una fuente remota vista como fichero: cada Reader lee
// por rangos HTTP. Cumple torrentstream.Playable para reutilizar su
// decisión directo/remux/recodificar y el HLS con ffmpeg.
type HTTPSource struct {
	key, rawURL, name string
	length            int64 // -1 si el origen no lo dice (sin rangos)
	client            *http.Client
	headers           map[string]string
	// sequential: el origen no admite rangos; Reader lee de corrido.
	sequential bool
	// final: adónde llevó la última petición. Con debrid, el enlace del
	// add-on tarda cerca de un segundo en redirigir, y un salto hacía diez.
	mu    sync.Mutex
	final string
}

// finalURL: la dirección directa si se conoce ("" si no hubo redirección).
func (h *HTTPSource) finalURL() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.final
}

func (h *HTTPSource) setFinal(u string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.final = u; u == h.rawURL {
		h.final = ""
	}
}

// Sequential: el origen no admite rangos (torrentstream.SequentialSource).
func (h *HTTPSource) Sequential() bool { return h.sequential }

// setHeaders pone las cabeceras del add-on. Range, Host y la compresión
// son nuestras: pisarlas rompería los saltos o el cuerpo.
func setHeaders(req *http.Request, h map[string]string) {
	for k, v := range h {
		switch http.CanonicalHeaderKey(k) {
		case "Range", "Host", "Accept-Encoding", "Connection", "Content-Length":
			continue
		}
		req.Header.Set(k, v)
	}
}

// hideURL: los errores de red llevan la URL, que puede llevar claves.
func hideURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// isPlaylist: el tipo de una lista HLS (con sus variantes de siempre).
func isPlaylist(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "mpegurl")
}

func openHTTPSource(ctx context.Context, client *http.Client, key, rawURL, name string, headers map[string]string) (*HTTPSource, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	setHeaders(req, headers)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fuente %s: %w", req.URL.Host, hideURL(err))
	}
	// Las primeras palabras de un error del origen dicen por qué (un 400
	// sin más no se podía investigar); de la URL solo el host: lleva claves.
	var snippet string
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 160))
		snippet = errorSnippet(b)
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 400 && isPlaceholderVideo(resp.Request.URL) {
		// El debrid no puede darla (aún bajándola, límite, cuenta...): el
		// aviso dice cuál.
		return nil, fmt.Errorf("fuente %s: vídeo de aviso %s", req.URL.Host, path.Base(resp.Request.URL.Path))
	}
	if resp.StatusCode < 400 && isPlaylist(resp.Header.Get("Content-Type")) {
		return nil, ErrHLS
	}
	if resp.StatusCode == http.StatusOK {
		// Sin rangos: se lee de corrido desde el principio (ffmpeg lo
		// reempaqueta a HLS) y no se puede saltar más allá de lo convertido.
		// Eran la mayoría de las fuentes que se descartaban.
		return &HTTPSource{key: key, rawURL: rawURL, name: name, length: resp.ContentLength,
			client: client, headers: headers, sequential: true, final: resp.Request.URL.String()}, nil
	}
	if resp.StatusCode != http.StatusPartialContent {
		if snippet != "" {
			return nil, fmt.Errorf("fuente %s: status %d: %s", req.URL.Host, resp.StatusCode, snippet)
		}
		return nil, fmt.Errorf("fuente %s: status %d", req.URL.Host, resp.StatusCode)
	}
	total := resp.Header.Get("Content-Range") // "bytes 0-0/12345"
	_, size, _ := strings.Cut(total, "/")
	n, err := strconv.ParseInt(size, 10, 64)
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("fuente: tamaño desconocido (%q)", total)
	}
	return &HTTPSource{key: key, rawURL: rawURL, name: name, length: n, client: client, headers: headers,
		final: resp.Request.URL.String()}, nil
}

// errorSnippet: el texto de un error del origen en una línea, sin
// caracteres raros (puede ser HTML o binario).
func errorSnippet(b []byte) string {
	out := make([]rune, 0, len(b))
	for _, r := range string(b) {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			out = append(out, ' ')
		case r >= ' ' && r != 0x7f && r != utf8.RuneError:
			out = append(out, r)
		}
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

func (h *HTTPSource) InfoHash() string { return h.key }
func (h *HTTPSource) FileName() string { return h.name }
func (h *HTTPSource) Length() int64    { return h.length }
func (h *HTTPSource) Touch()           {}

func (h *HTTPSource) Reader() io.ReadSeekCloser {
	if h.sequential {
		return &seqReader{src: h}
	}
	return &rangeReader{src: h}
}

// sourceIdle: sin un byte del origen en este rato, la conexión está
// muerta. Sin límite, la película se quedaba esperando para siempre.
var sourceIdle = 15 * time.Second

// sourceRetries y sourceBackoff: reconexiones seguidas sin recibir nada
// antes de dar la fuente por caída, y la espera (que crece) entre ellas.
const sourceRetries = 3

var sourceBackoff = time.Second

// sourceConn: la respuesta del origen, que se corta si deja de llegar.
// Solo cuenta el tiempo dentro de una lectura: en pausa nadie lee.
type sourceConn struct {
	body   io.ReadCloser
	cancel context.CancelFunc
}

// connect pide la fuente desde pos (-1: entera, sin rangos). Primero a la
// dirección directa; si ha caducado, por el enlace del add-on, que da otra.
func (h *HTTPSource) connect(pos int64) (*sourceConn, error) {
	if final := h.finalURL(); final != "" {
		if c, err := h.connectTo(final, pos); err == nil {
			return c, nil
		}
		h.setFinal("")
	}
	return h.connectTo(h.rawURL, pos)
}

func (h *HTTPSource) connectTo(target string, pos int64) (*sourceConn, error) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	setHeaders(req, h.headers)
	if raw, err := url.Parse(h.rawURL); err == nil && raw.Host != req.URL.Host {
		// Lo que hace Go al redirigir a otro servidor: no darle las claves.
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
	}
	want := http.StatusOK
	if pos >= 0 {
		want = http.StatusPartialContent
		req.Header.Set("Range", "bytes="+strconv.FormatInt(pos, 10)+"-")
	}
	idle := time.AfterFunc(sourceIdle, cancel)
	resp, err := h.client.Do(req)
	idle.Stop()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("fuente: %w", hideURL(err))
	}
	if resp.StatusCode != want {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("fuente: status %d", resp.StatusCode)
	}
	if isPlaceholderVideo(resp.Request.URL) {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("fuente: vídeo de aviso %s", path.Base(resp.Request.URL.Path))
	}
	h.setFinal(resp.Request.URL.String())
	return &sourceConn{body: resp.Body, cancel: cancel}, nil
}

func (c *sourceConn) Read(p []byte) (int, error) {
	idle := time.AfterFunc(sourceIdle, c.cancel)
	defer idle.Stop()
	return c.body.Read(p)
}

func (c *sourceConn) Close() error {
	defer c.cancel()
	return c.body.Close()
}

// seqReader lee una fuente sin rangos de corrido, desde el principio.
// Solo admite Seek a la posición actual (o al principio antes de leer):
// quien lo usa (el loopback del transmux) no salta.
type seqReader struct {
	src  *HTTPSource
	pos  int64
	body *sourceConn
}

func (r *seqReader) Read(p []byte) (int, error) {
	if r.body == nil {
		c, err := r.src.connect(-1)
		if err != nil {
			return 0, err
		}
		r.body = c
	}
	n, err := r.body.Read(p)
	r.pos += int64(n)
	return n, err
}

func (r *seqReader) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekCurrent && offset == 0 || whence == io.SeekStart && offset == r.pos {
		return r.pos, nil
	}
	return r.pos, errors.New("fuente sin rangos: no se puede saltar")
}

func (r *seqReader) Close() error {
	if r.body != nil {
		return r.body.Close()
	}
	return nil
}

// rangeReader abre una petición desde la posición actual y la reaprovecha
// mientras se lea seguido; un Seek la cierra. Si el origen corta o se
// calla, vuelve a pedirla donde iba: los enlaces debrid cortan a mitad y
// ffmpeg daba la película por acabada ahí.
type rangeReader struct {
	src   *HTTPSource
	pos   int64
	body  *sourceConn
	fails int // intentos seguidos sin recibir nada
}

func (r *rangeReader) Read(p []byte) (int, error) {
	if r.pos >= r.src.length {
		return 0, io.EOF
	}
	for {
		n, err := r.readOnce(p)
		r.pos += int64(n)
		if n > 0 {
			r.fails = 0
			return n, nil // si además hubo error, lo dirá la siguiente
		}
		if err == nil {
			return 0, nil
		}
		if r.fails++; r.fails > sourceRetries {
			return 0, err
		}
		time.Sleep(time.Duration(r.fails-1) * sourceBackoff)
	}
}

// readOnce lee de la conexión en curso, o abre una donde iba; con un
// error la suelta. El final antes de tiempo es un error.
func (r *rangeReader) readOnce(p []byte) (int, error) {
	if r.body == nil {
		c, err := r.src.connect(r.pos)
		if err != nil {
			return 0, err
		}
		r.body = c
	}
	n, err := r.body.Read(p)
	if err != nil {
		_ = r.body.Close()
		r.body = nil
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
	}
	return n, err
}

func (r *rangeReader) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = r.pos + offset
	case io.SeekEnd:
		abs = r.src.length + offset
	default:
		return 0, errors.New("seek: whence inválido")
	}
	if abs < 0 {
		return 0, errors.New("seek: posición negativa")
	}
	if abs != r.pos && r.body != nil {
		_ = r.body.Close()
		r.body = nil
	}
	r.pos = abs
	return abs, nil
}

func (r *rangeReader) Close() error {
	if r.body != nil {
		return r.body.Close()
	}
	return nil
}
