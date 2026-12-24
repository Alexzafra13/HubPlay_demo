package system

import (
	"time"
)

// systemStats is the wire format for /admin/system/stats. Grouped into
// nested objects so the React panel can render each block as a self-
// contained card without prop-drilling 20 flat fields.
type systemStats struct {
	Server    serverStats    `json:"server"`
	Host      hostStats      `json:"host"`
	Database  databaseStats  `json:"database"`
	FFmpeg    ffmpegStats    `json:"ffmpeg"`
	Runtime   runtimeStats   `json:"runtime"`
	Streaming streamingStats `json:"streaming"`
	Storage   storageStats   `json:"storage"`
	Libraries libraryStats   `json:"libraries"`
}

// hostStats is the host-level introspection — model strings + live
// utilisation — sampled by internal/sysmetrics. Distinct from
// runtimeStats (which is Go-process-specific: heap MB, goroutines)
// because the admin's question "is my SERVER hot?" is fundamentally
// different from "is my hubplay process hot?", and we want both
// visible at a glance.
//
// Empty fields render as "—" in the panel — they happen on platforms
// without a probe (no nvidia-smi → empty GPU model; gopsutil can't
// read /proc/cpuinfo on a sandboxed runtime → empty CPU model).
type hostStats struct {
	CPUModel            string  `json:"cpu_model"`
	CPUCoresPhysical    int     `json:"cpu_cores_physical"`
	CPUCoresLogical     int     `json:"cpu_cores_logical"`
	CPUPercent          float64 `json:"cpu_percent"`
	RAMTotalBytes       uint64  `json:"ram_total_bytes"`
	RAMUsedBytes        uint64  `json:"ram_used_bytes"`
	GPUModel            string  `json:"gpu_model"`
	GPUMemoryTotalBytes uint64  `json:"gpu_memory_total_bytes"`
	GPUDriverVersion    string  `json:"gpu_driver_version"`
}

type serverStats struct {
	Version string `json:"version"`
	// Commit es el short SHA del HEAD en build time. "none" en dev builds.
	Commit string `json:"commit,omitempty"`
	// BuildDate es la fecha de compilación en RFC3339. "unknown" en dev.
	BuildDate     string    `json:"build_date,omitempty"`
	GoVersion     string    `json:"go_version"`
	StartedAt     time.Time `json:"started_at"`
	UptimeSeconds int64     `json:"uptime_seconds"`
	// BindAddress is the configured listen address (host:port). Surfaced
	// in the panel so an admin can confirm what the container is bound to
	// without reading hubplay.yaml.
	BindAddress string `json:"bind_address"`
	// BaseURL is the configured public URL (server.base_url). Empty when
	// not configured — the panel renders an actionable hint pointing at
	// the right config key.
	BaseURL string `json:"base_url"`
	// MDNSURL is the human-shareable LAN URL the server announces via
	// multicast DNS, formato "http://<host>.local:<port>". Vacía cuando
	// mDNS está deshabilitado en la config. El operador la copia y la
	// comparte con la familia sin tocar router ni DNS.
	MDNSURL string `json:"mdns_url,omitempty"`
	// ServerTime is the server's local time at the moment of this snapshot.
	// Useful when the server clock drifts from the client's — a Plex-style
	// "is the box's clock right?" check.
	ServerTime time.Time `json:"server_time"`
	// Timezone is the IANA name (Europe/Madrid, UTC, …) the server's
	// runtime uses for log timestamps and scheduled tasks.
	Timezone string `json:"timezone"`
}

type databaseStats struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	Path      string `json:"path,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
}

type ffmpegStats struct {
	Found bool   `json:"found"`
	Path  string `json:"path"`
	// HWAccelEnabled reflects the config flag. When false, no detection
	// has been run — HWAccelsAvailable will be empty. The frontend uses
	// this to render an actionable "enable in config" hint instead of a
	// confusing "no accelerators detected" badge.
	HWAccelEnabled    bool     `json:"hw_accel_enabled"`
	HWAccelsAvailable []string `json:"hw_accels_available"`
	HWAccelSelected   string   `json:"hw_accel_selected"`
	HWAccelEncoder    string   `json:"hw_accel_encoder"`
	// HWAccelDevice is the DRM render node in use (VAAPI/QSV only).
	HWAccelDevice string `json:"hw_accel_device,omitempty"`
	// HWAccelFallbackReason is non-empty when an accelerator was
	// detected but its verification failed and transcoding silently
	// ran on CPU. Surfaced so the admin panel can show WHY instead of
	// a green "vaapi available" badge over a software pipeline (PB-5).
	HWAccelFallbackReason string `json:"hw_accel_fallback_reason,omitempty"`
}

type runtimeStats struct {
	Goroutines    int    `json:"goroutines"`
	MemoryAllocMB int64  `json:"memory_alloc_mb"`
	MemorySysMB   int64  `json:"memory_sys_mb"`
	GCPauseMS     int64  `json:"gc_pause_ms"`
	NumGC         uint32 `json:"num_gc"`
	CPUCount      int    `json:"cpu_count"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
}

type streamingStats struct {
	TranscodeSessionsActive int `json:"transcode_sessions_active"`
	TranscodeSessionsMax    int `json:"transcode_sessions_max"`
	ChannelTranscodesActive int `json:"channel_transcodes_active"`
	ChannelTranscodesMax    int `json:"channel_transcodes_max"`
}

type storageStats struct {
	ImageDirPath        string `json:"image_dir_path,omitempty"`
	ImageDirBytes       int64  `json:"image_dir_bytes"`
	TranscodeCachePath  string `json:"transcode_cache_path,omitempty"`
	TranscodeCacheBytes int64  `json:"transcode_cache_bytes"`
}

// libraryStats is the rollup the dashboard and Status sub-tab show to
// answer "how big is the catalogue?" without making the admin visit
// the Libraries tab and add up rows by hand.
type libraryStats struct {
	// Total libraries configured.
	Total int `json:"total"`
	// ItemsTotal is the sum of items across every library — a single
	// number for "how big is the catalogue overall?".
	ItemsTotal int `json:"items_total"`
	// ByType groups libraries by content_type. Sorted slice (not map) so
	// the JSON ordering is stable and the UI can render rows in a
	// predictable order.
	ByType []libraryTypeStats `json:"by_type"`
}

type libraryTypeStats struct {
	ContentType string `json:"content_type"` // "movies" | "shows" | "livetv"
	Count       int    `json:"count"`        // number of libraries of this type
	Items       int    `json:"items"`        // total items across them
}
