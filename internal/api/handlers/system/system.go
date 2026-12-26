package system

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"hubplay/internal/api/handlers"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
	"hubplay/internal/sysmetrics"
)

// SystemStatsProvider is the slice of the stream manager the system handler
// reads. Defined as an interface so tests can substitute a fake without
// pulling in a real Manager.
type SystemStatsProvider interface {
	ActiveTranscodes() int
	MaxTranscodeSessions() int
	HWAccelInfo() stream.HWAccelResult
	HWAccelEnabled() bool
	CacheDir() string
}

// LiveTVStatsProvider: los canales que se recodifican, con su propio tope.
type LiveTVStatsProvider interface {
	ActiveReencodeSessions() int
	MaxReencodeSessions() int
}

// HostInfoProvider is the slice of the sysmetrics sampler the system
// handler reads. Pulled out as an interface so tests pass a fake
// snapshot without spinning a real sampler + gopsutil probes. Nil
// providers are valid — the handler emits zero values, the panel
// renders blank cells.
type HostInfoProvider interface {
	// Snapshot returns the latest probed host info (CPU model, %, RAM,
	// GPU, ...). Implementations must be safe for concurrent reads.
	Snapshot() sysmetrics.HostInfo
}

// LibraryStatsProvider is the slice of the library service the system
// handler needs to render the "Inventory" rollup (libraries by type +
// total items). Kept tiny so test fakes don't have to mock the entire
// LibraryService surface.
type LibraryStatsProvider interface {
	List(ctx context.Context) ([]*librarymodel.Library, error)
	ItemCount(ctx context.Context, libraryID string) (int, error)
}

// SystemHandler powers the admin "System" panel: a single rich snapshot of
// everything the operator wants at a glance — version, uptime, DB health,
// FFmpeg + accelerators, runtime memory/goroutines, streaming session
// counts and on-disk cache sizes.
//
// It is deliberately separate from the public /health endpoint:
//   - /health is a liveness probe used by Docker / k8s and must stay tiny
//     and shape-stable so ops tooling doesn't break.
//   - /admin/system/stats is admin-only, can grow over time, and returns
//     types that match what the React panel actually consumes.
type SystemHandler struct {
	health         db.HealthChecker // optional — nil makes the DB.OK field stay false without erroring
	activity       activityRepo     // optional — nil makes StreamActivity return 503
	images         posterRepo       // optional — nil: sin carátulas
	users          userLookup       // optional — nil: sin quién lo vio
	streams        SystemStatsProvider
	liveTV         LiveTVStatsProvider // optional — nil: sin canales
	libs           LibraryStatsProvider
	settings       SettingsReader
	host           HostInfoProvider // optional — nil disables the host section
	imageDir       string           // <dataDir>/images
	imageSize      dirSize
	cacheSize      dirSize
	dbPath         string // raw SQLite file path; "" disables disk size readout
	bind           string // configured listen address (host:port). Empty hides.
	baseURLDefault string // YAML fallback for server.base_url (overridden by app_settings).
	mdnsURL        string // "http://<host>.local:<port>" o "" si mDNS off.
	startedAt      time.Time
	version        string
	commit         string
	buildDate      string
	logger         *slog.Logger
}

// activityRepo es el contrato estrecho que SystemHandler usa del repo
// de activity. Interface
// local (en lugar del `*db.ActivityRepository` concreto) para cerrar
// la "doble expresión" del contrato — olor H fase 2 del audit.
type activityRepo interface {
	DailyWatchActivity(ctx context.Context, since time.Time) ([]librarymodel.DailyWatchRow, error)
}

type userLookup interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
}

type posterRepo interface {
	GetPrimaryURLs(ctx context.Context, itemIDs []string) (map[string]map[string]librarymodel.PrimaryImageRef, error)
}

// SettingsReader is the slice of the settings repository system + other
// handlers need to layer YAML defaults under DB overrides. Pulled
// out as an interface so test fakes don't need to spin a real DB just
// to assert behaviour around effective base_url etc.
type SettingsReader interface {
	GetOr(ctx context.Context, key, def string) (string, error)
}

// SystemHandlerConfig is the constructor's "named arguments" struct. As
// the dependency list grew past five it became hard to read at the call
// site — a tagged struct keeps the wiring readable and lets future
// fields land without a signature change.
type SystemHandlerConfig struct {
	// Health is the DB liveness probe for the admin Stats panel.
	// Optional — nil leaves DB.OK = false and DB.Error empty.
	Health db.HealthChecker
	// Activity is the typed repo backing StreamActivity. Optional — nil
	// makes it return 503 rather than panic.
	Activity       activityRepo
	Images         posterRepo
	Users          userLookup
	Streams        SystemStatsProvider
	LiveTV         LiveTVStatsProvider
	Libraries      LibraryStatsProvider
	Settings       SettingsReader
	Host           HostInfoProvider // optional — nil emits a zero-value host section
	ImageDir       string
	DBPath         string
	BindAddress    string
	BaseURLDefault string // YAML / env value; runtime override lives in app_settings.
	// MDNSURL es el URL completo "http://<host>.local:<port>" que el
	// announcer publica. Vacía cuando mDNS está deshabilitado — el
	// caller (main.go) decide si construirla.
	MDNSURL   string
	Version   string
	Commit    string // git short SHA inyectado en build
	BuildDate string // RFC3339 del build inyectado en build
	Logger    *slog.Logger
}

// NewSystemHandler wires the dependencies. Any of the optional fields
// (streams, libraries, dirs, paths, settings) may be zero — the
// corresponding fields in the response are then reported as empty
// rather than erroring out, so a stripped-down test rig can still call
// Stats.
func NewSystemHandler(cfg SystemHandlerConfig) *SystemHandler {
	return &SystemHandler{
		health:         cfg.Health,
		activity:       cfg.Activity,
		images:         cfg.Images,
		users:          cfg.Users,
		streams:        cfg.Streams,
		liveTV:         cfg.LiveTV,
		libs:           cfg.Libraries,
		settings:       cfg.Settings,
		host:           cfg.Host,
		imageDir:       cfg.ImageDir,
		dbPath:         cfg.DBPath,
		bind:           cfg.BindAddress,
		baseURLDefault: cfg.BaseURLDefault,
		mdnsURL:        cfg.MDNSURL,
		startedAt:      time.Now(),
		version:        cfg.Version,
		commit:         cfg.Commit,
		buildDate:      cfg.BuildDate,
		logger:         cfg.Logger.With("module", "system-handler"),
	}
}

// effectiveBaseURL is the runtime-resolved public URL: app_settings
// override if the admin set one in the panel, YAML / env value
// otherwise. Reads on every request — base URL changes are rare
// enough that one extra SQLite point query per /admin/system/stats
// call is invisible.
func (h *SystemHandler) effectiveBaseURL(ctx context.Context) string {
	if h.settings == nil {
		return h.baseURLDefault
	}
	value, err := h.settings.GetOr(ctx, "server.base_url", h.baseURLDefault)
	if err != nil {
		// Log but don't fail — the YAML default already came back as
		// the fallback so the response stays correct.
		h.logger.Warn("read base_url override", "error", err)
		return h.baseURLDefault
	}
	return value
}

// Stats returns the rich system snapshot. Admin-only — the router gates
// the route with auth.RequireAdmin so this handler can trust the caller.
func (h *SystemHandler) Stats(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	tz := "UTC"
	if loc := now.Location(); loc != nil {
		tz = loc.String()
	}
	out := systemStats{
		Server: serverStats{
			Version:       h.version,
			Commit:        h.commit,
			BuildDate:     h.buildDate,
			GoVersion:     runtime.Version(),
			StartedAt:     h.startedAt,
			UptimeSeconds: int64(time.Since(h.startedAt).Seconds()),
			BindAddress:   h.bind,
			BaseURL:       h.effectiveBaseURL(r.Context()),
			MDNSURL:       h.mdnsURL,
			ServerTime:    now,
			Timezone:      tz,
		},
	}

	// ── Database ───────────────────────────────────────────────────────
	out.Database.Path = h.dbPath
	if h.health != nil {
		if err := h.health.PingContext(r.Context()); err != nil {
			out.Database.OK = false
			out.Database.Error = err.Error()
		} else {
			out.Database.OK = true
		}
	}
	if h.dbPath != "" {
		out.Database.SizeBytes = sqliteFileSize(h.dbPath)
	}

	// ── FFmpeg + HW accel ──────────────────────────────────────────────
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		out.FFmpeg.Found = true
		out.FFmpeg.Path = path
	}
	if h.streams != nil {
		out.FFmpeg.HWAccelEnabled = h.streams.HWAccelEnabled()
		hw := h.streams.HWAccelInfo()
		out.FFmpeg.HWAccelSelected = string(hw.Selected)
		out.FFmpeg.HWAccelEncoder = hw.Encoder
		out.FFmpeg.HWAccelDevice = hw.Device
		out.FFmpeg.HWAccelFallbackReason = hw.FallbackReason
		out.FFmpeg.HWAccelsAvailable = make([]string, 0, len(hw.Available))
		for _, a := range hw.Available {
			out.FFmpeg.HWAccelsAvailable = append(out.FFmpeg.HWAccelsAvailable, string(a))
		}
	} else {
		out.FFmpeg.HWAccelsAvailable = []string{}
	}

	// ── Go runtime ─────────────────────────────────────────────────────
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	out.Runtime = runtimeStats{
		Goroutines:    runtime.NumGoroutine(),
		MemoryAllocMB: int64(mem.Alloc / 1024 / 1024),
		MemorySysMB:   int64(mem.Sys / 1024 / 1024),
		GCPauseMS:     int64(mem.PauseTotalNs / 1_000_000),
		NumGC:         mem.NumGC,
		CPUCount:      runtime.NumCPU(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
	}

	// ── Streaming ──────────────────────────────────────────────────────
	if h.streams != nil {
		out.Streaming.TranscodeSessionsActive = h.streams.ActiveTranscodes()
		out.Streaming.TranscodeSessionsMax = h.streams.MaxTranscodeSessions()
	}
	if h.liveTV != nil {
		out.Streaming.ChannelTranscodesActive = h.liveTV.ActiveReencodeSessions()
		out.Streaming.ChannelTranscodesMax = h.liveTV.MaxReencodeSessions()
	}

	// ── Host (CPU%, RAM, model strings) ────────────────────────────────
	// Provided by internal/sysmetrics if wired; otherwise the section
	// stays empty and the panel renders dashes. The handler intentionally
	// doesn't probe directly — gopsutil's CPU% needs a delta window the
	// handler can't reasonably hold, so the sampler does it in the
	// background and we just read its atomic snapshot here.
	if h.host != nil {
		snap := h.host.Snapshot()
		out.Host = hostStats{
			CPUModel:            snap.CPUModel,
			CPUCoresPhysical:    snap.CPUCoresPhysical,
			CPUCoresLogical:     snap.CPUCoresLogical,
			CPUPercent:          snap.CPUPercent,
			RAMTotalBytes:       snap.RAMTotalBytes,
			RAMUsedBytes:        snap.RAMUsedBytes,
			GPUModel:            snap.GPUModel,
			GPUMemoryTotalBytes: snap.GPUMemoryTotalBytes,
			GPUDriverVersion:    snap.GPUDriverVersion,
		}
	}

	// ── Storage ────────────────────────────────────────────────────────
	if h.imageDir != "" {
		out.Storage.ImageDirPath = h.imageDir
		out.Storage.ImageDirBytes = h.imageSize.get(h.imageDir, h.logger)
	}
	if h.streams != nil {
		if cache := h.streams.CacheDir(); cache != "" {
			out.Storage.TranscodeCachePath = cache
			out.Storage.TranscodeCacheBytes = h.cacheSize.get(cache, h.logger)
		}
	}

	// ── Libraries (inventory rollup) ───────────────────────────────────
	out.Libraries = h.collectLibraryStats(r.Context())

	handlers.RespondData(w, http.StatusOK, out)
}

// (e.g. test rigs). The frontend renders an empty inventory placeholder
// in that case.
func (h *SystemHandler) collectLibraryStats(ctx context.Context) libraryStats {
	out := libraryStats{ByType: []libraryTypeStats{}}
	if h.libs == nil {
		return out
	}

	libs, err := h.libs.List(ctx)
	if err != nil {
		h.logger.Debug("system: library list failed", "error", err)
		return out
	}

	// Aggregate by content_type. Map for the accumulation phase only;
	// converted to a sorted slice before returning so the JSON ordering
	// is stable across requests.
	byType := make(map[string]*libraryTypeStats, 4)
	for _, lib := range libs {
		out.Total++
		entry, ok := byType[lib.ContentType]
		if !ok {
			entry = &libraryTypeStats{ContentType: lib.ContentType}
			byType[lib.ContentType] = entry
		}
		entry.Count++

		count, err := h.libs.ItemCount(ctx, lib.ID)
		if err != nil {
			// Skip this library's contribution rather than 500 the whole
			// snapshot. Image scanner / preflight bugs that wedge a single
			// library shouldn't take the panel down.
			h.logger.Debug("system: item count failed", "library", lib.ID, "error", err)
			continue
		}
		entry.Items += count
		out.ItemsTotal += count
	}

	out.ByType = make([]libraryTypeStats, 0, len(byType))
	for _, e := range byType {
		out.ByType = append(out.ByType, *e)
	}
	sort.Slice(out.ByType, func(i, j int) bool {
		return out.ByType[i].ContentType < out.ByType[j].ContentType
	})
	return out
}

// dirSizeTTL: el panel pregunta cada 30 s y recorrer 30.000 carátulas cuesta
// medio segundo en un SSD y mucho más en un disco duro.
const dirSizeTTL = 10 * time.Minute

// dirSize recuerda lo que ocupa una carpeta. Se mide aparte: el panel recibe
// la última medida (0 la primera vez) y no espera.
type dirSize struct {
	mu      sync.Mutex
	bytes   int64
	at      time.Time
	running chan struct{} // no nil: midiéndose
}

func (d *dirSize) get(root string, logger *slog.Logger) int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running == nil && time.Since(d.at) >= dirSizeTTL {
		d.running = make(chan struct{})
		go func() {
			n := dirSizeOrZero(root, logger)
			d.mu.Lock()
			defer d.mu.Unlock()
			d.bytes, d.at = n, time.Now()
			close(d.running)
			d.running = nil
		}()
	}
	return d.bytes
}

// dirSizeOrZero suma los ficheros de una carpeta. Si no existe (recién
// instalado) o no se puede leer, 0.
func dirSizeOrZero(root string, logger *slog.Logger) int64 {
	var total int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Skip unreadable entries instead of aborting — avoids one
			// permission-denied subdir poisoning the whole sum.
			if errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		// ErrNotExist on first boot is expected — log louder issues only.
		if !errors.Is(err, fs.ErrNotExist) {
			logger.Debug("system: dir size walk failed", "root", root, "error", err)
		}
		return 0
	}
	return total
}

// sqliteFileSize sums the main DB file plus the WAL and SHM sidecars when
// they exist. Reporting only the .db file under-counts an active SQLite
// instance by however much is sitting unflushed in the WAL.
func sqliteFileSize(path string) int64 {
	var total int64
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if info, err := os.Stat(p); err == nil {
			total += info.Size()
		}
	}
	return total
}
