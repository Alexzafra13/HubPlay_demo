package iptv

import (
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// countryPrefixRe: "ES: LA 1", "ES| LA 1". Solo en mayúsculas y pegado a dos
// puntos o barra: "TV - X" o "It: Capítulo" pueden ser el nombre.
var countryPrefixRe = regexp.MustCompile(`^\s*([A-Z]{2}|ESP|LAT|USA)\s*[:|]\s*`)

// DisplayChannelName es el nombre para enseñar: sin el país que ponen delante
// las listas de pago (se devuelve aparte) y entendiendo la calidad escrita en
// letra voladita ("ᴴᴰ"). Al importar se usa SanitizeChannelName: juntar ahí
// "ES: X" y "FR: X" borraría canales.
func DisplayChannelName(raw string) (name, quality, country string) {
	s := norm.NFKC.String(raw)
	if m := countryPrefixRe.FindStringSubmatch(s); m != nil && len(m[0]) < len(s) {
		country, s = m[1], s[len(m[0]):]
	}
	name, quality = SanitizeChannelName(s)
	return name, quality, country
}

// SanitizeChannelName limpia el nombre crudo del M3U para que el
// frontend tenga un display name presentable, y extrae la calidad
// para mostrarla como badge en lugar de mezclada con el nombre.
//
// Casos reales que dispara:
//
//	"ESPN HD [1080p]"             → ("ESPN HD", "FHD")
//	"Cinemax [geo-blocked]"       → ("Cinemax", "")
//	"Movistar Deportes [VIP] FHD" → ("Movistar Deportes", "FHD")
//	"DAZN 4K [HEVC]"              → ("DAZN", "UHD")
//	"Canal 24h SD"                → ("Canal 24h", "SD")
//	"AXN |ES|"                    → ("AXN", "")     ;; sufijos pipe
//	"★ Disney Channel ★"          → ("Disney Channel", "")
//
// Se respetan los nombres "limpios" — un canal llamado simplemente
// "ESPN" sale como ("ESPN", ""). El nombre original se preserva en
// `Channel.Name`; sólo el DTO de wire lleva la versión sanitizada,
// así que un futuro cambio en estas reglas no rompe la DB.
//
// La quality devuelta es la canónica para el badge:
//
//	"UHD" (4K, 2160p)
//	"FHD" (1080p, FullHD)
//	"HD"  (720p, HD a secas)
//	"SD"  (480p, SD)
//	""    (no detectada — el badge no se renderiza)
func SanitizeChannelName(raw string) (displayName, quality string) {
	if raw == "" {
		return "", ""
	}

	// 1. Detecta y captura el primer marcador de calidad encontrado.
	//    Probamos en orden de más específico a menos para que "2160p"
	//    no caiga en el matcher de "HD".
	q := detectQuality(raw)

	// 2. Quita todos los segmentos entre brackets [...] — quality tags,
	//    geo-blocked, VIP, codecs y demás ruido del M3U.
	//    Las expresiones regulares, solo si está su símbolo: son lo que más
	//    cuesta de mandar una lista de miles de canales.
	cleaned := raw
	if strings.Contains(cleaned, "[") {
		cleaned = bracketTagRe.ReplaceAllString(cleaned, " ")
	}

	// 3. Quita pipe-wrapped (|ES|, |LATINO|, |HD|) — convención común
	//    en M3U de español/latam.
	if strings.Contains(cleaned, "|") {
		cleaned = pipeTagRe.ReplaceAllString(cleaned, " ")
	}

	// 4. Quita parens con calidad/idioma (HD), (FHD), (4K), (ES), (LATINO).
	if strings.Contains(cleaned, "(") {
		cleaned = parenTagRe.ReplaceAllString(cleaned, " ")
	}

	// 5. Tokens de calidad sueltos al final del nombre ("ESPN HD").
	//    Sólo al final para evitar tocar nombres legítimos como
	//    "Studio 4K Network" donde "4K" forma parte del branding.
	cleaned = trailingQualityRe.ReplaceAllString(cleaned, "")

	// 6. Símbolos decorativos al principio o final (★ ▶ ● ⚽ etc.).
	cleaned = strings.Trim(cleaned, " \t-·•●★☆⚽▶◆◉►|")

	// 7. Colapsa whitespace múltiple en uno.
	cleaned = strings.Join(strings.Fields(cleaned), " ")

	if cleaned == "" {
		// Fallback paranoico: si la sanitización dejó la cadena vacía
		// (un canal llamado "[VIP]"), devolvemos el raw. Mejor enseñar
		// algo que un hueco.
		cleaned = strings.TrimSpace(raw)
	}

	return cleaned, q
}

var (
	bracketTagRe      = regexp.MustCompile(`\[[^\]]*\]`)
	pipeTagRe         = regexp.MustCompile(`\|[^|]+\|`)
	parenTagRe        = regexp.MustCompile(`(?i)\((hd|fhd|uhd|sd|4k|2160p?|1080p?|720p?|480p?|hevc|h\.?265|h\.?264|avc|es|en|latino|esp|cast|vip)\)`)
	trailingQualityRe = regexp.MustCompile(`(?i)\s+(hd|fhd|uhd|sd|4k|2160p?|1080p?|720p?|480p?|hevc|h\.?265|h\.?264|avc|vip|premium)\s*$`)
)

// detectQuality busca cualquier marcador de calidad reconocible en el
// nombre crudo y devuelve la etiqueta canónica del badge. Orden de
// preferencia (más específico primero, gana lo más alto de calidad).
func detectQuality(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "2160p") || strings.Contains(lower, "uhd") ||
		hasWord(lower, "4k"):
		return "UHD"
	case strings.Contains(lower, "1080p") || strings.Contains(lower, "fullhd") ||
		strings.Contains(lower, "full hd") || hasWord(lower, "fhd"):
		return "FHD"
	case strings.Contains(lower, "720p") || hasWord(lower, "hd"):
		return "HD"
	case strings.Contains(lower, "480p") || hasWord(lower, "sd"):
		return "SD"
	}
	return ""
}

// hasWord dice si token sale como palabra entera en s, ya en minúsculas: sin
// esto "Asia HDTV" contaría como HD. A mano y no con regexp porque se llama
// varias veces por canal y hay listas de miles.
func hasWord(s, token string) bool {
	for from := 0; ; {
		i := strings.Index(s[from:], token)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(token)
		if (start == 0 || !isAlnum(s[start-1])) && (end == len(s) || !isAlnum(s[end])) {
			return true
		}
		from = start + 1
	}
}

func isAlnum(b byte) bool { return 'a' <= b && b <= 'z' || '0' <= b && b <= '9' }
