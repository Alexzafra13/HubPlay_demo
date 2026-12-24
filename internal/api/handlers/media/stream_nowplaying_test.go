package media

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hubplay/internal/auth"
	"hubplay/internal/clock"
	"hubplay/internal/nowplaying"
)

// El fichero original no pasa por el manager: sin esto no salía en
// "Reproduciendo ahora".
func TestStreamHandler_DirectPlay_SaleEnReproduciendoAhora(t *testing.T) {
	env := newStreamTestEnv(t)
	playing := nowplaying.New(&clock.Mock{CurrentTime: time.Now()})
	env.handler.WithNowPlaying(playing)
	path := filepath.Join(t.TempDir(), "film.mkv")
	if err := os.WriteFile(path, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	env.items.byID["item-1"].Path = path
	claims := &auth.Claims{UserID: "u-1"}

	if rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/direct", claims); rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	want := nowplaying.Key{UserID: "u-1", Kind: nowplaying.KindItem, ID: "item-1"}
	if got := playing.List(); len(got) != 1 || got[0].Key != want || !got[0].Served {
		t.Fatalf("got %+v", got)
	}
	env.doWithClaims(http.MethodDelete, "/api/v1/stream/item-1/session", claims)
	if got := playing.List(); len(got) != 0 {
		t.Fatalf("al cerrar debe irse: %+v", got)
	}
}
