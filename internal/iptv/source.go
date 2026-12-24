package iptv

// Fuentes de canales que no son una lista M3U: cuentas Xtream Codes y
// sintonizadores HDHomeRun. Todas acaban en M3UChannel, así que el resto de
// la importación (filtros, numeración, guía) es el mismo.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// errNoChannels: sin canales no se importa: borraría los que hay, con sus
// favoritos.
var errNoChannels = errors.New("la fuente no devolvió ningún canal")

// errAllFiltered: lo mismo, pero porque los filtros los quitan todos.
var errAllFiltered = errors.New("los filtros (idioma, películas y series, adultos) no dejan ningún canal: no se ha cambiado nada, revisa el idioma de la biblioteca")

// errAllUnplayable: la lista solo trae canales que no se pueden ver.
var errAllUnplayable = errors.New("ningún canal de la lista se puede ver: usan rtmp, rtsp o udp, y solo valen los http")

// fetched: lo que sale de la fuente de una biblioteca.
type fetched struct {
	channels []*iptvmodel.Channel
	epgURL   string // la guía que anuncia la lista
	// unplayable: canales saltados por no ser http (rtmp, rtsp, udp).
	unplayable int
}

// fetchChannels baja los canales de la fuente de la biblioteca. La URL de la
// guía solo la anuncian las listas M3U.
func (s *Service) fetchChannels(ctx context.Context, lib *librarymodel.Library) (fetched, error) {
	var (
		chs []M3UChannel
		err error
	)
	switch {
	case lib.SourceType == librarymodel.SourceHDHomeRun:
		chs, err = s.fetchTuner(ctx, lib)
	case lib.SourceType == librarymodel.SourceXtream && lib.XtreamFormat == librarymodel.XtreamAPI:
		chs, err = s.fetchXtream(ctx, lib)
	default:
		return s.fetchAndParseM3U(ctx, lib.ID, lib)
	}
	if err != nil {
		return fetched{}, err
	}
	if len(chs) == 0 {
		return fetched{}, errNoChannels
	}

	langs := parseLanguageFilter(lib.LanguageFilter)
	kept := make([]M3UChannel, 0, len(chs))
	for _, ch := range chs {
		if containsAny(strings.ToLower(ch.GroupName), adultGroupTokens) || !MatchesLanguageFilter(ch, langs) {
			continue
		}
		kept = append(kept, ch)
	}
	if len(kept) == 0 {
		return fetched{}, errAllFiltered
	}
	s.logger.Info("IPTV source read", "library", lib.ID, "source", lib.SourceType,
		"channels", len(kept), "skipped", len(chs)-len(kept))
	return fetched{channels: toDBChannels(lib.ID, kept, time.Now())}, nil
}

func (s *Service) fetchJSON(ctx context.Context, rawURL string, tlsInsecure bool, dst any) error {
	body, err := s.fetchURL(ctx, rawURL, tlsInsecure)
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		return fmt.Errorf("%w (%s): %w", errNotJSON, redactURL(rawURL), err)
	}
	return nil
}

var errNotJSON = errors.New("la respuesta no es la esperada")

// ── Xtream Codes ──────────────────────────────────────────────────

func xtreamURL(lib *librarymodel.Library, file string, extra url.Values) string {
	q := url.Values{"username": {lib.SourceUsername}, "password": {lib.SourcePassword}}
	for k, v := range extra {
		q[k] = v
	}
	return lib.SourceURL + "/" + file + "?" + q.Encode()
}

// playlistURL es la lista M3U que se baja: la del admin o, en Xtream, la que
// genera el panel.
func playlistURL(lib *librarymodel.Library) string {
	if lib.SourceType == librarymodel.SourceXtream && lib.XtreamFormat == librarymodel.XtreamM3UPlus {
		return xtreamURL(lib, "get.php", url.Values{"type": {"m3u_plus"}, "output": {"m3u8"}})
	}
	if lib.M3UURL == "" {
		return lib.SourceURL
	}
	return lib.M3UURL
}

// ownGuideURL es la guía que trae la propia cuenta Xtream. No se guarda en
// la BD: lleva la contraseña y cambiaría con ella.
func ownGuideURL(lib *librarymodel.Library) string {
	if lib.SourceType != librarymodel.SourceXtream || lib.EPGURL != "" {
		return ""
	}
	return xtreamURL(lib, "xmltv.php", nil)
}

// LooseString admite texto, número o null: cada panel Xtream manda los
// mismos campos con un tipo distinto.
type LooseString string

func (l *LooseString) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch t := v.(type) {
	case string:
		*l = LooseString(strings.TrimSpace(t))
	case float64:
		*l = LooseString(strconv.FormatFloat(t, 'f', -1, 64))
	}
	return nil
}

// XtreamAPI pide una acción de la API de la cuenta (get_vod_streams…).
func (s *Service) XtreamAPI(ctx context.Context, lib *librarymodel.Library, action string, extra url.Values) (io.ReadCloser, error) {
	q := url.Values{"action": {action}}
	for k, v := range extra {
		q[k] = v
	}
	ctx = WithStreamHeaders(ctx, StreamHeaders{UserAgent: lib.SourceUserAgent})
	return s.fetchURL(ctx, xtreamURL(lib, "player_api.php", q), lib.TLSInsecure)
}

// XtreamFile es la dirección de una película o un episodio. Lleva la clave
// de la cuenta: no sale del servidor.
func XtreamFile(lib *librarymodel.Library, kind, id, ext string) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s.%s", lib.SourceURL, kind,
		url.PathEscape(lib.SourceUsername), url.PathEscape(lib.SourcePassword), url.PathEscape(id), url.PathEscape(ext))
}

// XtreamUserAgent: con el que se piden los ficheros, el mismo que la lista.
func XtreamUserAgent(lib *librarymodel.Library) string {
	if lib.SourceUserAgent != "" {
		return lib.SourceUserAgent
	}
	return browserUserAgent
}

type xtreamAccount struct {
	Auth           LooseString `json:"auth"`
	Status         LooseString `json:"status"`
	ExpDate        LooseString `json:"exp_date"` // unix; vacío = no caduca
	MaxConnections LooseString `json:"max_connections"`
	Formats        []string    `json:"allowed_output_formats"`
}

// errXtreamAccount: el servidor contesta, pero la cuenta no vale.
var errXtreamAccount = errors.New("cuenta Xtream no válida")

func (s *Service) xtreamAccount(ctx context.Context, lib *librarymodel.Library) (xtreamAccount, error) {
	var res struct {
		UserInfo xtreamAccount `json:"user_info"`
	}
	if err := s.fetchJSON(ctx, xtreamURL(lib, "player_api.php", nil), lib.TLSInsecure, &res); err != nil {
		return res.UserInfo, err
	}
	acc := res.UserInfo
	if acc.Auth != "1" {
		return acc, fmt.Errorf("%w: usuario o contraseña incorrectos", errXtreamAccount)
	}
	switch strings.ToLower(string(acc.Status)) {
	case "expired":
		return acc, fmt.Errorf("%w: está caducada", errXtreamAccount)
	case "banned", "disabled":
		return acc, fmt.Errorf("%w: el proveedor la ha bloqueado", errXtreamAccount)
	}
	return acc, nil
}

// streamExt: HLS se sirve tal cual; el .ts hay que reempaquetarlo con
// ffmpeg, así que solo si la cuenta no deja otra cosa.
func (a xtreamAccount) streamExt() string {
	for _, f := range a.Formats {
		if f == "m3u8" {
			return "m3u8"
		}
	}
	if len(a.Formats) == 0 {
		return "m3u8"
	}
	return "ts"
}

func (s *Service) fetchXtream(ctx context.Context, lib *librarymodel.Library) ([]M3UChannel, error) {
	acc, err := s.xtreamAccount(ctx, lib)
	if err != nil {
		return nil, err
	}
	var cats []struct {
		ID   LooseString `json:"category_id"`
		Name string      `json:"category_name"`
	}
	if err := s.fetchJSON(ctx, xtreamURL(lib, "player_api.php", url.Values{"action": {"get_live_categories"}}), lib.TLSInsecure, &cats); err != nil {
		return nil, err
	}
	groups := make(map[LooseString]string, len(cats))
	for _, c := range cats {
		groups[c.ID] = c.Name
	}
	var streams []struct {
		Num        LooseString `json:"num"`
		Name       string      `json:"name"`
		ID         LooseString `json:"stream_id"`
		Icon       LooseString `json:"stream_icon"`
		EPGID      LooseString `json:"epg_channel_id"`
		CategoryID LooseString `json:"category_id"`
	}
	if err := s.fetchJSON(ctx, xtreamURL(lib, "player_api.php", url.Values{"action": {"get_live_streams"}}), lib.TLSInsecure, &streams); err != nil {
		return nil, err
	}

	prefix := fmt.Sprintf("%s/live/%s/%s/", lib.SourceURL,
		url.PathEscape(lib.SourceUsername), url.PathEscape(lib.SourcePassword))
	ext := acc.streamExt()
	out := make([]M3UChannel, 0, len(streams))
	for _, st := range streams {
		num, _ := strconv.Atoi(string(st.Num))
		out = append(out, M3UChannel{
			Name:      strings.TrimSpace(st.Name),
			Number:    num,
			GroupName: groups[st.CategoryID],
			LogoURL:   string(st.Icon),
			StreamURL: prefix + string(st.ID) + "." + ext,
			TvgID:     string(st.EPGID),
		})
	}
	return out, nil
}

// ── HDHomeRun ─────────────────────────────────────────────────────

func (s *Service) fetchTuner(ctx context.Context, lib *librarymodel.Library) ([]M3UChannel, error) {
	var lineup []struct {
		Number LooseString `json:"GuideNumber"`
		Name   string      `json:"GuideName"`
		URL    string      `json:"URL"`
		DRM    LooseString `json:"DRM"`
	}
	if err := s.fetchJSON(ctx, lib.SourceURL+"/lineup.json", lib.TLSInsecure, &lineup); err != nil {
		return nil, err
	}
	out := make([]M3UChannel, 0, len(lineup))
	for _, e := range lineup {
		// Los protegidos solo los abren los aparatos con licencia.
		if e.DRM == "1" || !isValidStreamURL(e.URL) {
			continue
		}
		// "5.1" no cabe en un número de canal: se numera por orden.
		num, _ := strconv.Atoi(string(e.Number))
		out = append(out, M3UChannel{Name: strings.TrimSpace(e.Name), Number: num, StreamURL: e.URL})
	}
	return out, nil
}

// probeable: un sintonizador tiene 2-4 receptores y una cuenta Xtream suele
// dejar una sola conexión; comprobar sus canales las ocuparía todas,
// cortaría a quien esté viendo la tele y los daría por caídos. "get.php" es
// la lista de una cuenta Xtream puesta como M3U normal.
func probeable(lib *librarymodel.Library) bool {
	switch lib.SourceType {
	case librarymodel.SourceHDHomeRun, librarymodel.SourceXtream:
		return false
	}
	u, err := url.Parse(lib.M3UURL)
	return err != nil || !strings.HasSuffix(u.Path, "/get.php")
}

// IsTunerURL dice si la URL es del sintonizador que el admin puso en la
// biblioteca de ese canal. Esos aparatos están siempre en la LAN, que por
// defecto está cerrada para las listas IPTV.
func (s *Service) IsTunerURL(ctx context.Context, channelID, rawURL string) bool {
	ch, err := s.channels.GetByID(ctx, channelID)
	if err != nil {
		return false
	}
	lib, err := s.libraries.GetByID(ctx, ch.LibraryID)
	if err != nil || lib.SourceType != librarymodel.SourceHDHomeRun {
		return false
	}
	stream, err1 := url.Parse(rawURL)
	tuner, err2 := url.Parse(lib.SourceURL)
	if err1 != nil || err2 != nil {
		return false
	}
	if stream.Hostname() == tuner.Hostname() {
		return true
	}
	// Alta por nombre (hdhomerun.local): el aparato da las URLs con su IP.
	addrs, _ := net.DefaultResolver.LookupHost(ctx, tuner.Hostname())
	for _, a := range addrs {
		if a == stream.Hostname() {
			return true
		}
	}
	return false
}

// ── Probar conexión ───────────────────────────────────────────────

// PreflightSource prueba la fuente antes de guardarla. Al editar, lib.ID
// sirve para usar la contraseña guardada si no se escribió otra.
func (s *Service) PreflightSource(ctx context.Context, lib *librarymodel.Library) PreflightResult {
	if lib.SourceType == librarymodel.SourceXtream && lib.SourcePassword == "" && lib.ID != "" {
		saved, err := s.libraries.GetByID(ctx, lib.ID)
		if err != nil {
			return PreflightResult{Status: PreflightUnknown, Message: "No se encontró la biblioteca."}
		}
		lib.SourcePassword = saved.SourcePassword
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, preflightBudget)
	defer cancel()

	ctx = WithStreamHeaders(ctx, StreamHeaders{UserAgent: lib.SourceUserAgent})

	var msg string
	var err error
	switch {
	case lib.SourceType == librarymodel.SourceHDHomeRun:
		var chs []M3UChannel
		chs, err = s.fetchTuner(ctx, lib)
		msg = fmt.Sprintf("Sintonizador encontrado: %d canales.", len(chs))
		if err == nil && len(chs) == 0 {
			return PreflightResult{
				Status:    PreflightEmpty,
				Message:   "El sintonizador responde pero no tiene canales. Haz una búsqueda de canales en él.",
				ElapsedMS: time.Since(start).Milliseconds(),
			}
		}
	case lib.SourceType == librarymodel.SourceXtream && lib.XtreamFormat == librarymodel.XtreamAPI:
		var acc xtreamAccount
		acc, err = s.xtreamAccount(ctx, lib)
		msg = acc.summary()
	default:
		return s.PreflightCheck(ctx, playlistURL(lib), lib.TLSInsecure)
	}
	if err == nil {
		return PreflightResult{Status: PreflightOK, Message: msg, ElapsedMS: time.Since(start).Milliseconds()}
	}
	res := classifyPreflightError(err, time.Since(start))
	var status statusError
	if errors.As(err, &status) {
		res.HTTPStatus = int(status)
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		res.Status = PreflightAuth
		res.Message = fmt.Sprintf("El servidor rechazó las credenciales (HTTP %d).", int(status))
	case status == http.StatusNotFound:
		res.Status, res.Message = PreflightNotFound, "El servidor devolvió 404. Revisa la dirección y el puerto."
	case errors.Is(err, errXtreamAccount):
		res.Status, res.Message = PreflightAuth, strings.Replace(err.Error(), "cuenta", "Cuenta", 1)+"."
	case errors.Is(err, errNotJSON):
		res.Status = PreflightHTML
		res.Message = "El servidor responde, pero no como un HDHomeRun. Revisa la dirección y el puerto."
		if lib.SourceType == librarymodel.SourceXtream {
			res.Message = "El servidor responde, pero no como un panel Xtream. Revisa la dirección y el puerto, o prueba con la lista m3u_plus."
		}
	}
	return res
}

func (a xtreamAccount) summary() string {
	out := "Cuenta activa."
	if exp, err := strconv.ParseInt(string(a.ExpDate), 10, 64); err == nil && exp > 0 {
		out += " Caduca el " + time.Unix(exp, 0).Format("02/01/2006") + "."
	}
	if a.MaxConnections != "" && a.MaxConnections != "0" {
		out += " Conexiones a la vez: " + string(a.MaxConnections) + "."
	}
	return out
}
