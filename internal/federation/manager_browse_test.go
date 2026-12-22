package federation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"hubplay/internal/domain"
)

// friendCatalog es un amigo con n películas. status != 0 hace que conteste
// siempre con ese error.
type friendCatalog struct {
	n      int
	status atomic.Int32
	code   string
}

func (f *friendCatalog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s := int(f.status.Load()); s != 0 {
		w.WriteHeader(s)
		_, _ = fmt.Fprintf(w, `{"error":{"code":%q,"message":"no"}}`, f.code)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/api/v1/peer/items/"); ok {
		_, _ = fmt.Fprintf(w, `{"id":%q,"type":"movie","title":"en vivo"}`, id)
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	var rows []string
	for i := offset; i < min(offset+limit, f.n); i++ {
		rows = append(rows, fmt.Sprintf(`{"id":"m%d","type":"movie","title":"T%02d"}`, i, i))
	}
	_, _ = io.WriteString(w, fmt.Sprintf(`{"items":[%s],"total":%d}`, strings.Join(rows, ","), f.n))
}

func browse(t *testing.T, m *Manager, offset int) BrowseResult {
	t.Helper()
	res, err := m.BrowsePeerItems(context.Background(), "peer-a", "lib", offset, 2)
	if err != nil {
		t.Fatalf("offset %d: %v", offset, err)
	}
	return res
}

// La segunda visita salía de la copia local, que solo tiene la primera
// página y cuenta como total lo que guarda: la biblioteca de 5 se quedaba en
// 2 durante una hora.
func TestBrowsePeerItems_SecondVisitIsNotTruncated(t *testing.T) {
	friend := &friendCatalog{n: 5}
	f := newPeerSearchFixture(t, friend.ServeHTTP)
	defer f.close()
	for visit := 1; visit <= 2; visit++ {
		if res := browse(t, f.mgr, 0); res.Total != 5 || res.FromCache {
			t.Fatalf("visita %d: total = %d, from_cache = %v", visit, res.Total, res.FromCache)
		}
	}
}

func TestBrowsePeerItems_OfflineShowsEveryVisitedPage(t *testing.T) {
	friend := &friendCatalog{n: 5}
	f := newPeerSearchFixture(t, friend.ServeHTTP)
	defer f.close()
	browse(t, f.mgr, 0)
	browse(t, f.mgr, 2)

	friend.status.Store(http.StatusBadGateway)
	if res := browse(t, f.mgr, 2); !res.FromCache || res.Total != 4 || len(res.Items) != 2 || res.Items[0].ID != "m2" {
		t.Errorf("segunda página sin conexión: %+v", res)
	}
	// Más allá de lo guardado: página vacía, no un error.
	if res := browse(t, f.mgr, 4); !res.FromCache || len(res.Items) != 0 {
		t.Errorf("página sin guardar: %+v", res)
	}
}

// Una biblioteca que el amigo vació o dejó de compartir no se sigue
// enseñando desde la copia.
func TestBrowsePeerItems_CacheDoesNotOutliveAccess(t *testing.T) {
	friend := &friendCatalog{n: 2, code: "LIBRARY_NOT_FOUND"}
	f := newPeerSearchFixture(t, friend.ServeHTTP)
	defer f.close()
	browse(t, f.mgr, 0)

	friend.status.Store(http.StatusNotFound)
	if res, err := f.mgr.BrowsePeerItems(context.Background(), "peer-a", "lib", 0, 2); err == nil {
		t.Errorf("biblioteca retirada: se sirvió %+v", res)
	}

	friend.status.Store(0)
	friend.n = 0
	browse(t, f.mgr, 0)
	friend.status.Store(http.StatusBadGateway)
	if res, err := f.mgr.BrowsePeerItems(context.Background(), "peer-a", "lib", 0, 2); err == nil {
		t.Errorf("biblioteca vaciada: se sirvió %+v", res)
	}
}

func TestBrowsePeerItems_UnknownPeer(t *testing.T) {
	f := newPeerSearchFixture(t)
	if _, err := f.mgr.BrowsePeerItems(context.Background(), "nadie", "lib", 0, 2); !errors.Is(err, domain.ErrPeerNotFound) {
		t.Errorf("err = %v, want ErrPeerNotFound", err)
	}
}

func TestBrowsePeerItem_LiveThenSavedCopy(t *testing.T) {
	friend := &friendCatalog{n: 2}
	f := newPeerSearchFixture(t, friend.ServeHTTP)
	defer f.close()
	ctx := context.Background()
	browse(t, f.mgr, 0)

	if it, err := f.mgr.BrowsePeerItem(ctx, "peer-a", "m1"); err != nil || it.Title != "en vivo" {
		t.Fatalf("en vivo: %+v, %v", it, err)
	}
	// Una versión anterior del amigo no conoce la ruta.
	friend.status.Store(http.StatusNotFound)
	if it, err := f.mgr.BrowsePeerItem(ctx, "peer-a", "m1"); err != nil || it.Title != "T01" {
		t.Errorf("amigo sin la ruta: %+v, %v", it, err)
	}
	friend.code = "ITEM_NOT_FOUND"
	if it, err := f.mgr.BrowsePeerItem(ctx, "peer-a", "m1"); err == nil {
		t.Errorf("ya no se comparte: se sirvió %+v", it)
	}
	friend.status.Store(http.StatusBadGateway)
	if _, err := f.mgr.BrowsePeerItem(ctx, "peer-a", "m9"); err == nil {
		t.Error("sin conexión y sin copia: debía fallar")
	}
}

// Lo que ve el usuario de un fallo de red no puede llevar la dirección del
// otro servidor.
func TestPeerErrorMessage_HidesNetworkDetail(t *testing.T) {
	f := newPeerSearchFixture(t, canned200(`[]`))
	url := f.servers[0].URL
	f.close()
	_, err := f.mgr.FetchPeerLibraries(context.Background(), "peer-a")
	if err == nil || !strings.Contains(err.Error(), url) {
		t.Fatalf("err = %v: el log sí debe decir a dónde se llamó", err)
	}
	if msg := PeerErrorMessage(err); strings.Contains(msg, "127.0.0.1") {
		t.Errorf("mensaje al usuario = %q", msg)
	}
}
