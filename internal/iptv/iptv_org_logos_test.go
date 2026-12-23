package iptv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// iptv-org sacó los logos de channels.json: el botón no encontraba ninguno.
func TestRefreshLogosFromIPTVOrg_LeeLogosJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"channel":"La1.es","feed":null,"in_use":false,"format":"PNG","url":"http://x/viejo.png"},
			{"channel":"La1.es","feed":"Cataluna","in_use":true,"format":"PNG","url":"http://x/cat.png"},
			{"channel":"La1.es","feed":null,"in_use":true,"format":"SVG","url":"http://x/la1.svg"},
			{"channel":"La1.es","feed":null,"in_use":true,"format":"PNG","url":"http://x/la1.png"}]`))
	}))
	defer srv.Close()
	svc, repos := newSourceSvc(t, &librarymodel.Library{ID: "l", M3UURL: "http://x/l.m3u"})
	lookup := NewIPTVOrgLogoLookup(filepath.Join(t.TempDir(), "logos.json"))
	lookup.url = srv.URL
	svc.SetIPTVOrgLogos(lookup)
	ctx := context.Background()
	if err := repos.Channels.Create(ctx, &iptvmodel.Channel{
		ID: "c", LibraryID: "l", Name: "La 1", Number: 1, StreamURL: "http://x/1",
		TvgID: "La1.es@SD", IsActive: true, AddedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	sum, err := svc.RefreshLogosFromIPTVOrg(ctx, "l")
	if err != nil || sum.Updated != 1 {
		t.Fatalf("resumen = %+v (%v), want 1 actualizado", sum, err)
	}
	if o, err := svc.GetChannelLogoOverride(ctx, "c"); err != nil || o == nil || o.LogoURL != "http://x/la1.png" {
		t.Errorf("logo = %+v (%v), want el PNG general en uso", o, err)
	}
}

func TestIPTVOrgLogoLookup_CopiaVieja(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`[{"channel":"A.es","url":"http://x/nuevo.png"}]`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "logos.json")
	old := time.Now().Add(-iptvOrgMaxAge - time.Hour)
	seed := func() {
		if err := os.WriteFile(path, []byte(`[{"channel":"A.es","url":"http://x/viejo.png"}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	lookup := NewIPTVOrgLogoLookup(path)
	lookup.url = srv.URL
	for code, want := range map[int]string{http.StatusOK: "http://x/nuevo.png", http.StatusBadGateway: "http://x/viejo.png"} {
		seed()
		status = code
		got, err := lookup.Load(context.Background())
		if err != nil || got["a.es"] != want {
			t.Errorf("HTTP %d: %v (%v), want %s", code, got, err, want)
		}
	}
}
