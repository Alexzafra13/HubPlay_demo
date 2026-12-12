package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"hubplay/internal/logging"
)

func defaults() *Config {
	return &Config{
		Server: ServerConfig{
			Bind:           "0.0.0.0",
			Port:           8096,
			TrustedProxies: []string{"127.0.0.1/32", "172.16.0.0/12"},
		},
		Database: DatabaseConfig{
			Driver: "sqlite",
			Path:   "./hubplay.db",
		},
		Auth: AuthConfig{
			BCryptCost:         12,
			AccessTokenTTL:     15 * time.Minute,
			RefreshTokenTTL:    720 * time.Hour,
			MaxSessionsPerUser: 10,
		},
		Logging: logging.Config{
			Level:  "info",
			Format: "text",
			LogIPs: true,
		},
		RateLimit: RateLimitConfig{
			Enabled:       true,
			LoginAttempts: 10,
			LoginWindow:   15 * time.Minute,
			LoginLockout:  5 * time.Minute,
		},
		Streaming: StreamingConfig{
			SegmentDuration: 6,
			// MaxTranscodeSessions / MaxTranscodeSessionsPerUser /
			// TranscodePreset default a 0 / "" a propósito:
			// stream.AutoTuneStreaming (lo llama NewManager tras detectar HW)
			// los rellena con valores HW-aware en cada boot. Si el operador
			// los pone explícitos en yaml/panel, el auto-tuner sólo toca los
			// que siguen en sentinel-zero — los explícitos sobreviven.
			DefaultAudioBitrate: "192k",
			CacheDir:            "",
			IdleTimeout:         90 * time.Second,
			TranscodeTimeout:    4 * time.Hour,
			HWAccel: HWAccelConfig{
				Enabled:   false,
				Preferred: "auto",
			},
		},
		IPTV: IPTVConfig{
			Transmux: IPTVTransmuxConfig{
				Enabled:             true,
				MaxSessions:         10,
				MaxReencodeSessions: 0, // 0 = el transmux mgr lo deriva de MaxSessions
				IdleTimeout:         30 * time.Second,
				ReadyTimeout:        15 * time.Second,
			},
		},
		Torrent: TorrentConfig{
			Enabled:              false, // opt-in: trae cliente torrent + rutas
			MaxSessions:          4,
			IdleTimeout:          5 * time.Minute,
			ReadaheadBytes:       16 << 20,
			MetadataTimeout:      60 * time.Second,
			DownloadStallTimeout: 30 * time.Minute,
			Torznab: TorznabConfig{
				CacheTTL: 20 * time.Minute,
			},
		},
		Addons: AddonsConfig{
			Manifests: []string{"https://v3-cinemeta.strem.io/manifest.json"},
		},
		Observability: ObservabilityConfig{
			MetricsEnabled: true,
			MetricsPath:    "/metrics",
		},
		Retention: RetentionConfig{
			EPGPrograms:        24 * time.Hour,
			FederationAuditLog: 30 * 24 * time.Hour,
			SweepInterval:      24 * time.Hour,
		},
		Upload: UploadConfig{
			Enabled:           true,
			StagingDir:        "",                      // resolved relative to config dir in Load
			MaxBytesPerUpload: 50 * 1024 * 1024 * 1024, // 50 GiB
			MinDurationMs:     1000,
		},
		Discovery: DiscoveryConfig{
			Enabled: true,
			Port:    41860,
		},
		MDNS: MDNSConfig{
			Enabled:  true,
			Hostname: "hubplay",
		},
	}
}

func generateSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// Fallback: combinamos varias fuentes de entropía + SHA-256. No
		// debería pasar en un sistema sano, pero evita crashear el server.
		hostname, _ := os.Hostname()
		entropy := fmt.Sprintf("%d:%d:%s:%d", time.Now().UnixNano(), os.Getpid(), hostname, time.Now().UnixNano())
		hash := sha256.Sum256([]byte(entropy))
		return hex.EncodeToString(hash[:])
	}
	return hex.EncodeToString(b)
}

// applyEnvOverrides aplica las variables HUBPLAY_*. Un valor que no se
// entiende es un error: antes se ignoraba y el servidor arrancaba con otro.
func applyEnvOverrides(cfg *Config) error {
	var errs []error
	str := func(name string, dst *string) {
		if v := os.Getenv(name); v != "" {
			*dst = v
		}
	}
	num := func(name string, dst *int) {
		if v := os.Getenv(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s=%q is not a number", name, v))
				return
			}
			*dst = n
		}
	}
	flag := func(name string, dst *bool) {
		if v := os.Getenv(name); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s=%q is not true/false", name, v))
				return
			}
			*dst = b
		}
	}

	num("HUBPLAY_SERVER_PORT", &cfg.Server.Port)
	// URL que federación anuncia a los amigos. Vacía = se deriva de la
	// petición; ponerla solo si los amigos entran por otra URL.
	str("HUBPLAY_SERVER_BASE_URL", &cfg.Server.BaseURL)
	str("HUBPLAY_SERVER_BIND", &cfg.Server.Bind)
	// Puerto alcanzable desde la LAN (el del host con Docker).
	num("HUBPLAY_DISCOVERY_ADVERTISE_PORT", &cfg.Discovery.AdvertisePort)
	str("HUBPLAY_DISCOVERY_ADVERTISE_URL", &cfg.Discovery.AdvertiseURL)
	flag("HUBPLAY_DISCOVERY_ENABLED", &cfg.Discovery.Enabled)
	str("HUBPLAY_DATABASE_DRIVER", &cfg.Database.Driver)
	str("HUBPLAY_DATABASE_PATH", &cfg.Database.Path)
	str("HUBPLAY_DATABASE_DSN", &cfg.Database.DSN)
	str("HUBPLAY_AUTH_JWT_SECRET", &cfg.Auth.JWTSecret)
	num("HUBPLAY_AUTH_BCRYPT_COST", &cfg.Auth.BCryptCost)
	str("HUBPLAY_OBSERVABILITY_METRICS_TOKEN", &cfg.Observability.MetricsToken)
	str("HUBPLAY_LOGGING_LEVEL", &cfg.Logging.Level)
	str("HUBPLAY_LOGGING_FORMAT", &cfg.Logging.Format)
	flag("HUBPLAY_RATE_LIMIT_ENABLED", &cfg.RateLimit.Enabled)
	str("HUBPLAY_STREAMING_CACHE_DIR", &cfg.Streaming.CacheDir)
	flag("HUBPLAY_TORRENT_ENABLED", &cfg.Torrent.Enabled)
	flag("HUBPLAY_TORRENT_ALLOW_PRIVATE", &cfg.Torrent.AllowPrivateUpstreams)

	// Un único Prowlarr/Jackett por entorno (docker-compose): sustituye al
	// primer indexer del YAML o lo crea. La API key es opcional.
	if v := os.Getenv("HUBPLAY_TORZNAB_URL"); v != "" {
		key := os.Getenv("HUBPLAY_TORZNAB_API_KEY")
		if len(cfg.Torrent.Torznab.Indexers) == 0 {
			cfg.Torrent.Torznab.Indexers = []TorznabIndexerConfig{
				{Name: "default", URL: v, APIKey: key, Enabled: true},
			}
		} else {
			cfg.Torrent.Torznab.Indexers[0].URL = v
			cfg.Torrent.Torznab.Indexers[0].Enabled = true
			if key != "" {
				cfg.Torrent.Torznab.Indexers[0].APIKey = key
			}
		}
	}
	return errors.Join(errs...)
}

// TestConfig: config segura para tests.
func TestConfig() *Config {
	cfg := defaults()
	cfg.Database.Path = ":memory:"
	cfg.Auth.JWTSecret = "test-secret-do-not-use-in-production"
	cfg.Auth.BCryptCost = 10
	cfg.Logging.Level = "debug"
	cfg.Logging.Format = "text"
	cfg.RateLimit.Enabled = false
	return cfg
}
