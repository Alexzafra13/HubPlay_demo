package stream

import (
	"path/filepath"
	"testing"
)

// La clave de sesión lleva ':' (inválido en nombres de fichero en Windows),
// y cada arranque estrena carpeta aunque la clave se repita.
func TestNewOutputDir_NombreValidoYUnico(t *testing.T) {
	tr := NewTranscoder(TranscoderConfig{BaseDir: t.TempDir(), Logger: testLogger()})
	key := SessionKey("0b6f2c1e-6a43-4a8e-9d3c-1f1f6b5b7a10", "item-2", "720p", -1, -1, "ab12cd34")
	first, err := tr.newOutputDir(key)
	if err != nil {
		t.Fatal(err)
	}
	second, err := tr.newOutputDir(key)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("dos arranques comparten carpeta: %q", first)
	}
	name := filepath.Base(first)
	if containsAny(name, `:/\<>"|?*`) {
		t.Fatalf("nombre no válido en Windows: %q", name)
	}
	if !isSessionDir(name) {
		t.Fatalf("PurgeStale no reconocería %q", name)
	}
}

// La de un canal compartido también se borra tras un reinicio.
func TestIsSessionDir_Compartida(t *testing.T) {
	tr := NewTranscoder(TranscoderConfig{BaseDir: t.TempDir(), Logger: testLogger()})
	dir, err := tr.newOutputDir(SessionKey(SharedOwner, "0b6f2c1e-6a43-4a8e-9d3c-1f1f6b5b7a10", "720p", -1, -1, "ab12cd34"))
	if err != nil {
		t.Fatal(err)
	}
	if !isSessionDir(filepath.Base(dir)) {
		t.Errorf("PurgeStale no reconocería %q", dir)
	}
}

func containsAny(s, chars string) bool {
	for _, c := range chars {
		for _, r := range s {
			if r == c {
				return true
			}
		}
	}
	return false
}
