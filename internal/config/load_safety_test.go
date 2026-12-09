package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// El panel guarda el DSN tal cual; al releerlo, ExpandEnv se comía cada "$"
// suelto ("Abc$123" → "Abc23") y el servidor no arrancaba con Postgres.
func TestLoad_DollarInSavedValueSurvives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hubplay.yaml")
	cfg := defaults()
	cfg.Database.Driver = "postgres"
	cfg.Database.DSN = "postgres://hubplay:Abc$123$$x@db:5432/hubplay"
	cfg.Auth.JWTSecret = "secret"
	if err := Save(cfg, path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Database.DSN != cfg.Database.DSN {
		t.Errorf("DSN = %q, want %q", got.Database.DSN, cfg.Database.DSN)
	}
}

// Un valor de entorno que no se entiende se ignoraba en silencio (M23):
// el servidor arrancaba con otro puerto o con el torrent apagado.
func TestLoad_InvalidEnvOverrideFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.yaml")
	t.Setenv("HUBPLAY_SERVER_PORT", "80a")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "HUBPLAY_SERVER_PORT") {
		t.Fatalf("err = %v, want it to name HUBPLAY_SERVER_PORT", err)
	}
}

func TestLoad_EnvBooleansAcceptOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.yaml")
	t.Setenv("HUBPLAY_TORRENT_ENABLED", "1")
	t.Setenv("HUBPLAY_RATE_LIMIT_ENABLED", "0")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Torrent.Enabled || cfg.RateLimit.Enabled {
		t.Errorf("torrent=%v rate_limit=%v, want true/false", cfg.Torrent.Enabled, cfg.RateLimit.Enabled)
	}
}

// Un CIDR mal escrito hacía entrar en pánico al router al arrancar.
func TestValidate_TrustedProxies(t *testing.T) {
	cfg := TestConfig()
	cfg.Server.TrustedProxies = []string{"192.168.1.5", "10.0.0.0/8", "fd00::/8"}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid proxies rejected: %v", err)
	}
	cfg.Server.TrustedProxies = []string{"10.0.0.0/33"}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "trusted_proxies") {
		t.Errorf("invalid CIDR accepted: %v", err)
	}
}
