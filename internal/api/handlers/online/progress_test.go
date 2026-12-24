package online

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/auth"
	"hubplay/internal/clock"
	"hubplay/internal/db"
	"hubplay/internal/nowplaying"
)

type memProgress struct {
	rows map[string]db.OnlineProgressRow
}

func (m *memProgress) Upsert(_ context.Context, p db.OnlineProgressRow) error {
	m.rows[p.Type+"|"+p.TitleID] = p
	return nil
}
func (m *memProgress) Get(_ context.Context, _, typ, id string) (*db.OnlineProgressRow, error) {
	if p, ok := m.rows[typ+"|"+id]; ok {
		return &p, nil
	}
	return nil, nil
}
func (m *memProgress) List(context.Context, string, int) ([]db.OnlineProgressRow, error) {
	var out []db.OnlineProgressRow
	for _, p := range m.rows {
		out = append(out, p)
	}
	return out, nil
}
func (m *memProgress) Delete(_ context.Context, _, typ, id string) error {
	delete(m.rows, typ+"|"+id)
	return nil
}

func progressRouter(store ProgressStore) http.Handler {
	h := NewProgressHandler(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"})))
		})
	})
	r.Get("/me/online/continue", h.Continue)
	r.Get("/me/online/progress/{type}/{id}", h.Get)
	r.Put("/me/online/progress", h.Put)
	r.Delete("/me/online/progress/{type}/{id}", h.Delete)
	return r
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

// Se guarda por dónde va; una película casi acabada sale de "Seguir
// viendo"; una recién empezada no entra; una serie sigue con el
// siguiente episodio aunque esté a cero. Las imágenes solo del proxy.
func TestProgress_SeguirViendo(t *testing.T) {
	store := &memProgress{rows: map[string]db.OnlineProgressRow{}}
	h := progressRouter(store)

	if rec := do(t, h, http.MethodPut, "/me/online/progress",
		`{"type":"movie","title_id":"tt1","title":"Peli","position":1200,"duration":6000,"poster_url":"https://evil.example/x.jpg","backdrop_url":"/api/v1/addons/image/0123456789abcdef0123456789abcdef"}`); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if p := store.rows["movie|tt1"]; p.PosterURL != "" || p.BackdropURL == "" || p.UserID != "u1" {
		t.Errorf("guardado: %+v", p)
	}
	do(t, h, http.MethodPut, "/me/online/progress", `{"type":"movie","title_id":"tt3","title":"Empezada","position":20,"duration":6000}`)
	do(t, h, http.MethodPut, "/me/online/progress", `{"type":"series","title_id":"tt2","episode_id":"tt2:1:2","title":"Serie","position":0,"duration":0}`)
	rec := do(t, h, http.MethodGet, "/me/online/continue", "")
	body := rec.Body.String()
	if !strings.Contains(body, `"title_id":"tt1"`) || !strings.Contains(body, `"episode_id":"tt2:1:2"`) || strings.Contains(body, `"tt3"`) {
		t.Fatalf("continue: %s", body)
	}
	if rec := do(t, h, http.MethodGet, "/me/online/progress/movie/tt1", ""); !strings.Contains(rec.Body.String(), `"position":1200`) {
		t.Fatalf("get: %s", rec.Body)
	}

	// Vista hasta los créditos: fuera.
	do(t, h, http.MethodPut, "/me/online/progress", `{"type":"movie","title_id":"tt1","title":"Peli","position":5700,"duration":6000}`)
	if _, ok := store.rows["movie|tt1"]; ok {
		t.Error("acabada y sigue")
	}
	for _, b := range []string{`{"type":"tv","title_id":"tt1"}`, `{"type":"movie","title_id":"../x"}`, `{"type":"movie","title_id":"tt1","position":-1}`} {
		if rec := do(t, h, http.MethodPut, "/me/online/progress", b); rec.Code != 400 {
			t.Errorf("%s: %d", b, rec.Code)
		}
	}
	if rec := do(t, h, http.MethodDelete, "/me/online/progress/series/tt2", ""); rec.Code != 204 || len(store.rows) != 1 {
		t.Errorf("borrar: %d %v", rec.Code, store.rows)
	}
}

// Lo que se ve de los add-ons sale en "Reproduciendo ahora"; dejar apuntado
// el siguiente episodio, a cero, no es estar viéndolo.
func TestProgress_ReproduciendoAhora(t *testing.T) {
	playing := nowplaying.New(clock.New())
	h := NewProgressHandler(&memProgress{rows: map[string]db.OnlineProgressRow{}}, slog.New(slog.DiscardHandler)).WithNowPlaying(playing)
	put := func(body string) {
		req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		h.Put(httptest.NewRecorder(), req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"})))
	}
	put(`{"type":"series","title_id":"tt2","title":"Norte","position":0,"duration":0}`)
	if got := playing.List(); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	put(`{"type":"movie","title_id":"tt1","title":"Cobre","position":60,"duration":6000}`)
	got := playing.List()
	if len(got) != 1 || got[0].Title != "Cobre" || got[0].PositionTicks != 600_000_000 {
		t.Fatalf("got %+v", got)
	}
}
