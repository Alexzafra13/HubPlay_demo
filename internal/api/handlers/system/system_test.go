package system

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
	"hubplay/internal/sysmetrics"
	"hubplay/internal/testutil"
)

// fakeSystemStreams is a SystemStatsProvider stub for SystemHandler tests.
// Kept local to system_test.go so it doesn't collide with the streaming
// fakes that live next to stream_test.go.
type fakeSystemStreams struct {
	active    int
	max       int
	hwEnabled bool
	hwResult  stream.HWAccelResult
	cacheDir  string
}

func (f *fakeSystemStreams) ActiveTranscodes() int             { return f.active }
func (f *fakeSystemStreams) MaxTranscodeSessions() int         { return f.max }
func (f *fakeSystemStreams) HWAccelInfo() stream.HWAccelResult { return f.hwResult }
func (f *fakeSystemStreams) HWAccelEnabled() bool              { return f.hwEnabled }
func (f *fakeSystemStreams) CacheDir() string                  { return f.cacheDir }

type fakeLiveTV struct{}

func (fakeLiveTV) ActiveReencodeSessions() int { return 1 }
func (fakeLiveTV) MaxReencodeSessions() int    { return 5 }

var _ SystemStatsProvider = (*fakeSystemStreams)(nil)

// fakeSystemLibs is a LibraryStatsProvider stub. counts is keyed by
// library ID; missing IDs return 0 so the inventory rollup degrades
// cleanly when a single library can't be counted.
type fakeSystemLibs struct {
	libs     []*librarymodel.Library
	counts   map[string]int
	listErr  error
	countErr map[string]error
}

func (f *fakeSystemLibs) List(_ context.Context) ([]*librarymodel.Library, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.libs, nil
}

func (f *fakeSystemLibs) ItemCount(_ context.Context, libraryID string) (int, error) {
	if err := f.countErr[libraryID]; err != nil {
		return 0, err
	}
	return f.counts[libraryID], nil
}

var _ LibraryStatsProvider = (*fakeSystemLibs)(nil)

// fakeHost is a HostInfoProvider stub returning a canned snapshot.
// Lets the handler tests assert that the host section serialises
// correctly without spinning a real gopsutil sampler.
type fakeHost struct {
	snap sysmetrics.HostInfo
}

func (f *fakeHost) Snapshot() sysmetrics.HostInfo { return f.snap }

var _ HostInfoProvider = (*fakeHost)(nil)

func newQuietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// systemStatsResponse mirrors the wire shape just enough for assertions.
// Kept private so production code can't be tempted to import the test
// type as a contract.
type systemStatsResponse struct {
	Data struct {
		Server struct {
			Version       string `json:"version"`
			GoVersion     string `json:"go_version"`
			UptimeSeconds int64  `json:"uptime_seconds"`
			BindAddress   string `json:"bind_address"`
			BaseURL       string `json:"base_url"`
			MDNSURL       string `json:"mdns_url"`
			Timezone      string `json:"timezone"`
		} `json:"server"`
		Database struct {
			OK        bool   `json:"ok"`
			Path      string `json:"path"`
			SizeBytes int64  `json:"size_bytes"`
			Error     string `json:"error,omitempty"`
		} `json:"database"`
		FFmpeg struct {
			Found             bool     `json:"found"`
			Path              string   `json:"path"`
			HWAccelEnabled    bool     `json:"hw_accel_enabled"`
			HWAccelsAvailable []string `json:"hw_accels_available"`
			HWAccelSelected   string   `json:"hw_accel_selected"`
		} `json:"ffmpeg"`
		Runtime struct {
			Goroutines    int   `json:"goroutines"`
			MemoryAllocMB int64 `json:"memory_alloc_mb"`
			CPUCount      int   `json:"cpu_count"`
		} `json:"runtime"`
		Streaming struct {
			TranscodeSessionsActive int `json:"transcode_sessions_active"`
			TranscodeSessionsMax    int `json:"transcode_sessions_max"`
			ChannelTranscodesActive int `json:"channel_transcodes_active"`
			ChannelTranscodesMax    int `json:"channel_transcodes_max"`
		} `json:"streaming"`
		Storage struct {
			ImageDirPath        string `json:"image_dir_path"`
			ImageDirBytes       int64  `json:"image_dir_bytes"`
			TranscodeCachePath  string `json:"transcode_cache_path"`
			TranscodeCacheBytes int64  `json:"transcode_cache_bytes"`
		} `json:"storage"`
		Libraries struct {
			Total      int `json:"total"`
			ItemsTotal int `json:"items_total"`
			ByType     []struct {
				ContentType string `json:"content_type"`
				Count       int    `json:"count"`
				Items       int    `json:"items"`
			} `json:"by_type"`
		} `json:"libraries"`
		Host struct {
			CPUModel            string  `json:"cpu_model"`
			CPUCoresPhysical    int     `json:"cpu_cores_physical"`
			CPUCoresLogical     int     `json:"cpu_cores_logical"`
			CPUPercent          float64 `json:"cpu_percent"`
			RAMTotalBytes       uint64  `json:"ram_total_bytes"`
			RAMUsedBytes        uint64  `json:"ram_used_bytes"`
			GPUModel            string  `json:"gpu_model"`
			GPUMemoryTotalBytes uint64  `json:"gpu_memory_total_bytes"`
			GPUDriverVersion    string  `json:"gpu_driver_version"`
		} `json:"host"`
	} `json:"data"`
}

func decodeStats(t *testing.T, body io.Reader) systemStatsResponse {
	t.Helper()
	var out systemStatsResponse
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func TestSystemHandler_Stats_ReportsServerAndRuntime(t *testing.T) {
	database := testutil.NewTestDB(t)
	streams := &fakeSystemStreams{
		active:    2,
		max:       8,
		hwEnabled: true,
		hwResult: stream.HWAccelResult{
			Available: []stream.HWAccelType{stream.HWAccelVAAPI, stream.HWAccelQSV},
			Selected:  stream.HWAccelVAAPI,
			Encoder:   "h264_vaapi",
		},
		cacheDir: t.TempDir(),
	}
	imageDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "hubplay.db")
	// Touch the DB file so size readout returns >0 — the in-memory test
	// DB's path is empty, so we point dbPath at a separate sentinel file.
	if err := os.WriteFile(dbPath, []byte("not a real sqlite db, just bytes"), 0o600); err != nil {
		t.Fatalf("seed db file: %v", err)
	}

	h := NewSystemHandler(SystemHandlerConfig{
		LiveTV:         fakeLiveTV{},
		Health:         db.NewMaintenance(testutil.Driver(), database),
		Activity:       db.NewActivityRepository(testutil.Driver(), database),
		Streams:        streams,
		ImageDir:       imageDir,
		DBPath:         dbPath,
		BindAddress:    "0.0.0.0:8096",
		BaseURLDefault: "https://hubplay.example.com",
		Version:        "test-9.9.9",
		Logger:         newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d, body: %s", rr.Code, rr.Body.String())
	}

	out := decodeStats(t, rr.Body)
	if out.Data.Server.Version != "test-9.9.9" {
		t.Errorf("version: %q", out.Data.Server.Version)
	}
	if out.Data.Server.GoVersion == "" {
		t.Errorf("go_version should be populated")
	}
	if out.Data.Database.OK != true {
		t.Errorf("database should report OK on healthy test DB, got error %q", out.Data.Database.Error)
	}
	if out.Data.Database.Path != dbPath {
		t.Errorf("database.path: %q want %q", out.Data.Database.Path, dbPath)
	}
	if out.Data.Database.SizeBytes <= 0 {
		t.Errorf("database.size_bytes should reflect file size, got %d", out.Data.Database.SizeBytes)
	}
	if out.Data.Streaming.TranscodeSessionsActive != 2 {
		t.Errorf("transcode active: %d", out.Data.Streaming.TranscodeSessionsActive)
	}
	if out.Data.Streaming.TranscodeSessionsMax != 8 {
		t.Errorf("transcode max: %d", out.Data.Streaming.TranscodeSessionsMax)
	}
	if s := out.Data.Streaming; s.ChannelTranscodesActive != 1 || s.ChannelTranscodesMax != 5 {
		t.Errorf("canales: %d de %d", s.ChannelTranscodesActive, s.ChannelTranscodesMax)
	}
	if out.Data.FFmpeg.HWAccelSelected != "vaapi" {
		t.Errorf("hw selected: %q", out.Data.FFmpeg.HWAccelSelected)
	}
	if len(out.Data.FFmpeg.HWAccelsAvailable) != 2 {
		t.Errorf("hw available: %v", out.Data.FFmpeg.HWAccelsAvailable)
	}
	if out.Data.Storage.ImageDirPath != imageDir {
		t.Errorf("image_dir_path: %q", out.Data.Storage.ImageDirPath)
	}
	if out.Data.Storage.TranscodeCachePath != streams.cacheDir {
		t.Errorf("transcode_cache_path: %q", out.Data.Storage.TranscodeCachePath)
	}
	if out.Data.Runtime.CPUCount <= 0 {
		t.Errorf("cpu_count should be > 0, got %d", out.Data.Runtime.CPUCount)
	}
	if out.Data.Server.BindAddress != "0.0.0.0:8096" {
		t.Errorf("bind_address: %q", out.Data.Server.BindAddress)
	}
	if out.Data.Server.BaseURL != "https://hubplay.example.com" {
		t.Errorf("base_url: %q", out.Data.Server.BaseURL)
	}
	if out.Data.Server.Timezone == "" {
		t.Errorf("timezone should be populated")
	}
	if !out.Data.FFmpeg.HWAccelEnabled {
		t.Errorf("hw_accel_enabled should mirror the streams provider's flag")
	}
}

func TestSystemHandler_Stats_ReportsDBError(t *testing.T) {
	database := testutil.NewTestDB(t)
	_ = database.Close() // induce a Ping() error.

	h := NewSystemHandler(SystemHandlerConfig{
		Health:   db.NewMaintenance(testutil.Driver(), database),
		Activity: db.NewActivityRepository(testutil.Driver(), database),
		Version:  "v",
		Logger:   newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("handler should still return 200 on DB error (panel renders the badge), got %d", rr.Code)
	}
	out := decodeStats(t, rr.Body)
	if out.Data.Database.OK {
		t.Errorf("database.ok should be false on closed DB")
	}
	if out.Data.Database.Error == "" {
		t.Errorf("database.error should be populated on closed DB")
	}
}

func TestSystemHandler_Stats_NilStreams_ZeroEverything(t *testing.T) {
	database := testutil.NewTestDB(t)
	h := NewSystemHandler(SystemHandlerConfig{
		Health:   db.NewMaintenance(testutil.Driver(), database),
		Activity: db.NewActivityRepository(testutil.Driver(), database),
		Version:  "v",
		Logger:   newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	out := decodeStats(t, rr.Body)
	if out.Data.Streaming.TranscodeSessionsActive != 0 {
		t.Errorf("active should be 0, got %d", out.Data.Streaming.TranscodeSessionsActive)
	}
	if out.Data.Streaming.TranscodeSessionsMax != 0 {
		t.Errorf("max should be 0, got %d", out.Data.Streaming.TranscodeSessionsMax)
	}
	if out.Data.FFmpeg.HWAccelSelected != "" {
		t.Errorf("no streams provider should yield empty hw selected, got %q", out.Data.FFmpeg.HWAccelSelected)
	}
}

func TestSystemHandler_Stats_DirSizeWalksImageDir(t *testing.T) {
	database := testutil.NewTestDB(t)
	imageDir := t.TempDir()

	// Seed a few files of known size across two subdirs.
	if err := os.MkdirAll(filepath.Join(imageDir, "movies", "primary"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(imageDir, "a.jpg"), make([]byte, 1024), 0o644); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if err := os.WriteFile(filepath.Join(imageDir, "movies", "primary", "b.jpg"), make([]byte, 2048), 0o644); err != nil {
		t.Fatalf("write b: %v", err)
	}

	h := NewSystemHandler(SystemHandlerConfig{
		Health:   db.NewMaintenance(testutil.Driver(), database),
		Activity: db.NewActivityRepository(testutil.Driver(), database),
		ImageDir: imageDir,
		Version:  "v",
		Logger:   newQuietLogger(),
	})

	imageBytes := func() int64 {
		rr := httptest.NewRecorder()
		h.Stats(rr, httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil))
		return decodeStats(t, rr.Body).Data.Storage.ImageDirBytes
	}
	imageBytes()
	h.imageSize.mu.Lock()
	running := h.imageSize.running
	h.imageSize.mu.Unlock()
	if running != nil {
		<-running
	}
	if got := imageBytes(); got != 1024+2048 {
		t.Errorf("image_dir_bytes: %d want %d", got, 1024+2048)
	}
	// No la recorre otra vez en cada petición.
	if err := os.WriteFile(filepath.Join(imageDir, "c.jpg"), make([]byte, 10), 0o644); err != nil {
		t.Fatal(err)
	}
	imageBytes()
	if h.imageSize.running != nil {
		t.Error("ha vuelto a medir la carpeta")
	}
}

func TestSystemHandler_Stats_MissingImageDir_ZeroBytes(t *testing.T) {
	database := testutil.NewTestDB(t)
	// Deliberately point at a non-existent path. dirSizeOrZero must
	// swallow ErrNotExist and return 0 (typical first-boot scenario).
	h := NewSystemHandler(SystemHandlerConfig{
		Health:   db.NewMaintenance(testutil.Driver(), database),
		Activity: db.NewActivityRepository(testutil.Driver(), database),
		ImageDir: filepath.Join(t.TempDir(), "does-not-exist"),
		Version:  "v",
		Logger:   newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d, body: %s", rr.Code, rr.Body.String())
	}
	out := decodeStats(t, rr.Body)
	if out.Data.Storage.ImageDirBytes != 0 {
		t.Errorf("missing dir should yield 0 bytes, got %d", out.Data.Storage.ImageDirBytes)
	}
}

func TestSystemHandler_Stats_LibrariesRollup(t *testing.T) {
	database := testutil.NewTestDB(t)

	libs := &fakeSystemLibs{
		libs: []*librarymodel.Library{
			{ID: "a", ContentType: "movies"},
			{ID: "b", ContentType: "movies"},
			{ID: "c", ContentType: "shows"},
			{ID: "d", ContentType: "livetv"},
		},
		counts: map[string]int{
			"a": 120,
			"b": 80,
			"c": 30,
			"d": 240,
		},
	}

	h := NewSystemHandler(SystemHandlerConfig{
		Health:    db.NewMaintenance(testutil.Driver(), database),
		Activity:  db.NewActivityRepository(testutil.Driver(), database),
		Libraries: libs,
		Version:   "v",
		Logger:    newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)

	out := decodeStats(t, rr.Body)
	if out.Data.Libraries.Total != 4 {
		t.Errorf("libraries.total: %d want 4", out.Data.Libraries.Total)
	}
	if out.Data.Libraries.ItemsTotal != 470 {
		t.Errorf("libraries.items_total: %d want 470", out.Data.Libraries.ItemsTotal)
	}
	if len(out.Data.Libraries.ByType) != 3 {
		t.Fatalf("libraries.by_type: want 3 buckets, got %d", len(out.Data.Libraries.ByType))
	}

	// Sorted alphabetically: livetv, movies, shows.
	wantOrder := []string{"livetv", "movies", "shows"}
	for i, want := range wantOrder {
		if out.Data.Libraries.ByType[i].ContentType != want {
			t.Errorf("by_type[%d].content_type: %q want %q", i, out.Data.Libraries.ByType[i].ContentType, want)
		}
	}

	// Movies bucket should aggregate both libraries.
	for _, b := range out.Data.Libraries.ByType {
		if b.ContentType == "movies" {
			if b.Count != 2 || b.Items != 200 {
				t.Errorf("movies bucket: count=%d items=%d, want 2/200", b.Count, b.Items)
			}
		}
	}
}

func TestSystemHandler_Stats_LibrariesRollup_SkipsCountErrors(t *testing.T) {
	// One library's ItemCount fails — the rollup should still report the
	// other ones cleanly and never 500 the panel.
	database := testutil.NewTestDB(t)

	libs := &fakeSystemLibs{
		libs: []*librarymodel.Library{
			{ID: "ok", ContentType: "movies"},
			{ID: "broken", ContentType: "movies"},
		},
		counts: map[string]int{"ok": 50},
		countErr: map[string]error{
			"broken": errors.New("simulated counter error"),
		},
	}

	h := NewSystemHandler(SystemHandlerConfig{
		Health:    db.NewMaintenance(testutil.Driver(), database),
		Activity:  db.NewActivityRepository(testutil.Driver(), database),
		Libraries: libs,
		Version:   "v",
		Logger:    newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("partial-failure rollup must still 200, got %d", rr.Code)
	}
	out := decodeStats(t, rr.Body)
	if out.Data.Libraries.Total != 2 {
		t.Errorf("total libs counted regardless of count error: got %d want 2", out.Data.Libraries.Total)
	}
	if out.Data.Libraries.ItemsTotal != 50 {
		t.Errorf("only the working library contributes items: got %d want 50", out.Data.Libraries.ItemsTotal)
	}
}

// La serie sale seguida: un hueco se vería como un corte en la gráfica. Cada
// día trae sus títulos, los episodios juntos en su serie y con quién los vio.
func TestSystemHandler_StreamActivity(t *testing.T) {
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	ctx := context.Background()
	now := time.Now().UTC()

	for _, id := range []string{"ana", "luis"} {
		if err := repos.Users.Create(ctx, &authmodel.User{
			ID: id, Username: id, DisplayName: strings.ToUpper(id), PasswordHash: "h",
			Role: "user", CreatedAt: now, IsActive: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{
		ID: "lib-1", Name: "L", ContentType: "shows", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	item := func(id, parent, kind string, available bool) {
		t.Helper()
		if err := repos.Items.Create(ctx, &librarymodel.Item{
			ID: id, LibraryID: "lib-1", ParentID: parent, Type: kind, Title: id, SortTitle: id,
			AddedAt: now, UpdatedAt: now, IsAvailable: available,
		}); err != nil {
			t.Fatal(err)
		}
	}
	item("serie", "", "series", true)
	item("temporada", "serie", "season", true)
	item("ep-1", "temporada", "episode", true)
	item("ep-2", "temporada", "episode", true)
	item("peli", "", "movie", true)
	item("borrada", "", "movie", false)
	if err := repos.Images.Create(ctx, &librarymodel.Image{
		ID: "img-1", ItemID: "peli", Type: "primary", Path: "/api/v1/images/file/img-1", IsPrimary: true, AddedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Channels.ReplaceForLibrary(ctx, "lib-1", []*iptvmodel.Channel{
		{ID: "c-1", LibraryID: "lib-1", Name: "La 1", LogoURL: "http://x/l.png", StreamURL: "http://x/1", IsActive: true, AddedAt: now},
	}); err != nil {
		t.Fatal(err)
	}

	activity := db.NewActivityRepository(testutil.Driver(), database)
	watch := func(at time.Time, userID, kind, id, title string, seconds int64) {
		t.Helper()
		if err := activity.AddWatchTime(ctx, at, []librarymodel.WatchedTime{
			{UserID: userID, Kind: kind, MediaID: id, Title: title, Seconds: seconds},
		}); err != nil {
			t.Fatal(err)
		}
	}
	watch(now, "ana", "item", "ep-1", "", 30*60)
	watch(now, "ana", "item", "ep-2", "", 19*60+30)
	watch(now, "luis", "item", "ep-1", "", 30)
	watch(now, "ana", "item", "peli", "", 60*60)
	watch(now, "ana", "item", "peli", "", 60*60) // se suma a lo anterior
	watch(now, "ana", "item", "borrada", "", 10*60)
	watch(now, "luis", "channel", "La 1", "La 1", 40*60)
	watch(now, "luis", "peer", "amigo/1", "Otra", 5*60)
	watch(now, "luis", "peer", "amigo/2", "Otra", 5*60)
	watch(now, "peer:amigo", "item", "peli", "", 60*60) // no es de esta casa
	watch(now.AddDate(0, 0, -3), "ana", "item", "peli", "", 60*60)

	h := NewSystemHandler(SystemHandlerConfig{
		Activity: activity, Images: repos.Images, Users: repos.Users, Logger: newQuietLogger(),
	})
	rr := httptest.NewRecorder()
	h.StreamActivity(rr, httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stream-activity?days=3", nil))
	var resp struct {
		Data struct {
			Days    int            `json:"days"`
			Buckets []activityDay  `json:"buckets"`
			Users   []activityUser `json:"users"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	days := resp.Data.Buckets
	if resp.Data.Days != 3 || len(days) != 3 || days[0].WatchMinutes != 0 || days[2].Date != now.Format(time.DateOnly) {
		t.Fatalf("días = %+v, quiero tres seguidos hasta hoy", days)
	}
	if days[2].WatchMinutes != 230 || days[2].SessionCount != 6 {
		t.Errorf("hoy = %d min, %d vídeos; quiero 230 y 6", days[2].WatchMinutes, days[2].SessionCount)
	}
	want := []activityItem{
		{ID: "peli", Type: "movie", Title: "peli", PosterURL: "/api/v1/images/file/img-1", Minutes: 120, UserIDs: []string{"ana"}},
		{ID: "serie", Type: "series", Title: "serie", Minutes: 50, UserIDs: []string{"ana", "luis"}},
		{ID: "channel:La 1", Type: "channel", Title: "La 1", PosterURL: "/api/v1/channels/c-1/logo", Minutes: 40, UserIDs: []string{"luis"}},
		{ID: "peer:Otra", Type: "peer", Title: "Otra", Minutes: 10, UserIDs: []string{"luis"}},
	}
	if !reflect.DeepEqual(days[2].Items, want) {
		t.Errorf("títulos = %+v\nquiero %+v", days[2].Items, want)
	}
	if len(resp.Data.Users) != 2 {
		t.Errorf("personas = %+v, quiero dos", resp.Data.Users)
	}

	if n, err := activity.PruneWatchLogBefore(ctx, now.AddDate(0, 0, -1)); err != nil || n != 1 {
		t.Errorf("borradas = %d (%v), quiero solo la de hace tres días", n, err)
	}
}

// TestSystemHandler_Stats_HostBlock_SerialisesAllFields covers the
// admin "Host" card wire shape. The handler must not silently swallow
// any sysmetrics snapshot field — the panel reads each one directly
// and missing values would render as dashes for no reason.
func TestSystemHandler_Stats_HostBlock_SerialisesAllFields(t *testing.T) {
	database := testutil.NewTestDB(t)
	host := &fakeHost{snap: sysmetrics.HostInfo{
		CPUModel:            "AMD Ryzen 5 5600 6-Core Processor",
		CPUCoresPhysical:    6,
		CPUCoresLogical:     12,
		CPUPercent:          42.5,
		RAMTotalBytes:       16 * 1024 * 1024 * 1024,
		RAMUsedBytes:        4 * 1024 * 1024 * 1024,
		GPUModel:            "NVIDIA GeForce GTX 1660",
		GPUMemoryTotalBytes: 6 * 1024 * 1024 * 1024,
		GPUDriverVersion:    "560.35.03",
	}}
	h := NewSystemHandler(SystemHandlerConfig{
		Health:   db.NewMaintenance(testutil.Driver(), database),
		Activity: db.NewActivityRepository(testutil.Driver(), database),
		Host:     host,
		Logger:   newQuietLogger(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}
	got := decodeStats(t, rr.Body).Data.Host
	if got.CPUModel != "AMD Ryzen 5 5600 6-Core Processor" {
		t.Errorf("cpu_model = %q", got.CPUModel)
	}
	if got.CPUCoresPhysical != 6 || got.CPUCoresLogical != 12 {
		t.Errorf("cores: p=%d l=%d, want 6/12", got.CPUCoresPhysical, got.CPUCoresLogical)
	}
	if got.CPUPercent != 42.5 {
		t.Errorf("cpu_percent = %f, want 42.5", got.CPUPercent)
	}
	if got.RAMTotalBytes == 0 || got.RAMUsedBytes == 0 {
		t.Errorf("ram missing: total=%d used=%d", got.RAMTotalBytes, got.RAMUsedBytes)
	}
	if got.GPUModel != "NVIDIA GeForce GTX 1660" {
		t.Errorf("gpu_model = %q", got.GPUModel)
	}
	if got.GPUDriverVersion != "560.35.03" {
		t.Errorf("gpu_driver_version = %q", got.GPUDriverVersion)
	}
}

// TestSystemHandler_Stats_HostBlock_AbsentProviderEmitsZeroes pins the
// nil-host degradation contract: a test rig / minimal startup that
// doesn't wire HostInfoProvider gets a zero-value host section, not a
// 500. The frontend renders dashes for empty rows.
func TestSystemHandler_Stats_HostBlock_AbsentProviderEmitsZeroes(t *testing.T) {
	h := NewSystemHandler(SystemHandlerConfig{
		Health: db.NewMaintenance(testutil.Driver(), testutil.NewTestDB(t)),
		Host:   nil, // explicit — same shape the test rigs use
		Logger: newQuietLogger(),
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}
	host := decodeStats(t, rr.Body).Data.Host
	if host.CPUModel != "" || host.GPUModel != "" || host.RAMTotalBytes != 0 || host.CPUPercent != 0 {
		t.Errorf("nil host provider should yield zero-value section; got %+v", host)
	}
}

func TestSystemHandler_Stats_MDNSURL_PresentWhenConfigured(t *testing.T) {
	h := NewSystemHandler(SystemHandlerConfig{
		Health:  db.NewMaintenance(testutil.Driver(), testutil.NewTestDB(t)),
		MDNSURL: "http://hubplay.local:8096",
		Logger:  newQuietLogger(),
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}
	got := decodeStats(t, rr.Body).Data.Server.MDNSURL
	if got != "http://hubplay.local:8096" {
		t.Errorf("mdns_url: got %q, want %q", got, "http://hubplay.local:8096")
	}
}

func TestSystemHandler_Stats_MDNSURL_OmittedWhenEmpty(t *testing.T) {
	// Cuando el operador desactiva mDNS en config el caller construye
	// MDNSURL="". El wire debe omitir el campo (json:omitempty) para que
	// el panel no pinte la tarjeta de compartir.
	h := NewSystemHandler(SystemHandlerConfig{
		Health:  db.NewMaintenance(testutil.Driver(), testutil.NewTestDB(t)),
		MDNSURL: "",
		Logger:  newQuietLogger(),
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/stats", nil)
	rr := httptest.NewRecorder()
	h.Stats(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}
	// Verifico ausencia en el JSON crudo — omitempty debería dejar el
	// campo fuera, no como "mdns_url":"".
	if strings.Contains(rr.Body.String(), `"mdns_url"`) {
		t.Errorf("expected mdns_url to be omitted from JSON, body=%s", rr.Body.String())
	}
}
