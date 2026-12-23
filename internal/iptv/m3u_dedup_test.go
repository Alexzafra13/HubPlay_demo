package iptv

import (
	"strings"
	"testing"
)

// iptv-org repite cada canal en varios grupos.
func TestTidyChannels_MismoTvgIDYNombreEsElMismoCanal(t *testing.T) {
	input := `#EXTM3U
#EXTINF:-1 tvg-id="bbc1" group-title="UK",BBC One
http://a/1
#EXTINF:-1 tvg-id="bbc1" group-title="News",BBC One
http://a/1-dup
#EXTINF:-1 tvg-id="bbc2" group-title="UK",BBC Two
http://a/2
#EXTINF:-1 tvg-id="bbc1" group-title="Sport",BBC One
http://a/1-dup2
`
	pl, err := ParseM3U(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	got := tidyChannels(pl.Channels)
	if len(got) != 2 {
		t.Fatalf("canales = %+v, want 2", got)
	}
	// Se queda el primero, con su grupo.
	if got[0].Name != "BBC One" || got[0].GroupName != "UK" {
		t.Errorf("bbc1 = %+v, want el del grupo UK", got[0])
	}
}

// Muchas listas ponen el mismo tvg-id a canales distintos (o "none" a
// todos): se perdían todos menos el primero.
func TestTidyChannels_MismoTvgIDConOtroNombreSeConserva(t *testing.T) {
	pl, err := ParseM3U(strings.NewReader(`#EXTM3U
#EXTINF:-1 tvg-id="La1.es",La 1 SD
http://a/1sd
#EXTINF:-1 tvg-id="La1.es",La 1 HD
http://a/1hd
#EXTINF:-1 tvg-id="La1.es",La 1 Cataluña
http://a/1cat
#EXTINF:-1 tvg-id="none",Radio 3
http://a/r3
#EXTINF:-1 tvg-id="none",Radio 5
http://a/r5
`))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ch := range tidyChannels(pl.Channels) {
		names = append(names, ch.Name)
	}
	if got, want := strings.Join(names, "|"), "La 1 HD|La 1 Cataluña|Radio 3|Radio 5"; got != want {
		t.Errorf("canales = %s, want %s", got, want)
	}
}

func TestParseM3U_NoDedupForEmptyTvgID(t *testing.T) {
	// Entries without a TvgID have nothing to key on — should be kept all.
	input := `#EXTM3U
#EXTINF:-1 group-title="Custom",Channel A
http://a/x
#EXTINF:-1 group-title="Custom",Channel B
http://a/y
#EXTINF:-1 group-title="Custom",Channel C
http://a/z
`
	pl, err := ParseM3U(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Channels) != 3 {
		t.Fatalf("entries without tvg-id should all be kept, got %d", len(pl.Channels))
	}
}

func TestParseM3U_StripsUTF8BOM(t *testing.T) {
	// Windows tools often save files with a UTF-8 BOM (EF BB BF) prepended.
	// Without stripping it, the first #EXTM3U line fails the HasPrefix check
	// and the parser falls back to lenient mode — safe but ugly.
	input := "\xEF\xBB\xBF#EXTM3U\n" +
		`#EXTINF:-1 tvg-id="c1",Channel 1` + "\n" +
		"http://a/1\n"
	pl, err := ParseM3U(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Channels) != 1 {
		t.Fatalf("expected 1 channel after BOM strip, got %d", len(pl.Channels))
	}
	if pl.Channels[0].Name != "Channel 1" {
		t.Errorf("name: %q", pl.Channels[0].Name)
	}
}
