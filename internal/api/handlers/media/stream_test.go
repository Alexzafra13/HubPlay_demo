package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
	"hubplay/internal/testutil"
)

// ─── Fakes ──────────────────────────────────────────────────────────────────

type fakeStreamManager struct {
	mu             sync.Mutex
	startSessionFn func(ctx context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error)
	sessions       map[string]*stream.ManagedSession
	stopped        map[string]bool
	pending        bool  // respuesta de SegmentPending
	restarts       []int // segmentos pedidos a RestartSessionAt
	onRestart      func(segmentIndex int)
	sharedWith     string // quién tiene abiertas las compartidas
}

// webCaps: la clave de un cliente que no declara capacidades.
var webCaps = (*stream.Capabilities)(nil).Key()

func newFakeStreamManager() *fakeStreamManager {
	return &fakeStreamManager{
		sessions: map[string]*stream.ManagedSession{},
		stopped:  map[string]bool{},
	}
}

func (m *fakeStreamManager) StartSession(ctx context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error) {
	if m.startSessionFn != nil {
		return m.startSessionFn(ctx, req)
	}
	return nil, errors.New("not configured")
}

// Variants: la de verdad, que no necesita ffmpeg.
func (m *fakeStreamManager) Variants(ctx context.Context, item *librarymodel.Item, streams []*librarymodel.MediaStream, req stream.StartSessionRequest) []string {
	return (&stream.Manager{}).Variants(ctx, item, streams, req)
}

func (m *fakeStreamManager) GetSession(key string) (*stream.ManagedSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[key]
	return s, ok
}

func (m *fakeStreamManager) RestartSessionAt(key string, segmentIndex int, segmentDuration float64) error {
	m.mu.Lock()
	m.restarts = append(m.restarts, segmentIndex)
	hook := m.onRestart
	m.mu.Unlock()
	if hook != nil {
		hook(segmentIndex)
	}
	return nil
}

// Watching: solo el usuario de la primera petición abrió las compartidas.
func (m *fakeStreamManager) Watching(_, userID, _ string) bool { return userID == m.sharedWith }

func (m *fakeStreamManager) SegmentPending(string, int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending
}

func (m *fakeStreamManager) restartCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.restarts)
}

func (m *fakeStreamManager) StopSession(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped[key] = true
}

func (m *fakeStreamManager) StopSessionsByItem(userID, itemID, _ string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := userID + ":" + itemID + ":"
	count := 0
	for k := range m.sessions {
		if strings.HasPrefix(k, prefix) {
			m.stopped[k] = true
			count++
		}
	}
	// Mirror real Manager: also surface the item-prefix as a "key"
	// so test assertions can detect which item was bulk-stopped
	// without having to enumerate every (quality, audio) tuple.
	m.stopped[prefix] = true
	return count
}

func (m *fakeStreamManager) ActiveSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// streamFakeItemRepo is distinct from image_test.go's fakeItemRepo because
// both live in the same test package.
type streamFakeItemRepo struct {
	byID map[string]*librarymodel.Item
}

func (r *streamFakeItemRepo) GetByID(_ context.Context, id string) (*librarymodel.Item, error) {
	if it, ok := r.byID[id]; ok {
		return it, nil
	}
	return nil, domain.NewNotFound("item")
}

func (r *streamFakeItemRepo) List(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
	return nil, 0, nil
}

type streamFakeMediaStreamRepo struct {
	byItem map[string][]*librarymodel.MediaStream
}

func (r *streamFakeMediaStreamRepo) ListByItem(_ context.Context, itemID string) ([]*librarymodel.MediaStream, error) {
	return r.byItem[itemID], nil
}

// Compile-time interface checks.
var (
	_ handlers.StreamManagerService  = (*fakeStreamManager)(nil)
	_ handlers.ItemRepository        = (*streamFakeItemRepo)(nil)
	_ handlers.MediaStreamRepository = (*streamFakeMediaStreamRepo)(nil)
)

// ─── Test env ───────────────────────────────────────────────────────────────

type streamTestEnv struct {
	t       *testing.T
	manager *fakeStreamManager
	items   *streamFakeItemRepo
	streams *streamFakeMediaStreamRepo
	handler *StreamHandler
	server  *httptest.Server
}

func newStreamTestEnv(t *testing.T) *streamTestEnv {
	t.Helper()
	env := &streamTestEnv{
		t:       t,
		manager: newFakeStreamManager(),
		items:   &streamFakeItemRepo{byID: map[string]*librarymodel.Item{}},
		streams: &streamFakeMediaStreamRepo{byItem: map[string][]*librarymodel.MediaStream{}},
	}
	// Baseline item every endpoint can resolve. The handlers now fetch
	// the item up front to enforce the per-library ACL, so it must exist
	// (DurationTicks=0 keeps QualityPlaylist on the legacy-manifest path
	// unless a test overrides it). Tests asserting "not found" use a
	// different id. access is nil in this env so the gate passes through.
	env.items.byID["item-1"] = &librarymodel.Item{
		ID:          "item-1",
		LibraryID:   "lib-1",
		Type:        "movie",
		Title:       "Test Item",
		Path:        "/tmp/test-item.mkv",
		Container:   "mkv",
		IsAvailable: true,
	}
	// access=nil → the per-library ACL gate passes through, so the
	// existing endpoint behaviour tests below are unaffected. The ACL
	// allow/deny paths are covered by stream_access_test.go, which wires
	// a real access fake.
	env.handler = NewStreamHandler(env.manager, env.items, env.streams, nil, nil, "http://test", testutil.NopLogger())

	r := chi.NewRouter()
	r.Route("/api/v1/stream/{itemId}", func(r chi.Router) {
		r.Get("/info", env.handler.Info)
		r.Get("/master.m3u8", env.handler.MasterPlaylist)
		r.Get("/{quality}/stream.m3u8", env.handler.QualityPlaylist)
		r.Get("/{quality}/{segment}", env.handler.Segment)
		r.Get("/direct", env.handler.DirectPlay)
		r.Delete("/session", env.handler.StopSession)
		r.Get("/subtitles", env.handler.Subtitles)
		r.Get("/subtitles/{trackIndex}", env.handler.SubtitleTrack)
	})
	env.server = httptest.NewServer(r)
	t.Cleanup(env.server.Close)
	return env
}

// doWithClaims issues a request with an auth.Claims value injected in the
// context. It bypasses the middleware by calling the router with a pre-built
// context directly — httptest.Server doesn't carry the claims otherwise.
func (e *streamTestEnv) doWithClaims(method, path string, claims *auth.Claims) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.doWithHeader(method, path, claims, "")
}

// doWithHeader: como doWithClaims, declarando capacidades.
func (e *streamTestEnv) doWithHeader(method, path string, claims *auth.Claims, caps string) *httptest.ResponseRecorder {
	e.t.Helper()
	// Rebuild the router so we can inject context before dispatch.
	r := chi.NewRouter()
	r.Route("/api/v1/stream/{itemId}", func(r chi.Router) {
		r.Get("/info", e.handler.Info)
		r.Get("/master.m3u8", e.handler.MasterPlaylist)
		r.Get("/{quality}/stream.m3u8", e.handler.QualityPlaylist)
		r.Get("/{quality}/{segment}", e.handler.Segment)
		r.Get("/direct", e.handler.DirectPlay)
		r.Delete("/session", e.handler.StopSession)
		r.Get("/subtitles", e.handler.Subtitles)
		r.Get("/subtitles/{trackIndex}", e.handler.SubtitleTrack)
	})
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set(stream.HeaderCapabilities, caps)
	if claims != nil {
		req = req.WithContext(auth.WithClaims(req.Context(), claims))
	}
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	return rr
}

// ─── Info ───────────────────────────────────────────────────────────────────

func TestStreamHandler_Info_HappyPath(t *testing.T) {
	env := newStreamTestEnv(t)
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Type: "movie", Container: "mp4"}
	env.streams.byItem["item-1"] = []*librarymodel.MediaStream{
		{StreamType: "video", Codec: "h264", IsDefault: true},
		{StreamType: "audio", Codec: "aac", IsDefault: true},
	}

	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/info")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", resp.StatusCode)
	}
	var env_ map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&env_); err != nil {
		t.Fatalf("decode: %v", err)
	}
	data, _ := env_["data"].(map[string]any)
	if data["item_id"] != "item-1" {
		t.Errorf("item_id: %v", data["item_id"])
	}
	if _, ok := data["profiles"].([]any); !ok {
		t.Errorf("profiles: missing or wrong shape")
	}
}

func TestStreamHandler_Info_ItemNotFound(t *testing.T) {
	env := newStreamTestEnv(t)
	resp, err := http.Get(env.server.URL + "/api/v1/stream/missing/info")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: got %d want 404", resp.StatusCode)
	}
}

// ─── MasterPlaylist ─────────────────────────────────────────────────────────

func TestStreamHandler_MasterPlaylist_HappyPath(t *testing.T) {
	env := newStreamTestEnv(t)
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Type: "movie"}

	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/master.m3u8")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/vnd.apple.mpegurl" {
		t.Errorf("content-type: %q", ct)
	}
	body, _ := readBody(resp)
	if !strings.HasPrefix(body, "#EXTM3U") {
		t.Errorf("master playlist malformed (prefix): %q", body[:min(30, len(body))])
	}
}

func TestStreamHandler_MasterPlaylist_CalidadElegida(t *testing.T) {
	env := newStreamTestEnv(t)
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Type: "movie", Container: "mp4"}
	env.streams.byItem["item-1"] = []*librarymodel.MediaStream{{StreamType: "video", Codec: "h264", Width: 1920, Height: 1080}}

	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/master.m3u8?quality=720p")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	body, _ := readBody(resp)
	if strings.Count(body, "index.m3u8") != 1 || !strings.Contains(body, "/720p-convert/index.m3u8") {
		t.Errorf("quiero solo 720p convertido: %s", body)
	}
}

func TestStreamHandler_MasterPlaylist_ItemNotFound(t *testing.T) {
	env := newStreamTestEnv(t)
	resp, err := http.Get(env.server.URL + "/api/v1/stream/missing/master.m3u8")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: %d", resp.StatusCode)
	}
}

// ─── QualityPlaylist ────────────────────────────────────────────────────────

func TestStreamHandler_QualityPlaylist_Unauthenticated(t *testing.T) {
	env := newStreamTestEnv(t)
	// No claims injected → 401.
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/stream.m3u8", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d want 401", rr.Code)
	}
}

// La playlist dice en cada segmento con qué capacidades se abrió la sesión:
// un cliente que solo mande la cabecera al pedirla encuentra la suya.
func TestStreamHandler_SegmentosDeLaSesionDelAparato(t *testing.T) {
	const tv = "video=h264,hevc; audio=aac,ac3; container=mp4,matroska; channels=6"
	env := newStreamTestEnv(t)
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", IsAvailable: true, DurationTicks: 12 * 10_000_000}
	claims := &auth.Claims{UserID: "user-1"}
	env.manager.startSessionFn = func(_ context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error) {
		return env.manager.sessions[req.SessionKey()], nil
	}
	for name, header := range map[string]string{"tele": tv, "navegador": ""} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "segment00000.ts"), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		key := stream.SessionKey("user-1", "item-1", "720p", -1, -1, stream.ParseCapabilitiesHeader(header).Key())
		env.manager.sessions[key] = &stream.ManagedSession{Session: &stream.Session{OutputDir: dir}}
	}

	rr := env.doWithHeader(http.MethodGet, "/api/v1/stream/item-1/720p/stream.m3u8", claims, tv)
	var segURL string
	for _, line := range strings.Split(rr.Body.String(), "\n") {
		if strings.Contains(line, "segment00000.ts") {
			segURL = line
		}
	}
	if segURL == "" {
		t.Fatalf("sin segmentos en la playlist: %s", rr.Body.String())
	}
	if got := env.doWithClaims(http.MethodGet, segURL, claims).Body.String(); got != "tele" {
		t.Errorf("segmento de la tele: %q", got)
	}
	if got := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/segment00000.ts", claims).Body.String(); got != "navegador" {
		t.Errorf("segmento del navegador: %q", got)
	}
}

func TestStreamHandler_QualityPlaylist_ManifestServed(t *testing.T) {
	env := newStreamTestEnv(t)
	// Pre-create a manifest file so waitForFile returns immediately.
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "stream.m3u8")
	if err := os.WriteFile(manifestPath, []byte("#EXTM3U\n"), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	env.manager.startSessionFn = func(_ context.Context, _ stream.StartSessionRequest) (*stream.ManagedSession, error) {
		return &stream.ManagedSession{
			Session:  &stream.Session{OutputDir: dir},
			Decision: stream.PlaybackDecision{Method: stream.MethodTranscode},
		}, nil
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/stream.m3u8",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200, body: %q", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/vnd.apple.mpegurl" {
		t.Errorf("content-type: %q", ct)
	}
}

// Regression: the synthesized VOD manifest must thread ?audio=N
// into every segment URL so hls.js carries it through to the segment
// handler. Otherwise the segment handler builds the wrong session
// key (without audio), can't find the registered session, and 404s.
func TestStreamHandler_QualityPlaylist_PropagatesAudioToSegments(t *testing.T) {
	env := newStreamTestEnv(t)
	// Item with a known duration → triggers the synthesized VOD path.
	env.items.byID["item-1"] = &librarymodel.Item{
		ID:            "item-1",
		Path:          "/tmp/x.mkv",
		IsAvailable:   true,
		DurationTicks: 60 * 10_000_000, // 60s → 10 segments at 6s
	}
	env.manager.startSessionFn = func(_ context.Context, _ stream.StartSessionRequest) (*stream.ManagedSession, error) {
		return &stream.ManagedSession{
			Session:  &stream.Session{OutputDir: t.TempDir()},
			Decision: stream.PlaybackDecision{Method: stream.MethodTranscode},
		}, nil
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/stream.m3u8?audio=2",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200, body: %q", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "&audio=2") {
		t.Errorf("synthesized manifest missing audio=2 on segment URLs:\n%s", body)
	}
	if strings.Contains(body, "audio=2?") || strings.Contains(body, "audio=2&audio=") {
		t.Errorf("synthesized manifest emitted a malformed audio query:\n%s", body)
	}
}

func TestStreamHandler_QualityPlaylist_ManagerError(t *testing.T) {
	env := newStreamTestEnv(t)
	env.manager.startSessionFn = func(_ context.Context, _ stream.StartSessionRequest) (*stream.ManagedSession, error) {
		return nil, domain.NewTranscodeBusy(3, 3)
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/stream.m3u8",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status: got %d want 503", rr.Code)
	}
}

// ─── Segment ────────────────────────────────────────────────────────────────

func TestStreamHandler_Segment_Unauthenticated(t *testing.T) {
	env := newStreamTestEnv(t)
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/segment00001.ts", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status: %d", rr.Code)
	}
}

// Sin sesión y con un item que no existe: 404, sin arrancar nada.
func TestStreamHandler_Segment_SessionNotFound(t *testing.T) {
	env := newStreamTestEnv(t)
	started := false
	env.manager.startSessionFn = func(context.Context, stream.StartSessionRequest) (*stream.ManagedSession, error) {
		started = true
		return nil, errors.New("no debe llamarse")
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/missing/720p/segment00001.ts",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want 404", rr.Code)
	}
	if started {
		t.Error("no se debe arrancar sesión para un item inexistente")
	}
}

// Pausa larga: el limpiador cerró la sesión y el player (manifest VOD, no
// lo vuelve a pedir) sigue pidiendo segmentos. Se recrea la sesión en ese
// segmento con los mismos parámetros y se sirve; antes, SESSION_NOT_FOUND
// en bucle hasta que el player daba error fatal.
func TestStreamHandler_Segment_ResumesReapedSession(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "segment00150.ts"), []byte("TS"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got stream.StartSessionRequest
	env.manager.startSessionFn = func(_ context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error) {
		got = req
		return &stream.ManagedSession{
			Session:  &stream.Session{OutputDir: dir},
			Decision: stream.PlaybackDecision{Method: stream.MethodTranscode},
		}, nil
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/segment00150.ts?audio=1&subtitle=2",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200 (%s)", rr.Code, rr.Body.String())
	}
	if got.UserID != "user-1" || got.ItemID != "item-1" || got.ProfileName != "720p" ||
		got.AudioStreamIndex != 1 || got.BurnSubIndex != 2 || got.StartTime != 150*handlers.SegmentDurationSeconds {
		t.Errorf("StartSession con %+v", got)
	}
}

func TestStreamHandler_Segment_InvalidFilename(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	env.manager.sessions[stream.SessionKey("user-1", "item-1", "720p", -1, -1, webCaps)] = &stream.ManagedSession{
		Session: &stream.Session{OutputDir: dir},
	}
	// Filename doesn't match validSegmentName regex.
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/evil.sh",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d want 400, body: %q", rr.Code, rr.Body.String())
	}
}

func TestStreamHandler_Segment_HappyPath(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	segPath := filepath.Join(dir, "segment00042.ts")
	if err := os.WriteFile(segPath, []byte("TS_BYTES"), 0o644); err != nil {
		t.Fatalf("write seg: %v", err)
	}
	env.manager.sessions[stream.SessionKey("user-1", "item-1", "720p", -1, -1, webCaps)] = &stream.ManagedSession{
		Session: &stream.Session{OutputDir: dir},
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/segment00042.ts",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "video/mp2t" {
		t.Errorf("content-type: %q", ct)
	}
	if rr.Body.String() != "TS_BYTES" {
		t.Errorf("body mismatch: %q", rr.Body.String())
	}
}

// PB-19: si el ffmpeg en marcha va a producir el segmento (hardware
// lento), se espera aunque tarde más de 2 s; antes se reiniciaba ffmpeg a
// los 2 s y se perdía lo codificado (bucle de reinicios hasta el 429).
func TestStreamHandler_Segment_PendingWaitsInsteadOfRestart(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	env.manager.pending = true
	env.manager.sessions[stream.SessionKey("user-1", "item-1", "720p", -1, -1, webCaps)] = &stream.ManagedSession{
		Session: &stream.Session{OutputDir: dir},
	}
	go func() {
		time.Sleep(2500 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(dir, "segment00007.ts"), []byte("TS"), 0o644)
	}()
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/segment00007.ts",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200", rr.Code)
	}
	if n := env.manager.restartCount(); n != 0 {
		t.Errorf("reinicios = %d, want 0 (el segmento estaba en camino)", n)
	}
}

// Salto lejano: ffmpeg no va a llegar solo, así que se reinicia al
// momento (antes se esperaban 2 s fijos antes de reiniciar).
func TestStreamHandler_Segment_FarSeekRestartsImmediately(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	env.manager.onRestart = func(seg int) {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("segment%05d.ts", seg)), []byte("TS"), 0o644)
	}
	env.manager.sessions[stream.SessionKey("user-1", "item-1", "720p", -1, -1, webCaps)] = &stream.ManagedSession{
		Session: &stream.Session{OutputDir: dir},
	}
	start := time.Now()
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/720p/segment00300.ts",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200", rr.Code)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("salto lejano tardó %v; debe reiniciar sin la espera fija de 2 s", elapsed)
	}
	if n := env.manager.restartCount(); n != 1 {
		t.Errorf("reinicios = %d, want 1", n)
	}
}

// Regression: when the master playlist embeds ?audio=N, segment URLs
// must carry the same param so the handler reconstructs the key the
// session was registered under (user:item:profile:audio). Before the
// fix, the segment handler ignored ?audio= and built a 3-part key,
// never finding the session — every segment 404'd with
// SESSION_NOT_FOUND, and the player accreted zombie sessions across
// retries until MaxTranscodeSessionsPerUser tripped 503 storms.
func TestStreamHandler_Segment_HonoursAudioQuery(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	segPath := filepath.Join(dir, "segment00012.ts")
	if err := os.WriteFile(segPath, []byte("AUDIO_VARIANT"), 0o644); err != nil {
		t.Fatalf("write seg: %v", err)
	}
	// Session registered with audioStreamIndex=1 (Spanish dub on a
	// typical Marvel rip — index 0 is English default).
	env.manager.sessions[stream.SessionKey("user-1", "item-1", "1080p", 1, -1, webCaps)] = &stream.ManagedSession{
		Session: &stream.Session{OutputDir: dir},
	}
	// Sin ?audio=1 la key es la de audio -1: no se sirve el doblaje de la
	// otra sesión (se intenta arrancar la suya, que aquí falla).
	var gotAudio int
	env.manager.startSessionFn = func(_ context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error) {
		gotAudio = req.AudioStreamIndex
		return nil, domain.NewNotFound("item")
	}
	rr := env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/1080p/segment00012.ts",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusNotFound || gotAudio != -1 {
		t.Fatalf("without ?audio: status = %d (want 404), audio = %d (want -1)", rr.Code, gotAudio)
	}
	// With ?audio=1 → handler reconstructs the right key → 200.
	rr = env.doWithClaims(http.MethodGet, "/api/v1/stream/item-1/1080p/segment00012.ts?audio=1",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusOK {
		t.Fatalf("with ?audio=1, status = %d, want 200, body=%q", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != "AUDIO_VARIANT" {
		t.Errorf("body = %q, want AUDIO_VARIANT", rr.Body.String())
	}
}

// ─── DirectPlay ─────────────────────────────────────────────────────────────

func TestStreamHandler_DirectPlay_ItemNotFound(t *testing.T) {
	env := newStreamTestEnv(t)
	resp, err := http.Get(env.server.URL + "/api/v1/stream/missing/direct")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: %d", resp.StatusCode)
	}
}

func TestStreamHandler_DirectPlay_Unavailable(t *testing.T) {
	env := newStreamTestEnv(t)
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Path: "", IsAvailable: false}

	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/direct")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: %d", resp.StatusCode)
	}
}

func TestStreamHandler_DirectPlay_ServesFile(t *testing.T) {
	env := newStreamTestEnv(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "movie.mp4")
	payload := []byte("FAKE_MP4_CONTENT")
	if err := os.WriteFile(p, payload, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Path: p, Container: "mp4", IsAvailable: true}

	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/direct")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("content-type: %q", ct)
	}
	body, _ := readBody(resp)
	if body != string(payload) {
		t.Errorf("body: got %q want %q", body, payload)
	}
}

// ─── StopSession ────────────────────────────────────────────────────────────

func TestStreamHandler_StopSession_Unauthenticated(t *testing.T) {
	env := newStreamTestEnv(t)
	rr := env.doWithClaims(http.MethodDelete, "/api/v1/stream/item-1/session", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status: %d", rr.Code)
	}
}

func TestStreamHandler_StopSession_HappyPath(t *testing.T) {
	env := newStreamTestEnv(t)
	// Seed sessions across three (quality, audio) tuples so the bulk-
	// stop path has something to clear. The legacy per-key stop path
	// only covered one tuple — it was the root cause of the 503-
	// TranscodeBusy storms after PR #229 landed audio-aware keys.
	env.manager.sessions["user-1:item-1:1080p:-1"] = &stream.ManagedSession{}
	env.manager.sessions["user-1:item-1:720p:-1"] = &stream.ManagedSession{}
	env.manager.sessions["user-1:item-1:1080p:1"] = &stream.ManagedSession{}
	// Distractor for a different item — must not be touched.
	env.manager.sessions["user-1:other-item:720p:-1"] = &stream.ManagedSession{}

	rr := env.doWithClaims(http.MethodDelete, "/api/v1/stream/item-1/session",
		&auth.Claims{UserID: "user-1"})
	if rr.Code != http.StatusNoContent {
		t.Fatalf("status: %d", rr.Code)
	}
	for _, k := range []string{
		"user-1:item-1:1080p:-1",
		"user-1:item-1:720p:-1",
		"user-1:item-1:1080p:1",
	} {
		if !env.manager.stopped[k] {
			t.Errorf("expected key %q to be stopped; got %v", k, env.manager.stopped)
		}
	}
	if env.manager.stopped["user-1:other-item:720p:-1"] {
		t.Errorf("foreign session for other-item should not be stopped")
	}
}

// ─── Subtitles ──────────────────────────────────────────────────────────────

func TestStreamHandler_Subtitles_FiltersAndShapes(t *testing.T) {
	env := newStreamTestEnv(t)
	env.streams.byItem["item-1"] = []*librarymodel.MediaStream{
		{StreamType: "video", Codec: "h264"},
		{StreamType: "audio", Codec: "aac"},
		{StreamType: "subtitle", Codec: "subrip", Language: "en", Title: "English", IsDefault: true},
		{StreamType: "subtitle", Codec: "ass", Language: "es", IsForced: true},
	}
	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/subtitles")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", resp.StatusCode)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	subs, _ := out["data"].([]any)
	if len(subs) != 2 {
		t.Fatalf("expected 2 subtitle entries, got %d (%v)", len(subs), subs)
	}
}

func TestStreamHandler_SubtitleTrack_ItemNotFound(t *testing.T) {
	env := newStreamTestEnv(t)
	resp, err := http.Get(env.server.URL + "/api/v1/stream/missing/subtitles/0")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: %d", resp.StatusCode)
	}
}

func TestStreamHandler_SubtitleTrack_FileUnavailable(t *testing.T) {
	env := newStreamTestEnv(t)
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Path: ""}
	resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/subtitles/0")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: %d", resp.StatusCode)
	}
}

// PB-39: la pista pedida tiene que ser un subtítulo de texto del item.
// Antes "abc" se leía como 0 y cualquier índice no válido llegaba a
// ffmpeg y acababa en 500.
func TestStreamHandler_SubtitleTrack_ValidatesTrack(t *testing.T) {
	env := newStreamTestEnv(t)
	env.streams.byItem["item-1"] = []*librarymodel.MediaStream{
		{StreamIndex: 0, StreamType: "video", Codec: "h264"},
		{StreamIndex: 1, StreamType: "audio", Codec: "aac"},
		{StreamIndex: 2, StreamType: "subtitle", Codec: "hdmv_pgs_subtitle"},
	}
	cases := []struct {
		track string
		want  int
	}{
		{"abc", http.StatusBadRequest},
		{"-1", http.StatusBadRequest},
		{"0", http.StatusNotFound},   // es el vídeo
		{"9", http.StatusNotFound},   // no existe
		{"2", http.StatusBadRequest}, // PGS: imagen, no se convierte a VTT
	}
	for _, c := range cases {
		resp, err := http.Get(env.server.URL + "/api/v1/stream/item-1/subtitles/" + c.track)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("track %q: status %d, want %d", c.track, resp.StatusCode, c.want)
		}
	}
}

// Con caché: la primera petición extrae todas las pistas de texto del
// fichero en una pasada (sin las de imagen) y la segunda, aunque sea de
// otra pista, se sirve del disco sin volver a llamar a ffmpeg.
func TestStreamHandler_SubtitleTrack_CachesEveryTextTrackOnFirstMiss(t *testing.T) {
	env := newStreamTestEnv(t)
	src := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(src, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.items.byID["item-1"] = &librarymodel.Item{ID: "item-1", Path: src, IsAvailable: true}
	env.streams.byItem["item-1"] = []*librarymodel.MediaStream{
		{StreamIndex: 0, StreamType: "video", Codec: "h264"},
		{StreamIndex: 3, StreamType: "subtitle", Codec: "subrip"},
		{StreamIndex: 4, StreamType: "subtitle", Codec: "hdmv_pgs_subtitle"},
		{StreamIndex: 5, StreamType: "subtitle", Codec: "ass"},
	}

	var calls int
	var requested []int
	env.handler.WithSubtitleCache(t.TempDir())
	env.handler.extractSubtitles = func(_ context.Context, path string, outputs map[int]string) error {
		calls++
		if path != src {
			t.Errorf("extract path = %q, want %q", path, src)
		}
		for idx, out := range outputs {
			requested = append(requested, idx)
			if err := os.WriteFile(out, []byte(fmt.Sprintf("WEBVTT track %d", idx)), 0o644); err != nil {
				return err
			}
		}
		return nil
	}

	get := func(track int) string {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("%s/api/v1/stream/item-1/subtitles/%d", env.server.URL, track))
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("track %d: status %d body %s", track, resp.StatusCode, body)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "text/vtt" {
			t.Fatalf("track %d: content-type %q", track, ct)
		}
		return string(body)
	}

	if got := get(3); got != "WEBVTT track 3" {
		t.Fatalf("first fetch body = %q", got)
	}
	if got := get(5); got != "WEBVTT track 5" {
		t.Fatalf("cached fetch body = %q", got)
	}
	if got := get(3); got != "WEBVTT track 3" {
		t.Fatalf("repeat fetch body = %q", got)
	}
	if calls != 1 {
		t.Fatalf("ffmpeg passes = %d, want 1", calls)
	}
	sort.Ints(requested)
	if want := []int{3, 5}; !reflect.DeepEqual(requested, want) {
		t.Fatalf("extracted tracks = %v, want %v (image subs must be skipped)", requested, want)
	}
}

// ─── Pure helpers ───────────────────────────────────────────────────────────

func TestContainerToMIME(t *testing.T) {
	cases := map[string]string{
		"mp4":          "video/mp4",
		"mov":          "video/mp4",
		"webm":         "video/webm",
		"matroska":     "video/x-matroska",
		"mkv":          "video/x-matroska",
		"avi":          "video/x-msvideo",
		"mpegts":       "video/mp2t",
		"ts":           "video/mp2t",
		"unknown":      "video/mp4", // default
		"":             "video/mp4",
		"matroska,mp4": "video/x-matroska", // first match wins
	}
	for in, want := range cases {
		if got := containerToMIME(in); got != want {
			t.Errorf("containerToMIME(%q) = %q want %q", in, got, want)
		}
	}
}

// ─── Utility ────────────────────────────────────────────────────────────────

func readBody(resp *http.Response) (string, error) {
	defer resp.Body.Close() //nolint:errcheck
	buf := make([]byte, 0, 512)
	tmp := make([]byte, 512)
	for {
		n, err := resp.Body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			break
		}
	}
	return string(buf), nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
