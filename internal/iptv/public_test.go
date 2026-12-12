package iptv

import "testing"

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
