package iptv

import (
	"testing"

	librarymodel "hubplay/internal/library/model"
)

func TestKeepsVODGroup(t *testing.T) {
	es := &librarymodel.Library{LanguageFilter: "es"}
	all := &librarymodel.Library{}
	for group, want := range map[string][2]bool{ // con "es", sin filtro
		"Acción":              {true, true},
		"Películas de Terror": {true, true},
		"Estrenos en 4K":      {true, true},
		"Cine italiano":       {true, true},
		"ES | Drama":          {true, true},
		"LAT - Comedia":       {true, true},
		"4K | Estrenos":       {true, true},
		"FR | Action":         {false, true},
		"[IT] Dramma":         {false, true},
		"AR: أفلام":           {false, true},
		"SE| Film":            {false, true},
		"FRANCE FILMS":        {false, true},
		"★ Germany Kino":      {false, true},
		"XXX":                 {false, false},
		"Cine +18":            {false, false},
		"":                    {true, true},
	} {
		if got := KeepsVODGroup(es, group); got != want[0] {
			t.Errorf("%q con español: %v", group, got)
		}
		if got := KeepsVODGroup(all, group); got != want[1] {
			t.Errorf("%q sin filtro: %v", group, got)
		}
	}
	if !KeepsVODLabel(es, "ES") || KeepsVODLabel(es, "FR") || !KeepsVODLabel(es, "NF") || !KeepsVODLabel(all, "FR") {
		t.Error("etiquetas de títulos")
	}
}
