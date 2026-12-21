package addons

import (
	"slices"
	"testing"
)

// Con nombres reales de Torrentio (también con los puntos cambiados por
// espacios, como los pone en el título).
func TestStreamQuality(t *testing.T) {
	cases := []struct {
		title, filename string
		want            Quality
	}{
		{"Pride and Prejudice 2026 S01E02 2160p NF WEB-DL DDP5 1 Atmos DV HDR H 265-FLUX", "",
			Quality{Resolution: "2160p", Source: "WEB-DL", Codec: "HEVC", HDR: "DV", Audio: "Atmos", Group: "FLUX"}},
		{"Pride and Prejudice 2026 S01 1080p WEB H264-CAKES", "pride.and.prejudice.2026.s01e02.1080p.web.h264-cakes.mkv",
			Quality{Resolution: "1080p", Source: "WEBRip", Codec: "H.264", Group: "cakes"}},
		{"Sherlock Holmes 2009 REMUX 1080p BluRay AVC DTS-HD MA 5.1-FGT", "",
			Quality{Resolution: "1080p", Source: "REMUX", Codec: "H.264", Audio: "DTS-HD", Group: "FGT"}},
		{"Peli 2026 HDCAM x264 AAC2.0", "",
			Quality{Source: "CAM", Codec: "H.264", Audio: "AAC"}},
		{"Serie S01E01 720p HDTV x264 AC3", "serie.s01e01.ts",
			Quality{Resolution: "720p", Source: "HDTV", Codec: "H.264", Audio: "AC3"}},
	}
	for _, c := range cases {
		st := Stream{Name: "Torrentio", Title: c.title}
		if c.filename != "" {
			st.BehaviorHints = &BehaviorHints{Filename: c.filename}
		}
		got := streamQuality(st)
		if got == nil || *got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.title, got, c.want)
		}
	}
	if q := streamQuality(Stream{Name: "Web", Title: "Peli"}); q != nil {
		t.Errorf("sin nada que decir (el add-on se llama Web): %+v", q)
	}
	// Torrentio dice la resolución en su nombre.
	if q := streamQuality(Stream{Name: "Torrentio\n4k", Title: "Peli WEB-DL"}); q == nil || q.Resolution != "2160p" {
		t.Errorf("resolución del nombre: %+v", q)
	}
}

// El audio que confirma el texto: no la ristra de banderas (subtítulos)
// ni "multi".
func TestAudioLangs(t *testing.T) {
	for title, want := range map[string][]string{
		"Peli 1080p Castellano + Inglés":                          {"spa", "eng"},
		"Peli 1080p 🇪🇸 / 🇬🇧":                                     {"spa", "eng"},
		"Peli 1080p | 🇬🇧 / 🇯🇵 / 🇷🇺 / 🇮🇹 / 🇵🇹 / 🇪🇸 / 🇰🇷 / 🇫🇷": {},
		"Peli 1080p MULTI":                                        {},
	} {
		if got := audioLangs(Stream{Title: title}); !slices.Equal(got, want) {
			t.Errorf("%q: %v want %v", title, got, want)
		}
	}
}
