package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/api"
	"hubplay/internal/auth"
	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/hubtv"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
	"hubplay/internal/stream"
	"hubplay/internal/testutil"
	"hubplay/internal/user"
)

type streamTestApp struct {
	testApp
	repos *db.Repositories
}

func newStreamTestApp(t *testing.T) *streamTestApp {
	t.Helper()

	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	cfg := config.TestConfig()
	cfg.Auth.BCryptCost = 4 // el mínimo: con -race cada hash cuesta mucho
	clk := &clock.Mock{CurrentTime: time.Now().UTC()}

	ctx := context.Background()
	if _, err := auth.Bootstrap(ctx, repos.SigningKeys, clk, cfg.Auth.JWTSecret); err != nil {
		t.Fatalf("bootstrap signing keys: %v", err)
	}
	keyStore, err := auth.NewKeyStore(ctx, repos.SigningKeys, clk)
	if err != nil {
		t.Fatalf("new keystore: %v", err)
	}

	authSvc := auth.NewService(repos.Users, repos.Sessions, keyStore, cfg.Auth, clk, slog.Default())
	userSvc := user.NewService(repos.Users, slog.Default(), "")
	streamMgr := stream.NewManager(stream.Deps{
		Items:   repos.Items,
		Streams: repos.MediaStreams,
		Config:  cfg.Streaming,
		Logger:  slog.Default(),
	})
	t.Cleanup(streamMgr.Shutdown)

	libSvc := library.NewService(repos.Libraries, repos.Items, repos.MediaStreams, repos.Images,
		repos.Channels, repos.ItemValues, nil, nil, slog.Default())
	t.Cleanup(libSvc.Shutdown)

	router := api.NewRouter(api.Dependencies{
		Auth: api.AuthDeps{
			Auth:  authSvc,
			Users: userSvc,

			UserRepo:    repos.Users,
			Permissions: auth.NewPermissionChecker(repos.Users),
		},
		Streaming: api.StreamingDeps{
			StreamManager: streamMgr,
		},
		Catalog: api.CatalogDeps{
			Libraries:    libSvc,
			Items:        repos.Items,
			MediaStreams: repos.MediaStreams,
			Images:       repos.Images,
			ExternalIDs:  repos.ExternalIDs,
			Metadata:     repos.Metadata,
			Addons:       addons.NewService(nil, repos.StreamAddons, nil, t.TempDir(), slog.Default()),
		},
		HubTV: api.HubTVDeps{Service: hubtv.NewService(repos.HubTV,
			hubtv.LibraryCatalog{Items: repos.Items, Collections: repos.Collections, Credits: repos.MovieCredits},
			clk, time.UTC, slog.Default())},
		Providers: api.ProvidersDeps{Manager: provider.NewManager(repos.Providers, slog.Default())},
		Admin: api.AdminDeps{
			DB:       db.NewMaintenance(testutil.Driver(), database),
			Activity: db.NewActivityRepository(testutil.Driver(), database),
			Settings: repos.Settings,
		},
		Infra: api.InfraDeps{
			Version: "test",
			Logger:  slog.Default(),
		},
		Server: api.ServerDeps{
			Config:  cfg,
			DataDir: t.TempDir(),
		},
	})

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	return &streamTestApp{
		testApp: testApp{server: server},
		repos:   repos,
	}
}

func (a *streamTestApp) setupUser(t *testing.T) string {
	t.Helper()
	resp := a.do(t, "POST", "/api/v1/auth/setup", map[string]string{
		"username": "admin", "password": "admin12345",
	}, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = a.do(t, "POST", "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "admin12345",
	}, "")
	data := a.decode(t, resp)["data"].(map[string]any)
	return data["access_token"].(string)
}

func (a *streamTestApp) createItem(t *testing.T, id, container, path string) {
	t.Helper()
	now := time.Now()
	err := a.repos.Items.Create(context.Background(), &librarymodel.Item{
		ID: id, LibraryID: "lib-1", Type: "movie", Title: "Test Movie",
		SortTitle: "test movie", Container: container, Path: path,
		AddedAt: now, UpdatedAt: now, IsAvailable: true,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
}

func (a *streamTestApp) createLibrary(t *testing.T) {
	t.Helper()
	err := a.repos.Libraries.Create(context.Background(), &librarymodel.Library{
		ID: "lib-1", Name: "Movies", ContentType: "movies",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	if err != nil {
		t.Fatalf("create library: %v", err)
	}
}

func (a *streamTestApp) addStreams(t *testing.T, itemID string, streams []*librarymodel.MediaStream) {
	t.Helper()
	err := a.repos.MediaStreams.ReplaceForItem(context.Background(), itemID, streams)
	if err != nil {
		t.Fatalf("add streams: %v", err)
	}
}

// ─── Stream Info ───

func TestStreamInfo_RequiresAuth(t *testing.T) {
	app := newStreamTestApp(t)
	resp := app.do(t, "GET", "/api/v1/stream/item1/info", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestStreamInfo_ItemNotFound(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)

	resp := app.do(t, "GET", "/api/v1/stream/nonexistent/info", nil, token)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestStreamInfo_DirectPlayMP4(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)
	app.createLibrary(t)
	app.createItem(t, "movie-1", "mov,mp4,m4a,3gp,3g2,mj2", "/media/test.mp4")
	app.addStreams(t, "movie-1", []*librarymodel.MediaStream{
		{ItemID: "movie-1", StreamIndex: 0, StreamType: "video", Codec: "h264", IsDefault: true},
		{ItemID: "movie-1", StreamIndex: 1, StreamType: "audio", Codec: "aac"},
		{ItemID: "movie-1", StreamIndex: 2, StreamType: "audio", Codec: "aac", IsDefault: true},
	})

	resp := app.do(t, "GET", "/api/v1/stream/movie-1/info", nil, token)
	if resp.StatusCode != http.StatusOK {
		body := app.decode(t, resp)
		t.Fatalf("expected 200, got %d: %v", resp.StatusCode, body)
	}

	body := app.decode(t, resp)
	data := body["data"].(map[string]any)
	if data["method"] != "DirectPlay" {
		t.Errorf("expected DirectPlay, got %v", data["method"])
	}
	if data["video_codec"] != "h264" {
		t.Errorf("expected h264, got %v", data["video_codec"])
	}
	if data["default_audio"] != float64(1) {
		t.Errorf("default_audio = %v, want 1 (la segunda pista de audio)", data["default_audio"])
	}
}

func TestStreamInfo_TranscodeHEVC(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)
	app.createLibrary(t)
	app.createItem(t, "movie-2", "matroska", "/media/test.mkv")
	app.addStreams(t, "movie-2", []*librarymodel.MediaStream{
		{ItemID: "movie-2", StreamIndex: 0, StreamType: "video", Codec: "hevc", IsDefault: true},
		{ItemID: "movie-2", StreamIndex: 1, StreamType: "audio", Codec: "dts", IsDefault: true},
	})

	resp := app.do(t, "GET", "/api/v1/stream/movie-2/info", nil, token)
	if resp.StatusCode != http.StatusOK {
		body := app.decode(t, resp)
		t.Fatalf("expected 200, got %d: %v", resp.StatusCode, body)
	}

	body := app.decode(t, resp)
	data := body["data"].(map[string]any)
	if data["method"] != "Transcode" {
		t.Errorf("expected Transcode, got %v", data["method"])
	}
}

// ─── Subtitles ───

func TestSubtitles_ListEmpty(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)
	app.createLibrary(t)
	app.createItem(t, "movie-3", "mp4", "/media/test.mp4")

	resp := app.do(t, "GET", "/api/v1/stream/movie-3/subtitles", nil, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	body := app.decode(t, resp)
	if list, ok := body["data"].([]any); !ok || len(list) != 0 {
		t.Errorf("expected an empty list, got %v", body["data"])
	}
}

func TestSubtitles_ListWithTracks(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)
	app.createLibrary(t)
	app.createItem(t, "movie-4", "matroska", "/media/test.mkv")
	app.addStreams(t, "movie-4", []*librarymodel.MediaStream{
		{ItemID: "movie-4", StreamIndex: 0, StreamType: "video", Codec: "h264"},
		{ItemID: "movie-4", StreamIndex: 1, StreamType: "audio", Codec: "aac"},
		{ItemID: "movie-4", StreamIndex: 2, StreamType: "subtitle", Codec: "srt", Language: "eng", Title: "English"},
		{ItemID: "movie-4", StreamIndex: 3, StreamType: "subtitle", Codec: "ass", Language: "spa", Title: "Spanish"},
	})

	resp := app.do(t, "GET", "/api/v1/stream/movie-4/subtitles", nil, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	body := app.decode(t, resp)
	subs := body["data"].([]any)
	if len(subs) != 2 {
		t.Fatalf("expected 2 subtitle tracks, got %d", len(subs))
	}

	first := subs[0].(map[string]any)
	if first["language"] != "eng" {
		t.Errorf("expected eng, got %v", first["language"])
	}
}

// ─── Master Playlist ───

func TestMasterPlaylist_RequiresAuth(t *testing.T) {
	app := newStreamTestApp(t)
	resp := app.do(t, "GET", "/api/v1/stream/item1/master.m3u8", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestMasterPlaylist_ItemNotFound(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)

	resp := app.do(t, "GET", "/api/v1/stream/nonexistent/master.m3u8", nil, token)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestMasterPlaylist_ReturnsM3U8(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)
	app.createLibrary(t)
	app.createItem(t, "movie-5", "mp4", "/media/test.mp4")

	resp := app.do(t, "GET", "/api/v1/stream/movie-5/master.m3u8", nil, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	ct := resp.Header.Get("Content-Type")
	if ct != "application/vnd.apple.mpegurl" {
		t.Errorf("expected HLS content type, got %s", ct)
	}
	_ = resp.Body.Close()
}

// ─── Direct Play ───

func TestDirectPlay_RequiresAuth(t *testing.T) {
	app := newStreamTestApp(t)
	resp := app.do(t, "GET", "/api/v1/stream/item1/direct", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestDirectPlay_ItemNotFound(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)

	resp := app.do(t, "GET", "/api/v1/stream/nonexistent/direct", nil, token)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

// ─── Stop Session ───

func TestStopSession_RequiresAuth(t *testing.T) {
	app := newStreamTestApp(t)
	resp := app.do(t, "DELETE", "/api/v1/stream/item1/session", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestStopSession_NoActiveSession(t *testing.T) {
	app := newStreamTestApp(t)
	token := app.setupUser(t)

	resp := app.do(t, "DELETE", "/api/v1/stream/item1/session", nil, token)
	// Should succeed even if no session exists (idempotent)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("expected 204, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}
