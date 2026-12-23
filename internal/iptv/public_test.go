package iptv

import (
	"testing"

	librarymodel "hubplay/internal/library/model"
)

// Las guías que engancha cada lista tienen que existir en el catálogo:
// un id mal escrito dejaría la biblioteca sin programación sin avisar.
func TestPublicSources_EPGCatalogIDsExist(t *testing.T) {
	for _, c := range PublicCountries() {
		for _, s := range c.Sources() {
			if s.M3UURL == "" {
				t.Errorf("%s/%s sin M3U", c.Code, s.ID)
			}
			for _, id := range s.EPGCatalog {
				if _, ok := FindEPGSource(id); !ok {
					t.Errorf("%s/%s: guía %q no está en el catálogo", c.Code, s.ID, id)
				}
			}
		}
	}
}

func TestPublicCountry_FindSource(t *testing.T) {
	es, _ := FindCountry("es")
	if s, _ := es.FindSource(""); s.ID != "tdtchannels" {
		t.Errorf("España por defecto: %q", s.ID)
	}
	if s, ok := es.FindSource("iptv-org"); !ok || s.M3UURL != "https://iptv-org.github.io/iptv/countries/es.m3u" {
		t.Errorf("iptv-org en España: %+v %v", s, ok)
	}
	fr, _ := FindCountry("fr")
	if s, _ := fr.FindSource(""); s.ID != "iptv-org" {
		t.Errorf("Francia por defecto: %q", s.ID)
	}
	if _, ok := fr.FindSource("tdtchannels"); ok {
		t.Error("TDTChannels no es de Francia")
	}
}

func TestPublicSourceFilter_TDTSoloEspaña(t *testing.T) {
	keep := findPublicList("https://www.tdtchannels.com/lists/tv.m3u8").source.Keep
	if keep == nil {
		t.Fatal("TDTChannels sin filtro")
	}
	cases := []struct {
		ch   M3UChannel
		want bool
	}{
		{M3UChannel{Name: "La 1", GroupName: "Generalistas"}, true},
		{M3UChannel{Name: "TV3 HD", GroupName: "Cataluña"}, true},
		{M3UChannel{Name: "CBS News USA EN", GroupName: "Int. América"}, false},
		{M3UChannel{Name: "Garage TV Argentina", GroupName: "Deportivos Int."}, false},
		{M3UChannel{Name: "EnerGeek Radio Chile HD", GroupName: "Musicales"}, false},
		{M3UChannel{Name: "Sol Música España", GroupName: "Musicales"}, true},
		{M3UChannel{Name: "Cetelmon TV España HD", GroupName: "Religiosos"}, true},
	}
	for _, c := range cases {
		if got := keep(c.ch); got != c.want {
			t.Errorf("%s (%s) = %v, quería %v", c.ch.Name, c.ch.GroupName, got, c.want)
		}
	}
	if findPublicList("https://iptv-org.github.io/iptv/countries/es.m3u").source.Keep != nil {
		t.Error("iptv-org no debería filtrar: ya es solo de España")
	}
	if findPublicList("http://mi-lista/tv.m3u").source.Keep != nil {
		t.Error("una lista propia no se filtra")
	}
}

func TestPublicSourceFilter_ListasFASTSoloEspañol(t *testing.T) {
	es, _ := FindCountry("es")
	cases := []struct {
		source, name string
		want         bool
	}{
		{"plutotv", "Curro Jiménez", true},
		{"plutotv", "CBS News 24/7", false},
		{"samsungtvplus", "Cine Español - Rakuten TV", true},
		{"samsungtvplus", "Al Jazeera", false},
		{"samsungtvplus", "La 1", false}, // la trae TDTChannels
	}
	for _, c := range cases {
		src, ok := es.FindSource(c.source)
		if !ok {
			t.Fatalf("España sin la lista %s", c.source)
		}
		if got := findPublicList(src.M3UURL).source.Keep(M3UChannel{Name: c.name}); got != c.want {
			t.Errorf("%s: %s = %v, quería %v", c.source, c.name, got, c.want)
		}
	}
}

// Marcar "Español" en una lista pública la dejaba sin ningún canal.
func TestImportLanguages_ListaPublicaSinFiltroDeIdioma(t *testing.T) {
	es, _ := FindCountry("es")
	for _, src := range es.Sources() {
		lib := &librarymodel.Library{M3UURL: src.M3UURL, LanguageFilter: "es"}
		if !MatchesLanguageFilter(M3UChannel{Name: "Curro Jiménez", GroupName: "Series"}, importLanguages(lib)) {
			t.Errorf("%s: el idioma quita canales", src.ID)
		}
	}
	own := &librarymodel.Library{M3UURL: "http://mi-lista/tv.m3u", LanguageFilter: "es,en"}
	if got := importLanguages(own); len(got) != 2 {
		t.Errorf("lista propia: idiomas = %v, quería es y en", got)
	}
}

// Los enlaces de Samsung TV Plus no llevan extensión, pero son HLS.
func TestIsHLSURL_RedirectorDeListasFAST(t *testing.T) {
	if !IsHLSURL("https://jmp2.uk/stvp-ES260001081") {
		t.Error("un canal de Samsung TV Plus pasaría por ffmpeg")
	}
	if IsHLSURL("https://otra.example/stvp-ES260001081") {
		t.Error("sin extensión y de otro sitio no se sabe si es HLS")
	}
}
