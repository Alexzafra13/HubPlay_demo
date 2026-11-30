package fedhandler

import "testing"

func TestClassifyReach(t *testing.T) {
	for base, want := range map[string]string{
		"https://hubplay.example.com":    "public",
		"https://pedro.duckdns.org:8443": "public",
		"http://203.0.113.7:8096":        "public",
		"http://192.168.1.10:8096":       "local",
		"http://10.0.0.5":                "local",
		"http://127.0.0.1:8096":          "local",
		"http://localhost:8096":          "local",
		"http://hubplay.local:8096":      "local",
		"http://nas.lan":                 "local",
		"http://nas":                     "local",
		"https://box.tailnet.ts.net":     "public",
		"":                               "local",
	} {
		if got := classifyReach(base); got != want {
			t.Errorf("classifyReach(%q) = %q, want %q", base, got, want)
		}
	}
}
