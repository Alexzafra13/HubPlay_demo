package me

import (
	"testing"

	librarymodel "hubplay/internal/library/model"
)

func types(ss []HomeSection) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = s.Type
	}
	return out
}

// Las filas que iban fijas fuera del ajuste ("Porque viste", colecciones,
// canales favoritos, amigos) son ahora secciones: se pueden ordenar y
// ocultar. Sin TV en directo, las suyas van apagadas.
func TestDefaultLayout_ConTodasLasFilas(t *testing.T) {
	libs := []*librarymodel.Library{{ID: "m", ContentType: "movies"}}
	got := defaultLayout(libs).Sections
	want := []string{"continue_watching", "next_up", "trending", "live_now", "latest_in_library",
		"because_you_watched", "recommended", "collections", "favorite_channels",
		"peer_continue_watching", "peer_recent"}
	if len(got) != len(want) {
		t.Fatalf("%v", types(got))
	}
	for i, s := range got {
		if s.Type != want[i] {
			t.Fatalf("%v", types(got))
		}
		if needsLiveTV(s.Type) == s.Visible {
			t.Errorf("%s visible=%v sin TV en directo", s.Type, s.Visible)
		}
	}
}

// Un orden guardado antes de esto recibe las filas nuevas al final, sin
// tocar el suyo; las online (que conoce la web) se respetan.
func TestReconcileLayout_AñadeLasQueFaltan(t *testing.T) {
	libs := []*librarymodel.Library{{ID: "tv", ContentType: "livetv"}}
	stored := []HomeSection{
		{ID: "online:trending", Type: "online_rail", Key: "trending", Visible: false},
		{ID: "next_up", Type: "next_up", Visible: true},
		{ID: "collections", Type: "collections", Visible: false},
		{ID: "x", Type: "desconocida", Visible: true},
	}
	got := reconcileLayout(stored, libs)
	if got[0].Key != "trending" || got[1].Type != "next_up" || got[2].Type != "collections" || got[2].Visible {
		t.Fatalf("lo guardado cambió: %+v", got[:3])
	}
	if len(got) != 3+len(extraSections)-1 {
		t.Fatalf("filas: %v", types(got))
	}
	for _, s := range got[3:] {
		if !s.Visible {
			t.Errorf("%s nueva apagada (con TV en directo)", s.Type)
		}
	}
}

func TestSynthSectionID_Online(t *testing.T) {
	if id := synthSectionID(HomeSection{Type: "online_list", Key: "tmdb/all/provider:8"}); id != "online:tmdb/all/provider:8" {
		t.Errorf("%s", id)
	}
}
