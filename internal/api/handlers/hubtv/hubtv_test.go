package hubtv

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/auth"
	"hubplay/internal/clock"
	"hubplay/internal/db"
	"hubplay/internal/hubtv"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// Una serie con dos capítulos de 30 min: todo el día son episodios.
type oneSeries struct{}

func (oneSeries) Catalog(context.Context, hubtv.Content) (hubtv.Catalog, error) {
	return hubtv.Catalog{Series: []hubtv.Series{{ID: "s1", Episodes: []hubtv.Episode{
		{ID: "e1", Duration: 30 * time.Minute}, {ID: "e2", Duration: 30 * time.Minute},
	}}}}, nil
}

func (oneSeries) Available(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = "series"
	}
	return out, nil
}

// fakeAccess: las bibliotecas del usuario "u".
type fakeAccess map[string]bool

func (f fakeAccess) UserHasAccess(_ context.Context, _, lib string) (bool, error) { return f[lib], nil }

type fakeItems map[string]*librarymodel.Item

func (f fakeItems) GetByID(_ context.Context, id string) (*librarymodel.Item, error) {
	return f[id], nil
}

type fakeImages struct{}

func (fakeImages) GetPrimaryURLs(_ context.Context, ids []string) (map[string]map[string]librarymodel.PrimaryImageRef, error) {
	out := map[string]map[string]librarymodel.PrimaryImageRef{}
	for _, id := range ids {
		if id == "s1" { // solo la serie tiene logo y fondo
			out[id] = map[string]librarymodel.PrimaryImageRef{
				"logo": {Path: "/img/s1-logo"}, "backdrop": {Path: "/img/s1-bd"}, "primary": {Path: "/img/s1-poster"},
			}
		}
	}
	return out, nil
}

// Solo "m1" tiene tráiler.
type fakeMeta struct{}

func (fakeMeta) GetMetadataBatch(context.Context, []string) (map[string]*librarymodel.Metadata, error) {
	return map[string]*librarymodel.Metadata{"m1": {ItemID: "m1", TrailerSite: "YouTube", TrailerKey: "abc"}, "m2": {ItemID: "m2"}}, nil
}

func newTestHandler(t *testing.T) (*Handler, *hubtv.Service) {
	t.Helper()
	repo := db.NewHubTVRepository(testutil.Driver(), testutil.NewTestDB(t))
	now := time.Date(2027, 3, 10, 12, 10, 0, 0, time.UTC)
	svc := hubtv.NewService(repo, oneSeries{}, &clock.Mock{CurrentTime: now}, time.UTC, slog.New(slog.NewTextHandler(io.Discard, nil)))
	one, two := 1, 2
	items := fakeItems{
		"s1": {ID: "s1", Type: "series", Title: "Friends", Year: 1994},
		"e1": {ID: "e1", Type: "episode", Title: "Piloto", SeasonNumber: &one, EpisodeNumber: &one},
		"e2": {ID: "e2", Type: "episode", Title: "El del sonograma", SeasonNumber: &one, EpisodeNumber: &two},
	}
	h := NewHandler(svc, items, fakeImages{}, fakeMeta{}, fakeAccess{"series": true}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.clock = func() time.Time { return now }
	return h, svc
}

func call(h http.HandlerFunc, method, target, id string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	if id != "" {
		rc := chi.NewRouteContext()
		rc.URLParams.Add("id", id)
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
	}
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u", Role: "user"}))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestChannels_SoloEncendidosConLoQueEchanYElRotuloDelEpisodio(t *testing.T) {
	h, svc := newTestHandler(t)
	ctx := context.Background()
	on, _ := svc.Create(ctx, hubtv.Channel{Name: "HubPlay Series", Template: hubtv.TemplateThematic, Options: hubtv.Options{AdvanceEpisodes: true}, Enabled: true})
	if _, err := svc.Create(ctx, hubtv.Channel{Name: "Apagado", Template: hubtv.TemplateThematic}); err != nil {
		t.Fatal(err)
	}
	rec := call(h.Channels, http.MethodGet, "/hubtv/channels", "", nil)
	var body struct {
		Data []channelOut `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(rec.Body.String())
	}
	if len(body.Data) != 1 || body.Data[0].ID != on.ID || body.Data[0].Now == nil || body.Data[0].Next == nil {
		t.Fatalf("canales: %s", rec.Body.String())
	}
	now := body.Data[0].Now
	// Un episodio sale con el título y el logo de su serie y "T1 · E1 · …".
	if now.Kind != "episode" || now.Title != "Friends" || now.LogoURL != "/img/s1-logo" || now.BackdropURL != "/img/s1-bd" ||
		(now.Subtitle != "T1 · E1 · Piloto" && now.Subtitle != "T1 · E2 · El del sonograma") {
		t.Errorf("ahora: %+v", now)
	}
	if !body.Data[0].Next.Start.Equal(now.End) {
		t.Errorf("lo siguiente empieza al acabar: %+v", body.Data[0].Next)
	}

	rec = call(h.Now, http.MethodGet, "/hubtv/channels/x/now", on.ID, nil)
	var nowBody struct {
		Data struct {
			Offset float64 `json:"offset_s"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &nowBody)
	// Las 12:10 con capítulos de 30 min desde medianoche: 10 min dentro.
	if rec.Code != 200 || nowBody.Data.Offset != 600 {
		t.Errorf("now: %d %s", rec.Code, rec.Body.String())
	}
}

func TestGuide_Limites(t *testing.T) {
	h, svc := newTestHandler(t)
	ch, _ := svc.Create(context.Background(), hubtv.Channel{Name: "S", Template: hubtv.TemplateThematic, Enabled: true})
	if rec := call(h.Guide, http.MethodGet, "/g?from=ayer", ch.ID, nil); rec.Code != 400 {
		t.Errorf("from mal: %d", rec.Code)
	}
	if rec := call(h.Guide, http.MethodGet, "/g?from=2027-03-10T00:00:00Z&to=2027-03-14T00:00:00Z", ch.ID, nil); rec.Code != 400 {
		t.Errorf("más de 72 h: %d", rec.Code)
	}
	// Cada día pedido se genera y se guarda: nadie llena la base de datos
	// pidiendo el año que viene.
	for _, q := range []string{"from=2028-03-10T00:00:00Z", "from=2026-03-10T00:00:00Z"} {
		if rec := call(h.Guide, http.MethodGet, "/g?"+q, ch.ID, nil); rec.Code != 400 {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	rec := call(h.Guide, http.MethodGet, "/g?from=2027-03-10T12:00:00Z&to=2027-03-10T14:00:00Z", ch.ID, nil)
	var body struct {
		Data []slotOut `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 200 || len(body.Data) != 4 {
		t.Errorf("dos horas de capítulos de 30 min: %d %d", rec.Code, len(body.Data))
	}
	if rec := call(h.Guide, http.MethodGet, "/g", "nope", nil); rec.Code != 404 {
		t.Errorf("canal que no existe: %d", rec.Code)
	}
}

func TestAdmin_CrearValidaYPreview(t *testing.T) {
	h, _ := newTestHandler(t)
	if rec := call(h.Create, http.MethodPost, "/admin/hubtv/channels", "", map[string]any{"name": "", "template": "cinema"}); rec.Code != 400 {
		t.Errorf("sin nombre: %d", rec.Code)
	}
	rec := call(h.Create, http.MethodPost, "/admin/hubtv/channels", "", map[string]any{"name": "HubPlay Cine", "template": "cinema", "enabled": true})
	if rec.Code != 201 {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	rec = call(h.Preview, http.MethodPost, "/admin/hubtv/preview", "", map[string]any{"name": "P", "template": "thematic"})
	var body struct {
		Data []dayOut `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 200 || len(body.Data) != previewDays || len(body.Data[0].Slots) == 0 || body.Data[0].Slots[0].Title != "Friends" {
		t.Errorf("preview: %d %s", rec.Code, rec.Body.String()[:min(300, rec.Body.Len())])
	}
	list := call(h.AdminList, http.MethodGet, "/admin/hubtv/channels", "", nil)
	var lb struct {
		Data []hubtv.Channel `json:"data"`
	}
	_ = json.Unmarshal(list.Body.Bytes(), &lb)
	if len(lb.Data) != 1 {
		t.Errorf("la vista previa no crea canal: %+v", lb.Data)
	}
	if rec := call(h.Delete, http.MethodDelete, "/x", lb.Data[0].ID, nil); rec.Code != 204 {
		t.Errorf("borrar: %d", rec.Code)
	}
	if rec := call(h.Delete, http.MethodDelete, "/x", lb.Data[0].ID, nil); rec.Code != 404 {
		t.Errorf("borrar otra vez: %d", rec.Code)
	}
}

// gapService: el canal está en un hueco; después, un episodio, dos
// películas y otro episodio.
type gapService struct{ Service }

var gapStart = time.Date(2027, 3, 10, 14, 50, 0, 0, time.UTC)

func (gapService) Now(context.Context, string, hubtv.CanSee) (hubtv.Slot, time.Duration, hubtv.Slot, error) {
	return hubtv.Slot{Start: gapStart, End: gapStart.Add(10 * time.Minute), Kind: hubtv.KindFiller}, 0, hubtv.Slot{}, nil
}

func (gapService) Guide(_ context.Context, _ string, from, _ time.Time, _ hubtv.CanSee) ([]hubtv.Slot, error) {
	at := func(m int) time.Time { return from.Add(time.Duration(m) * time.Minute) }
	return []hubtv.Slot{
		{Start: at(0), End: at(30), Kind: hubtv.KindEpisode, ItemID: "e1", SeriesID: "s1"},
		{Start: at(30), End: at(150), Kind: hubtv.KindMovie, ItemID: "m1"},
		{Start: at(150), End: at(160), Kind: hubtv.KindFiller},
		{Start: at(160), End: at(280), Kind: hubtv.KindMovie, ItemID: "m2"},
		{Start: at(280), End: at(310), Kind: hubtv.KindEpisode, ItemID: "e2", SeriesID: "s1"},
	}, nil
}

// En el hueco se anuncia lo que viene y las películas de después, con
// tráiler la que lo tiene.
func TestNow_PromosEnElHueco(t *testing.T) {
	h, _ := newTestHandler(t)
	h.svc = gapService{}
	rec := call(h.Now, http.MethodGet, "/hubtv/channels/x/now", "x", nil)
	var body struct {
		Data struct {
			Promos []slotOut `json:"promos"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(rec.Body.String())
	}
	p := body.Data.Promos
	if len(p) != 3 || p[0].ItemID != "e1" || p[1].ItemID != "m1" || p[2].ItemID != "m2" {
		t.Fatalf("promos: %s", rec.Body.String())
	}
	if p[0].Trailer != nil || p[1].Trailer == nil || p[1].Trailer.Key != "abc" || p[2].Trailer != nil {
		t.Errorf("tráileres: %s", rec.Body.String())
	}
}

// Un canal con todo en bibliotecas a las que no tiene acceso no le sale, y
// si lo abre por su dirección no ve títulos.
func TestChannels_SinAccesoNoSale(t *testing.T) {
	h, svc := newTestHandler(t)
	ch, _ := svc.Create(context.Background(), hubtv.Channel{Name: "S", Template: hubtv.TemplateThematic, Enabled: true})
	h.access = fakeAccess{}
	if body := call(h.Channels, http.MethodGet, "/hubtv/channels", "", nil).Body.String(); strings.TrimSpace(body) != `{"data":[]}` {
		t.Errorf("canales: %s", body)
	}
	for name, get := range map[string]http.HandlerFunc{"now": h.Now, "guide": h.Guide} {
		if rec := call(get, http.MethodGet, "/x", ch.ID, nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "Friends") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
