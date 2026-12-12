package iptv

import "testing"

func TestTidyChannels(t *testing.T) {
	ch := func(name, url string) M3UChannel { return M3UChannel{Name: name, StreamURL: url} }
	in := []M3UChannel{
		ch("La 1", "http://a/la1"),
		ch("Senado", "http://s/1"),
		ch("Canal 3 HD", "http://c/hd"),
		ch("Senado", "http://s/2"),
		ch("Canal 3 SD", "http://c/sd"), // misma cadena en peor calidad: fuera
		ch("La 2", "http://a/la2"),
		ch("Senado", "http://s/3"),
		ch("La 2", "http://a/la2"), // copia exacta: fuera
		ch("Tele 5", "http://t/sd"),
		ch("Tele 5 FHD", "http://t/fhd"), // sin marca pierde ante FHD
	}
	got := tidyChannels(in)
	want := []string{"La 1", "Senado 1", "Canal 3 HD", "Senado 2", "La 2", "Senado 3", "Tele 5 FHD"}
	if len(got) != len(want) {
		t.Fatalf("got %d canales, quería %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Name != w {
			t.Errorf("[%d] = %q, quería %q", i, got[i].Name, w)
		}
	}
}
