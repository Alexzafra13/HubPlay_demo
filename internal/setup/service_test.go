package setup

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"hubplay/internal/config"
)

// TestCompleteSetup_WritesYAMLWith0600 pins the file mode so a future
// "just match the surrounding 0644 pattern" refactor doesn't quietly
// downgrade secret-bearing files. JWT signing seed + provider API
// keys + the DB path all live in this file; world-readable on a
// multi-user host is a real leak vector.
func TestCompleteSetup_WritesYAMLWith0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix mode bits don't translate to Windows ACLs")
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "hubplay.yaml")

	cfg := &config.Config{}
	svc := NewService(cfg, cfgPath, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.CompleteSetup(false); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}

	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	got := info.Mode().Perm()
	if got != 0o600 {
		t.Errorf("config file perms = %o, want 0600", got)
	}
}

// TestSaveDatabaseConfig_AnclaSQLiteAlDirDelConfig fija la defensa de
// datos plug-and-play: un path SQLite vacío o relativo enviado por el
// frontend se ancla bajo el directorio del config (el volumen /config en
// el contenedor), nunca al cwd efímero del proceso.
func TestSaveDatabaseConfig_AnclaSQLiteAlDirDelConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "hubplay.yaml")

	// Ruta absoluta válida en la plataforma del test: "/var/lib/…" no es
	// absoluta en Windows (filepath.IsAbs exige letra de unidad).
	absDBPath := filepath.Join(filepath.VolumeName(dir)+string(filepath.Separator), "var", "lib", "hubplay", "x.db")

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"vacío", "", filepath.Join(dir, "hubplay.db")},
		{"relativo simple", "hubplay.db", filepath.Join(dir, "hubplay.db")},
		{"relativo con dir", "data/foo.db", filepath.Join(dir, "foo.db")},
		{"absoluto se respeta", absDBPath, absDBPath},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			svc := NewService(cfg, cfgPath, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err := svc.SaveDatabaseConfig("sqlite", tc.in, ""); err != nil {
				t.Fatalf("SaveDatabaseConfig: %v", err)
			}
			if cfg.Database.Path != tc.want {
				t.Errorf("Database.Path = %q, want %q", cfg.Database.Path, tc.want)
			}
			if !filepath.IsAbs(cfg.Database.Path) {
				t.Errorf("el path persistido debe ser absoluto, got %q", cfg.Database.Path)
			}
		})
	}
}

// Se ofrecían los nombres de ffmpeg (cuda, vulkan, drm...): ninguno de esos
// vale como ajuste. Tienen que salir los de HubPlay.
func TestDetectCapabilities_SoloAceleradoresDeHubPlay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("el ffmpeg falso es un script de sh")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf 'Hardware acceleration methods:\\nvdpau\\ncuda\\nvaapi\\ndrm\\nvulkan\\n\\n'\n"
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	svc := NewService(&config.Config{}, "", slog.New(slog.DiscardHandler))
	got := svc.DetectCapabilities().HWAccels
	if !slices.Equal(got, []string{"nvenc", "vaapi"}) {
		t.Fatalf("hw_accels = %v", got)
	}
}
