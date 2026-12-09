package upload

import (
	"errors"
	"os"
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
