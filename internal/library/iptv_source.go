package library

import (
	"net/url"
	"path"
	"strings"

	librarymodel "hubplay/internal/library/model"
)

// SourceFields son los datos de la fuente IPTV que no son la URL M3U ni la
// guía (esas van aparte, son anteriores a los tipos).
type SourceFields struct {
	SourceType   string `json:"source_type,omitempty"` // m3u (por defecto), m3u_file, xtream, hdhomerun
	BaseURL      string `json:"base_url,omitempty"`    // xtream
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
	XtreamFormat string `json:"xtream_format,omitempty"` // api (por defecto) o m3u_plus
	TunerURL     string `json:"tuner_url,omitempty"`     // hdhomerun
	UserAgent    string `json:"user_agent,omitempty"`
	// XtreamVOD: también las películas y series de la cuenta; nil = sí.
	XtreamVOD *bool `json:"xtream_vod,omitempty"`
}

// ApplyTo copia los campos en la biblioteca y deja solo los de su tipo: al
// cambiar de tipo no se quedan credenciales del anterior.
func (f SourceFields) ApplyTo(lib *librarymodel.Library) {
	lib.SourceType = f.SourceType
	lib.SourceURL = ""
	lib.SourceUsername = ""
	lib.SourcePassword = ""
	lib.XtreamFormat = ""
	lib.SourceUserAgent = strings.TrimSpace(f.UserAgent)
	lib.XtreamVOD = f.XtreamVOD == nil || *f.XtreamVOD
	switch f.SourceType {
	case librarymodel.SourceXtream:
		lib.M3UURL = ""
		lib.SourceURL = serverURL(f.BaseURL)
		lib.SourceUsername = strings.TrimSpace(f.Username)
		lib.SourcePassword = strings.TrimSpace(f.Password)
		lib.XtreamFormat = f.XtreamFormat
		if lib.XtreamFormat == "" {
			lib.XtreamFormat = librarymodel.XtreamAPI
		}
	case librarymodel.SourceHDHomeRun:
		lib.M3UURL = ""
		lib.SourceURL = serverURL(f.TunerURL)
		lib.SourceUserAgent = ""
	case librarymodel.SourceM3UFile:
		lib.M3UURL = ""
	case "":
		lib.SourceType = librarymodel.SourceM3U
	}
}

// SourceUpdate: lo mismo para editar; nil = no tocar. La contraseña vacía
// también es "no tocar", porque la API nunca la devuelve.
type SourceUpdate struct {
	SourceType   *string `json:"source_type,omitempty"`
	BaseURL      *string `json:"base_url,omitempty"`
	Username     *string `json:"username,omitempty"`
	Password     *string `json:"password,omitempty"`
	XtreamFormat *string `json:"xtream_format,omitempty"`
	TunerURL     *string `json:"tuner_url,omitempty"`
	UserAgent    *string `json:"user_agent,omitempty"`
	XtreamVOD    *bool   `json:"xtream_vod,omitempty"`
}

func (u SourceUpdate) empty() bool { return u == SourceUpdate{} }

// merge parte de lo guardado y pone encima lo que venga.
func (u SourceUpdate) merge(lib *librarymodel.Library) SourceFields {
	f := SourceFields{
		SourceType:   lib.SourceType,
		Username:     lib.SourceUsername,
		Password:     lib.SourcePassword,
		XtreamFormat: lib.XtreamFormat,
		UserAgent:    lib.SourceUserAgent,
		XtreamVOD:    &lib.XtreamVOD,
	}
	if u.XtreamVOD != nil {
		f.XtreamVOD = u.XtreamVOD
	}
	switch lib.SourceType {
	case librarymodel.SourceXtream:
		f.BaseURL = lib.SourceURL
	case librarymodel.SourceHDHomeRun:
		f.TunerURL = lib.SourceURL
	}
	for _, p := range []struct {
		dst *string
		src *string
	}{
		{&f.SourceType, u.SourceType}, {&f.BaseURL, u.BaseURL}, {&f.Username, u.Username},
		{&f.XtreamFormat, u.XtreamFormat}, {&f.TunerURL, u.TunerURL},
		{&f.UserAgent, u.UserAgent},
	} {
		if p.src != nil {
			*p.dst = *p.src
		}
	}
	if u.Password != nil && *u.Password != "" {
		f.Password = *u.Password
	}
	return f
}

// serverURL deja la raíz del servidor: mucha gente pega la dirección entera
// (…/get.php?username=…, …/lineup.json) y la clave acabaría en la URL.
func serverURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery, u.Fragment = "", ""
	switch path.Base(u.Path) {
	case "get.php", "player_api.php", "xmltv.php", "lineup.json", "discover.json":
		u.Path = path.Dir(u.Path)
	}
	return strings.TrimRight(u.String(), "/")
}

// validateSource comprueba los datos de la fuente según su tipo.
func validateSource(lib *librarymodel.Library, fields map[string]string) {
	const badURL = "must be a valid http:// or https:// URL"
	// Un salto de línea dejaría meter otras cabeceras en la petición.
	if strings.ContainsAny(lib.SourceUserAgent, "\r\n") {
		fields["user_agent"] = "must be a single line"
	}
	switch lib.SourceType {
	case librarymodel.SourceM3UFile:
		// El archivo se sube después, en su propia petición.
	case librarymodel.SourceM3U:
		if lib.M3UURL == "" {
			fields["m3u_url"] = "is required for livetv libraries"
		} else if !validateHTTPURL(lib.M3UURL) {
			fields["m3u_url"] = badURL
		}
	case librarymodel.SourceXtream:
		if !validateHTTPURL(lib.SourceURL) {
			fields["base_url"] = badURL
		}
		if lib.SourceUsername == "" {
			fields["username"] = "is required"
		}
		if lib.SourcePassword == "" {
			fields["password"] = "is required"
		}
		if lib.XtreamFormat != librarymodel.XtreamAPI && lib.XtreamFormat != librarymodel.XtreamM3UPlus {
			fields["xtream_format"] = "must be api or m3u_plus"
		}
	case librarymodel.SourceHDHomeRun:
		if !validateHTTPURL(lib.SourceURL) {
			fields["tuner_url"] = badURL
		}
	default:
		fields["source_type"] = "must be m3u, m3u_file, xtream or hdhomerun"
	}
}
