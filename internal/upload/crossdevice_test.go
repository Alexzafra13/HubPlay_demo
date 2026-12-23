package upload

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// En Windows el rename entre discos da ERROR_NOT_SAME_DEVICE, cuyo texto
// no dice "cross-device": sin reconocerlo, la subida fallaba en vez de copiar.
func TestIsCrossDevice(t *testing.T) {
	if !isCrossDevice(&os.LinkError{Op: "rename", Err: errNotSameDevice}) {
		t.Error("platform cross-device error not recognised")
	}
	if isCrossDevice(&os.LinkError{Op: "rename", Err: os.ErrPermission}) {
		t.Error("permission error taken as cross-device")
	}
	if isCrossDevice(errors.New("other")) {
		t.Error("plain error taken as cross-device")
	}
}

// Pisar un fichero entre discos: si la copia falla, el que había sigue
// entero y no queda ningún trozo en la biblioteca.
func TestCopyFile_SiFallaNoTocaElDestino(t *testing.T) {
	lib := t.TempDir()
	dst := filepath.Join(lib, "Peli.mkv")
	if err := os.WriteFile(dst, []byte("prev"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(t.TempDir(), dst); err == nil { // leer un directorio falla
		t.Fatal("copying a directory succeeded")
	}
	if got, _ := os.ReadFile(dst); string(got) != "prev" {
		t.Errorf("destination = %q", got)
	}
	if left, _ := os.ReadDir(lib); len(left) != 1 {
		t.Errorf("leftovers in library: %v", left)
	}

	src := filepath.Join(t.TempDir(), "new.mkv")
	if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "new" {
		t.Errorf("destination = %q", got)
	}
}
