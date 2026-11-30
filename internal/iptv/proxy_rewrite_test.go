package iptv

import (
	"net/url"
	"strings"
	"testing"
)

func TestRewriteHLSPlaylist(t *testing.T) {
	// Como el makeProxyURL real: la URL va escapada en la query.
	wrap := func(u string) string { return "/proxy?url=" + url.QueryEscape(u) }
	P := func(u string) string { return wrap(u) }
	in := strings.Join([]string{
		"#EXTM3U",
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"",
		"#EXT-X-MEDIA:TYPE=AUDIO,uri=\"https://cdn.example/audio.m3u8\"",
		"#EXTINF:6.0,",
		"seg1.ts",
		"#EXTINF:6.0,\r",
		"../other/seg2.ts\r",
		"https://cdn2.example/abs/seg3.ts",
		"/root/seg4.ts?token=a&b=c",
		"",
	}, "\n")
	got := string(rewriteHLSPlaylist([]byte(in), "https://cdn.example/live/chan/index.m3u8", wrap))

	for _, want := range []string{
		`URI="` + P("https://cdn.example/live/chan/key.bin") + `"`,
		`uri="` + P("https://cdn.example/audio.m3u8") + `"`,
		"\n" + P("https://cdn.example/live/chan/seg1.ts") + "\n",
		"\n" + P("https://cdn.example/live/other/seg2.ts") + "\n",
		"\n" + P("https://cdn2.example/abs/seg3.ts") + "\n",
		"\n" + P("https://cdn.example/root/seg4.ts?token=a&b=c") + "\n",
		"#EXTINF:6.0,\r",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en:\n%s", want, got)
		}
	}
}

func TestResolveURL(t *testing.T) {
	base, _ := url.Parse("http://h.example/a/b/list.m3u8?tok=1")
	cases := map[string]string{
		"seg.ts":              "http://h.example/a/b/seg.ts",
		"../c/seg.ts":         "http://h.example/a/c/seg.ts",
		"/abs.ts":             "http://h.example/abs.ts",
		"https://x.example/y": "https://x.example/y",
		"//cdn.example/z.ts":  "http://cdn.example/z.ts",
	}
	for in, want := range cases {
		if got := resolveURL(base, in); got != want {
			t.Errorf("resolveURL(%q) = %q, want %q", in, got, want)
		}
	}
}
