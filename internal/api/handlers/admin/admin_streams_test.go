package admin_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers/admin"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/clock"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/nowplaying"
	"hubplay/internal/stream"
)

// adminCtx envuelve un ctx con claims de admin para los tests de
// KillSession. Tras audit olor F16-7, el handler requiere claims
// presentes; en producción el middleware requireAdmin las inyecta.
func adminCtx(ctx context.Context) context.Context {
	return auth.WithClaims(ctx, &auth.Claims{UserID: "admin-1", Role: "admin"})
}

// injectSession plants a fully-formed session straight into the
// manager's internal map via the package's exported test seam.
// Real sessions are built by StartSession through ffmpeg; the
// admin panel just reads the snapshot, so faking the rest of the
// pipeline is unnecessary.
func injectSession(t *testing.T, mgr *stream.Manager, key, userID, itemID, profileName string, method stream.PlaybackMethod, startedAt time.Time) {
	t.Helper()
	stream.SetSessionForTest(mgr, key, &stream.ManagedSession{
		Session:      stream.NewClosedSessionForTest(key, itemID, profileName, t.TempDir(), startedAt),
		UserID:       userID,
		Decision:     stream.PlaybackDecision{Method: method},
		LastAccessed: startedAt,
	})
}

func TestAdminStreams_ListSessions_EmptyReturnsEmptyArray(t *testing.T) {
	// Empty sessions must return a JSON array, not null — the frontend
	// renders an EmptyState only when data.length === 0, and `null`
	// would crash the .map() call.
	mgr := stream.NewManagerForTest()
	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/sessions", nil)
	h.ListSessions(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data == nil {
		t.Fatal("data is null; want []")
	}
	if len(body.Data) != 0 {
		t.Errorf("data has %d entries on empty manager", len(body.Data))
	}
}

func TestAdminStreams_ListSessions_SortsByStartedAtDesc(t *testing.T) {
	// Freshest session first matches the "what's happening now?"
	// admin workflow; older sessions land lower on the panel.
	mgr := stream.NewManagerForTest()
	now := time.Now().UTC()
	injectSession(t, mgr, "userA:item1:720p", "userA", "item1", "720p",
		stream.MethodTranscode, now.Add(-2*time.Minute))
	injectSession(t, mgr, "userB:item2:1080p", "userB", "item2", "1080p",
		stream.MethodTranscode, now.Add(-30*time.Second))
	injectSession(t, mgr, "userC:item3:original", "userC", "item3", "",
		stream.MethodDirectPlay, now.Add(-10*time.Second))

	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/sessions", nil)
	h.ListSessions(rr, req)

	var body struct {
		Data []struct {
			SessionID string `json:"session_id"`
			UserID    string `json:"user_id"`
			ItemID    string `json:"item_id"`
			Profile   string `json:"profile"`
			Method    string `json:"method"`
			StartedAt string `json:"started_at"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 3 {
		t.Fatalf("got %d sessions, want 3", len(body.Data))
	}
	if body.Data[0].UserID != "userC" {
		t.Errorf("first row = %s, want userC (most recent)", body.Data[0].UserID)
	}
	if body.Data[2].UserID != "userA" {
		t.Errorf("last row = %s, want userA (oldest)", body.Data[2].UserID)
	}
	if body.Data[2].Method != "Transcode" {
		t.Errorf("userA method = %q, want Transcode", body.Data[2].Method)
	}
	if body.Data[0].Method != "DirectPlay" {
		t.Errorf("userC method = %q, want DirectPlay", body.Data[0].Method)
	}
	if body.Data[0].Profile != "" {
		t.Errorf("DirectPlay session should have empty profile, got %q", body.Data[0].Profile)
	}
}

func TestAdminStreams_KillSession_StopsExistingSession(t *testing.T) {
	mgr := stream.NewManagerForTest()
	now := time.Now().UTC()
	injectSession(t, mgr, "userA:item1:720p", "userA", "item1", "720p",
		stream.MethodTranscode, now)

	if mgr.ActiveSessions() != 1 {
		t.Fatalf("setup: ActiveSessions = %d, want 1", mgr.ActiveSessions())
	}

	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/system/sessions/userA:item1:720p", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "userA:item1:720p")
	req = req.WithContext(adminCtx(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))

	h.KillSession(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body=%s", rr.Code, rr.Body.String())
	}
	if mgr.ActiveSessions() != 0 {
		t.Errorf("session not removed; ActiveSessions = %d", mgr.ActiveSessions())
	}
}

func TestAdminStreams_KillSession_IdempotentOnUnknownID(t *testing.T) {
	// Killing a session that's already gone (idle reaper, user
	// teardown, ffmpeg crash) must succeed quietly so the admin
	// panel's button doesn't surface a bogus error to the operator
	// — the user-visible result is identical to a real kill.
	mgr := stream.NewManagerForTest()
	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/system/sessions/ghost", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "ghost")
	req = req.WithContext(adminCtx(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))

	h.KillSession(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204 (idempotent)", rr.Code)
	}
}

func TestAdminStreams_KillSession_RejectsEmptyID(t *testing.T) {
	mgr := stream.NewManagerForTest()
	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/system/sessions/", nil)
	// No URLParams.Add → chi.URLParam returns "".

	h.KillSession(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rr.Code)
	}
}

// TestAdminStreams_KillSession_DecodesPercentEncodedID covers the same
// shape of bug the /collections endpoint had: session keys contain
// colons ("userID:itemID:profile") and the frontend
// encodeURIComponent's them, so chi.URLParam delivers
// "user%3Aitem%3Aprofile". Without url.PathUnescape the manager
// lookup misses, StopSession idempotents to a no-op, and the panel
// returns 204 without actually killing anything — the worst kind
// of bug because the UI thinks success but the session keeps
// running. Pin the decode so a future edit can't regress it.
func TestAdminStreams_KillSession_DecodesPercentEncodedID(t *testing.T) {
	mgr := stream.NewManagerForTest()
	now := time.Now().UTC()
	injectSession(t, mgr, "userA:item1:720p", "userA", "item1", "720p",
		stream.MethodTranscode, now)

	if mgr.ActiveSessions() != 1 {
		t.Fatalf("setup: ActiveSessions = %d, want 1", mgr.ActiveSessions())
	}

	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/system/sessions/userA%3Aitem1%3A720p", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "userA%3Aitem1%3A720p")
	req = req.WithContext(adminCtx(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))

	h.KillSession(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body=%s", rr.Code, rr.Body.String())
	}
	if mgr.ActiveSessions() != 0 {
		t.Errorf("session not removed (handler must url.PathUnescape); ActiveSessions = %d", mgr.ActiveSessions())
	}
}

// TestAdminStreams_KillSession_RejectsWithoutClaims verifica el
// guard añadido en F16-7: si el endpoint llega sin claims (por un
// desliz de routing que expusiera el handler sin middleware), el
// handler responde 401 en vez de matar sesiones anónimamente.
func TestAdminStreams_KillSession_RejectsWithoutClaims(t *testing.T) {
	mgr := stream.NewManagerForTest()
	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{Manager: mgr, Logger: slog.Default()})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/system/sessions/x", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "x")
	// Sin adminCtx() — ctx sin claims.
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	h.KillSession(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%s", rr.Code, rr.Body.String())
	}
}

type fakeItems map[string]*librarymodel.Item

func (f fakeItems) GetByID(_ context.Context, id string) (*librarymodel.Item, error) {
	return f[id], nil
}

type fakeUsers map[string]*authmodel.User

func (f fakeUsers) GetByID(_ context.Context, id string) (*authmodel.User, error) {
	return f[id], nil
}

type fakeLiveTV struct{}

func (fakeLiveTV) GetChannel(_ context.Context, id string) (*iptvmodel.Channel, error) {
	return &iptvmodel.Channel{ID: id, Name: "La 1", LogoURL: "http://x/l.png"}, nil
}
func (fakeLiveTV) Reencoding(id string) bool { return id == "ch-2" }

type fakePosters struct{}

func (fakePosters) GetPrimaryURLs(_ context.Context, ids []string) (map[string]map[string]librarymodel.PrimaryImageRef, error) {
	return map[string]map[string]librarymodel.PrimaryImageRef{ids[0]: {"primary": {Path: "/img/" + ids[0]}}}, nil
}

// Sale todo el mundo: también quien ve el fichero original o un canal, que
// no pasan por el gestor de streaming.
func TestAdminStreams_ListSessions_TambienLoQueNoPasaPorFFmpeg(t *testing.T) {
	start := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	clk := &clock.Mock{CurrentTime: start}
	playing := nowplaying.New(clk)
	mgr := stream.NewManagerForTest()
	injectSession(t, mgr, "ana:ep:720p", "ana", "ep", "720p", stream.MethodTranscode, start.Add(-time.Minute))

	key := func(user string, kind nowplaying.Kind, id string) nowplaying.Key {
		return nowplaying.Key{UserID: user, Kind: kind, ID: id}
	}
	playing.Position(key("ana", nowplaying.KindItem, "ep"), 300) // la sesión de arriba
	playing.Position(key("eva", nowplaying.KindItem, "ep"), 5)   // solo posición: su sesión ya se cerró
	playing.Serve(key("luis", nowplaying.KindItem, "film"))()
	clk.Advance(time.Second)
	playing.Serve(key("ana", nowplaying.KindChannel, "ch-1"))()
	clk.Advance(time.Second)
	playing.Serve(key("luis", nowplaying.KindChannel, "ch-2"))()
	clk.Advance(time.Second)
	playing.Seen(nowplaying.Playing{Key: key("eva", nowplaying.KindOnline, "movie/tt1"), Title: "Cobre"})

	one, two := 1, 2
	h := admin.NewAdminStreamsHandler(admin.AdminStreamsDeps{
		Manager: mgr, Playing: playing, Logger: slog.Default(),
		Users: fakeUsers{"ana": {ID: "ana", Username: "ana", DisplayName: "Ana", AvatarPath: "a.png"}},
		Items: fakeItems{
			"film":   {ID: "film", Type: "movie", Title: "El faro", DurationTicks: 1000},
			"ep":     {ID: "ep", Type: "episode", Title: "Piloto", ParentID: "season", SeasonNumber: &one, EpisodeNumber: &two},
			"season": {ID: "season", ParentID: "series"},
			"series": {ID: "series", Title: "Norte"},
		},
		Posters: fakePosters{}, Channels: fakeLiveTV{}, Transmux: fakeLiveTV{},
	})
	rr := httptest.NewRecorder()
	h.ListSessions(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	var body struct {
		Data []struct {
			SessionID string `json:"session_id"`
			UserID    string `json:"user_id"`
			Name      string `json:"display_name"`
			Avatar    string `json:"avatar_image_url"`
			Kind      string `json:"kind"`
			Title     string `json:"item_title"`
			Subtitle  string `json:"item_subtitle"`
			Poster    string `json:"poster_url"`
			Method    string `json:"method"`
			Position  int64  `json:"position_ticks"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(body.Data))
	for _, s := range body.Data {
		got = append(got, strings.Join([]string{s.UserID, s.Kind, s.Title, s.Subtitle, s.Method, s.Poster}, "|"))
	}
	want := []string{
		"eva|online|Cobre|||",
		"luis|channel|La 1||Transcode|/api/v1/channels/ch-2/logo",
		"ana|channel|La 1||DirectPlay|/api/v1/channels/ch-1/logo",
		"luis|item|El faro||DirectPlay|/img/film",
		"ana|item|Norte|T1 · E2 · Piloto|Transcode|/img/series",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	last := body.Data[4]
	if last.SessionID == "" || last.Position != 300 || last.Name != "Ana" || last.Avatar != "/api/v1/users/ana/avatar?v=a.png" {
		t.Errorf("sesión de ana: %+v", last)
	}
	if body.Data[3].SessionID != "" {
		t.Error("el fichero original no se puede cortar: sin session_id")
	}
}
