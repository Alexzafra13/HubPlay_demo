package iptv

import (
	"slices"
	"strings"
)

// PublicCountry represents a country with available public IPTV channels.
type PublicCountry struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Flag string `json:"flag"`
}

// PublicSource es una lista pública de canales para un país, con las
// guías del catálogo que se le enganchan al importarla.
type PublicSource struct {
	ID          string
	Name        string
	Description string
	M3UURL      string
	EPGCatalog  []string // ids de publicEPGSources
	// Keep, si no es nil, decide qué canales de la lista se importan.
	Keep func(M3UChannel) bool
	// OrderPreset numera la lista al importarla como la tele de ese país.
	OrderPreset string
	// FirstNumber abre un tramo de números para que varias listas del mismo
	// país no compartan ninguno (0 = desde el 1).
	FirstNumber int
}

// Sources devuelve las listas del país; la primera es la de por defecto. Con
// varias puestas a la vez, salen en este orden y un canal repetido se queda
// en la primera que lo tenga (public_lineup.go).
// España usa TDTChannels: medido el 2026-12-11, 328 canales que responden
// frente a 214 de iptv-org, solo emisiones oficiales y guía con sus mismos
// ids (casi el doble de canales con guía). iptv-org queda de alternativa:
// trae temáticos que TDTChannels no tiene.
func (c PublicCountry) Sources() []PublicSource {
	iptvOrg := PublicSource{
		ID:          "iptv-org",
		Name:        "iptv-org",
		Description: "Lista pública mundial de iptv-org.",
		M3UURL:      "https://iptv-org.github.io/iptv/countries/" + c.Code + ".m3u",
	}
	if c.Code == "es" {
		tdt := PublicSource{
			ID:          "tdtchannels",
			Name:        "TDTChannels",
			Description: "Emisiones oficiales de España (nacionales, autonómicas y locales) con su guía.",
			M3UURL:      "https://www.tdtchannels.com/lists/tv.m3u8",
			// Solo su guía: casa por id con sus canales y no se mezcla
			// con otra (davidmuma añadía 5 canales de 515).
			EPGCatalog:  []string{"tdtchannels"},
			Keep:        tdtSpainOnly,
			OrderPreset: "es",
		}
		pluto := PublicSource{
			ID:          "plutotv",
			Name:        "Pluto TV",
			Description: "Series, cine, anime e infantil gratis con anuncios. Solo canales en español. Lista no oficial.",
			M3UURL:      fastPlaylists + "plutotv_es.m3u",
			EPGCatalog:  []string{"plutotv-es"},
			Keep:        dropNames(plutoOtherLanguages),
			FirstNumber: 1000,
		}
		samsung := PublicSource{
			ID:          "samsungtvplus",
			Name:        "Samsung TV Plus",
			Description: "Cine, series y documentales gratis con anuncios, con los de Rakuten TV y Runtime. Solo canales en español y sin los de la TDT. Lista no oficial.",
			M3UURL:      fastPlaylists + "samsungtvplus_es.m3u",
			EPGCatalog:  []string{"samsungtvplus-es"},
			Keep:        dropNames(samsungOtherLanguagesOrTDT),
			FirstNumber: 4000, // ya vienen del 4001 en adelante
		}
		iptvOrg.EPGCatalog = []string{"davidmuma-guiatv"}
		return []PublicSource{tdt, pluto, samsung, iptvOrg}
	}
	return []PublicSource{iptvOrg}
}

// tdtInternationalGroups son los grupos que TDTChannels clasifica como
// internacionales (su tv.json los pone fuera de "Spain"): canales de Chile,
// EE. UU., Italia… El importador de España no los quiere.
var tdtInternationalGroups = map[string]bool{
	"Int. Europa": true, "Int. América": true, "Int. Asia": true,
	"Int. África": true, "Int. Otros": true, "Deportivos Int.": true,
	"Musicales": true, "Religiosos": true,
}

// tdtSpainOnly deja fuera lo internacional salvo lo que se llama "… España"
// (Sol Música España, Cetelmon TV España: TDTChannels los mete en
// Musicales y Religiosos, que son internacionales).
func tdtSpainOnly(ch M3UChannel) bool {
	return !tdtInternationalGroups[ch.GroupName] || strings.Contains(ch.Name, "España")
}

// fastPlaylists publica a diario las listas de las plataformas gratis con
// anuncios. La de Plex se deja fuera: sus URLs llevan el token de otra
// persona y casi todo está en inglés.
const fastPlaylists = "https://raw.githubusercontent.com/BuddyChewChew/app-m3u-generator/main/playlists/"

// Estas listas no dicen el idioma. Lo que no está en español se sacó
// mirando en qué idioma viene la guía de cada canal (2026-12-23); un canal
// nuevo en otro idioma entrará hasta que se apunte aquí.
var plutoOtherLanguages = []string{
	"CBS News 24/7", "CNN Headlines International", "FIFA+", "FailArmy",
	"MODUS Super Series Darts", "NFL Channel", "Pluto TV Snooker 900",
	"Rally TV", "South Park Versión Original",
}

var samsungOtherLanguagesOrTDT = []string{
	"Action Movie Channel", "Al Jazeera", "Bloomberg TV+", "CJ ENM K-POP",
	"CNBC", "CNN Headlines International", "Christmas Vibes", "Concerto",
	"Cool Summer Channel", "Cozy Vibes", "DFB Play TV", "Deluxe Lounge HD",
	"Dhar Mann TV", "ELEVN", "FailArmy", "Fireplace Vibes",
	"H2O & Friends", "Holiday Fireplace Vibes", "INTER 24/7",
	"Island Vibes", "Just For Laughs", "Manchester City", "Metal.Rocks",
	"NEW KPOP", "Ocean Vibes", "People Are Awesome", "Rainy Day Vibes",
	"Rally.TV FAST+", "SMTOWN", "Sky News International", "Space Live",
	"Storm Vibes", "Tennis Channel", "Tennis+", "The Pet Collective",
	"Trace Urban", "WaterBear", "Winter Vibes",
	// Ya los trae TDTChannels, de su emisión oficial.
	"24H", "Canal Sur Andalucía", "Clan", "La 1", "La 2", "Teledeporte",
	"Telemadrid",
}

func dropNames(names []string) func(M3UChannel) bool {
	return func(ch M3UChannel) bool { return !slices.Contains(names, ch.Name) }
}

// publicList es una lista pública y su puesto entre las de su país; el valor
// cero es una lista que no es pública.
type publicList struct {
	source  PublicSource
	country string
	rank    int
	// siblings: el país tiene más listas.
	siblings bool
}

// findPublicList va por URL porque la biblioteca solo guarda la URL del M3U, y
// así el filtro y los números se aplican también en cada actualización.
func findPublicList(m3uURL string) publicList {
	for _, c := range PublicCountries() {
		sources := c.Sources()
		for i, s := range sources {
			if s.M3UURL == m3uURL {
				return publicList{source: s, country: c.Code, rank: i, siblings: len(sources) > 1}
			}
		}
	}
	return publicList{}
}

// FindSource busca una lista del país; id vacío = la de por defecto.
func (c PublicCountry) FindSource(id string) (PublicSource, bool) {
	sources := c.Sources()
	if id == "" {
		return sources[0], true
	}
	for _, s := range sources {
		if s.ID == id {
			return s, true
		}
	}
	return PublicSource{}, false
}

// PublicCountries returns the list of countries with known public IPTV streams.
func PublicCountries() []PublicCountry {
	return []PublicCountry{
		{Code: "ar", Name: "Argentina", Flag: "AR"},
		{Code: "au", Name: "Australia", Flag: "AU"},
		{Code: "at", Name: "Austria", Flag: "AT"},
		{Code: "be", Name: "Belgium", Flag: "BE"},
		{Code: "bo", Name: "Bolivia", Flag: "BO"},
		{Code: "br", Name: "Brazil", Flag: "BR"},
		{Code: "ca", Name: "Canada", Flag: "CA"},
		{Code: "cl", Name: "Chile", Flag: "CL"},
		{Code: "cn", Name: "China", Flag: "CN"},
		{Code: "co", Name: "Colombia", Flag: "CO"},
		{Code: "cr", Name: "Costa Rica", Flag: "CR"},
		{Code: "cu", Name: "Cuba", Flag: "CU"},
		{Code: "cz", Name: "Czech Republic", Flag: "CZ"},
		{Code: "dk", Name: "Denmark", Flag: "DK"},
		{Code: "do", Name: "Dominican Republic", Flag: "DO"},
		{Code: "ec", Name: "Ecuador", Flag: "EC"},
		{Code: "eg", Name: "Egypt", Flag: "EG"},
		{Code: "sv", Name: "El Salvador", Flag: "SV"},
		{Code: "fi", Name: "Finland", Flag: "FI"},
		{Code: "fr", Name: "France", Flag: "FR"},
		{Code: "de", Name: "Germany", Flag: "DE"},
		{Code: "gr", Name: "Greece", Flag: "GR"},
		{Code: "gt", Name: "Guatemala", Flag: "GT"},
		{Code: "hn", Name: "Honduras", Flag: "HN"},
		{Code: "in", Name: "India", Flag: "IN"},
		{Code: "id", Name: "Indonesia", Flag: "ID"},
		{Code: "ir", Name: "Iran", Flag: "IR"},
		{Code: "iq", Name: "Iraq", Flag: "IQ"},
		{Code: "ie", Name: "Ireland", Flag: "IE"},
		{Code: "il", Name: "Israel", Flag: "IL"},
		{Code: "it", Name: "Italy", Flag: "IT"},
		{Code: "jp", Name: "Japan", Flag: "JP"},
		{Code: "kr", Name: "South Korea", Flag: "KR"},
		{Code: "mx", Name: "Mexico", Flag: "MX"},
		{Code: "nl", Name: "Netherlands", Flag: "NL"},
		{Code: "nz", Name: "New Zealand", Flag: "NZ"},
		{Code: "ni", Name: "Nicaragua", Flag: "NI"},
		{Code: "no", Name: "Norway", Flag: "NO"},
		{Code: "pa", Name: "Panama", Flag: "PA"},
		{Code: "py", Name: "Paraguay", Flag: "PY"},
		{Code: "pe", Name: "Peru", Flag: "PE"},
		{Code: "ph", Name: "Philippines", Flag: "PH"},
		{Code: "pl", Name: "Poland", Flag: "PL"},
		{Code: "pt", Name: "Portugal", Flag: "PT"},
		{Code: "ro", Name: "Romania", Flag: "RO"},
		{Code: "ru", Name: "Russia", Flag: "RU"},
		{Code: "sa", Name: "Saudi Arabia", Flag: "SA"},
		{Code: "rs", Name: "Serbia", Flag: "RS"},
		{Code: "za", Name: "South Africa", Flag: "ZA"},
		{Code: "es", Name: "Spain", Flag: "ES"},
		{Code: "se", Name: "Sweden", Flag: "SE"},
		{Code: "ch", Name: "Switzerland", Flag: "CH"},
		{Code: "tr", Name: "Turkey", Flag: "TR"},
		{Code: "ua", Name: "Ukraine", Flag: "UA"},
		{Code: "ae", Name: "United Arab Emirates", Flag: "AE"},
		{Code: "gb", Name: "United Kingdom", Flag: "GB"},
		{Code: "us", Name: "United States", Flag: "US"},
		{Code: "uy", Name: "Uruguay", Flag: "UY"},
		{Code: "ve", Name: "Venezuela", Flag: "VE"},
		{Code: "int", Name: "International", Flag: "UN"},
	}
}

// FindCountry looks up a country by its code.
func FindCountry(code string) (PublicCountry, bool) {
	for _, c := range PublicCountries() {
		if c.Code == code {
			return c, true
		}
	}
	return PublicCountry{}, false
}
