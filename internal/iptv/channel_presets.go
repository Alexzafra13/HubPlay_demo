package iptv

// Presets de "orden estándar" de canales por país.
//
// Una playlist M3U pública (iptv-org, TDTChannels...) casi nunca trae
// número de canal (tvg-chno), así que el orden por defecto es el de la
// lista: alfabético o por región. Un preset reproduce la numeración que
// la gente tiene en la tele de su país (en España, La 1 en el 1, La 2 en
// el 2, Antena 3 en el 3...).
//
// Cada preset es una lista de huecos (número + alias). Los alias se
// comparan contra una clave normalizada del nombre y del tvg-id del
// canal (ver channelMatchKeys), así que el mismo preset funciona con
// "La 1 (1080p) [Geo-blocked]"/"La1.es@SD" (iptv-org) y con
// "La 1"/"La1.TV" (TDTChannels) sin tocar nada.
//
// Añadir un país = añadir una entrada a channelOrderPresets. Los
// huecos que la playlist no tiene simplemente se quedan vacíos.

import (
	"strings"
	"unicode"
)

// ChannelOrderPreset is a country's conventional channel numbering.
type ChannelOrderPreset struct {
	Code  string
	Name  string
	Slots []ChannelPresetSlot
}

// ChannelPresetSlot is one dial position. Aliases are match keys
// (lower-case ASCII letters and digits only, see normalizeMatchKey).
// When several channels in the playlist match a slot, the one that
// appears first in the current order wins; the rest go after the
// preset block with everything else.
type ChannelPresetSlot struct {
	Number  int
	Label   string
	Aliases []string
}

var channelOrderPresets = []ChannelOrderPreset{
	{
		Code: "es", Name: "España (TDT)",
		Slots: []ChannelPresetSlot{
			{1, "La 1", []string{"la1", "tve1", "la1tve"}},
			{2, "La 2", []string{"la2", "tve2", "la2tve"}},
			{3, "Antena 3", []string{"antena3"}},
			{4, "Cuatro", []string{"cuatro"}},
			{5, "Telecinco", []string{"telecinco", "tele5"}},
			{6, "laSexta", []string{"lasexta", "sexta"}},
			// Hueco 7: la autonómica. Se elige la que aparezca antes en
			// la lista; si la playlist trae varias, el admin la cambia a
			// mano en el panel.
			{7, "Autonómica", []string{
				"telemadrid", "tv3", "tv3cat", "canalsur", "canalsurandalucia",
				"apunt", "etb1", "etb2", "tvg", "tvgalicia", "cmm", "cmmtv",
				"aragontv", "televisioncanaria", "ib3", "7rm", "la7",
				"tpa", "tpa7", "rtpa", "canalextremadura", "navarratelevision",
			}},
			{8, "24h", []string{"24h", "24horas", "canal24horas"}},
			{9, "Clan", []string{"clan", "clantve"}},
			{10, "Teledeporte", []string{"teledeporte", "tdp"}},
			{11, "Neox", []string{"neox"}},
			{12, "Nova", []string{"nova"}},
			{13, "Mega", []string{"mega"}},
			{14, "Atreseries", []string{"atreseries"}},
			{15, "FDF", []string{"fdf", "factoriadeficcion"}},
			{16, "Energy", []string{"energy"}},
			{17, "Divinity", []string{"divinity"}},
			{18, "Be Mad", []string{"bemad"}},
			{19, "Boing", []string{"boing"}},
			{20, "Trece", []string{"trece", "13", "13tv"}},
			{21, "DMAX", []string{"dmax"}},
			{22, "DKISS", []string{"dkiss"}},
			{23, "Ten", []string{"ten", "tentv"}},
			{24, "Paramount Network", []string{"paramountnetwork", "paramountchannel"}},
			{25, "Gol Play", []string{"golplay", "gol", "goltv"}},
			{26, "Real Madrid TV", []string{"realmadridtv", "rmtv"}},
		},
	},
	{
		Code: "pt", Name: "Portugal (TDT)",
		Slots: []ChannelPresetSlot{
			{1, "RTP1", []string{"rtp1"}},
			{2, "RTP2", []string{"rtp2"}},
			{3, "SIC", []string{"sic"}},
			{4, "TVI", []string{"tvi"}},
			{5, "RTP3", []string{"rtp3"}},
			{6, "RTP Memória", []string{"rtpmemoria"}},
		},
	},
	{
		Code: "it", Name: "Italia (DTT)",
		Slots: []ChannelPresetSlot{
			{1, "Rai 1", []string{"rai1"}},
			{2, "Rai 2", []string{"rai2"}},
			{3, "Rai 3", []string{"rai3"}},
			{4, "Rete 4", []string{"rete4"}},
			{5, "Canale 5", []string{"canale5"}},
			{6, "Italia 1", []string{"italia1"}},
			{7, "La7", []string{"la7"}},
			{8, "TV8", []string{"tv8"}},
			{9, "Nove", []string{"nove", "nove9"}},
		},
	},
	{
		Code: "fr", Name: "France (TNT)",
		Slots: []ChannelPresetSlot{
			{1, "TF1", []string{"tf1"}},
			{2, "France 2", []string{"france2"}},
			{3, "France 3", []string{"france3"}},
			{4, "Canal+", []string{"canal", "canalplus"}},
			{5, "France 5", []string{"france5"}},
			{6, "M6", []string{"m6"}},
			{7, "Arte", []string{"arte"}},
			{9, "W9", []string{"w9"}},
			{10, "TMC", []string{"tmc"}},
			{11, "TFX", []string{"tfx"}},
		},
	},
	{
		Code: "gb", Name: "United Kingdom (Freeview)",
		Slots: []ChannelPresetSlot{
			{1, "BBC One", []string{"bbcone", "bbc1"}},
			{2, "BBC Two", []string{"bbctwo", "bbc2"}},
			{3, "ITV1", []string{"itv1", "itv"}},
			{4, "Channel 4", []string{"channel4"}},
			{5, "Channel 5", []string{"channel5"}},
			{6, "ITV2", []string{"itv2"}},
			{7, "BBC Three", []string{"bbcthree", "bbc3"}},
		},
	},
}

// ChannelOrderPresets returns the built-in presets.
func ChannelOrderPresets() []ChannelOrderPreset { return channelOrderPresets }

// findChannelOrderPreset returns the preset with the given code.
func findChannelOrderPreset(code string) (ChannelOrderPreset, bool) {
	code = strings.ToLower(strings.TrimSpace(code))
	for _, p := range channelOrderPresets {
		if p.Code == code {
			return p, true
		}
	}
	return ChannelOrderPreset{}, false
}

// qualityTokens are trailing words that describe the feed, not the
// channel ("Antena 3 HD", "Clan GEO"). Stripped before matching.
var qualityTokens = map[string]bool{
	"hd": true, "sd": true, "fhd": true, "uhd": true, "4k": true,
	"geo": true, "1080p": true, "720p": true, "576p": true, "480p": true,
}

var accentFolder = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ñ", "n", "ç", "c",
)

// normalizeMatchKey turns a display name into a comparable key:
// lower-case, accents folded, bracketed annotations ("(1080p)",
// "[Geo-blocked]", "(Spain)") dropped, trailing quality words dropped,
// and every non-alphanumeric character removed. "La 1 (1080p)
// [Geo-blocked]" -> "la1", "laSexta HD" -> "lasexta".
func normalizeMatchKey(name string) string {
	s := accentFolder.Replace(strings.ToLower(name))
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[':
			depth++
			b.WriteRune(' ')
			continue
		case ')', ']':
			if depth > 0 {
				depth--
			}
			b.WriteRune(' ')
			continue
		}
		if depth > 0 {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	words := strings.Fields(b.String())
	for len(words) > 1 && qualityTokens[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, "")
}

// tvgMatchKey reduces a tvg-id to the same key space: drop the iptv-org
// feed suffix ("@SD") and the trailing country/TLD part (".es", ".TV"),
// then normalise. "La1.es@SD" -> "la1", "24Horas.TV" -> "24horas".
func tvgMatchKey(tvgID string) string {
	s := strings.TrimSpace(tvgID)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '@'); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '.'); i > 0 {
		s = s[:i]
	}
	return normalizeMatchKey(s)
}

// channelMatchKeys returns the distinct non-empty keys a channel can be
// matched by.
func channelMatchKeys(name, tvgID string) []string {
	n, t := normalizeMatchKey(name), tvgMatchKey(tvgID)
	switch {
	case n == "" && t == "":
		return nil
	case n == "" || n == t:
		return []string{t}
	case t == "":
		return []string{n}
	}
	return []string{n, t}
}
