package torrentstream

import (
	"context"
	"testing"

	"golang.org/x/time/rate"

	"hubplay/internal/domain"
)

type memStore map[string]string

func (m memStore) Get(_ context.Context, k string) (string, error) {
	v, ok := m[k]
	if !ok {
		return "", domain.ErrNotFound
	}
	return v, nil
}
func (m memStore) Set(_ context.Context, k, v string) error { m[k] = v; return nil }

// Se enciende y apaga desde el panel sin reiniciar, se recuerda al
// arrancar y avisa a los add-ons.
func TestSwitch_EnciendeApagaYRecuerda(t *testing.T) {
	store := memStore{}
	var changes []bool
	cfg := SwitchConfig{Options: Options{DataDir: t.TempDir()}, Store: store,
		OnChange: func(on bool) { changes = append(changes, on) }}
	sw := NewSwitch(cfg)
	if err := sw.Restore(context.Background()); err != nil || sw.Manager() != nil {
		t.Fatalf("sin fila debe quedar apagado: %v", err)
	}
	if err := sw.Set(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if sw.Manager() == nil || store[switchKey] != "true" {
		t.Fatalf("encendido: %v %q", sw.Manager(), store[switchKey])
	}
	if err := sw.Set(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if sw.Manager() != nil || store[switchKey] != "false" {
		t.Fatal("apagado")
	}

	// Otro arranque con la fila a true: encendido sin tocar nada.
	store[switchKey] = "true"
	again := NewSwitch(cfg)
	if err := again.Restore(context.Background()); err != nil || again.Manager() == nil {
		t.Fatalf("no se recordó: %v", err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if want := []bool{true, false, true}; len(changes) != 3 || changes[0] != want[0] || changes[1] != want[1] || changes[2] != want[2] {
		t.Errorf("avisos: %v", changes)
	}
}

// Con torrent.enabled en el yaml el motor es ese y no se apaga desde el
// panel (dos clientes se pelearían por el puerto).
func TestSwitch_DelYaml(t *testing.T) {
	m := newTestManager(t, Options{})
	on := false
	sw := NewSwitch(SwitchConfig{Fixed: m, Store: memStore{}, OnChange: func(v bool) { on = v }})
	if !on || sw.Manager() != m || !sw.State().Locked {
		t.Fatalf("estado: %+v", sw.State())
	}
	if err := sw.Set(context.Background(), false); err != nil || sw.Manager() != m {
		t.Fatalf("se apagó el del yaml: %v", err)
	}
	if err := sw.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.client.Closed():
		t.Fatal("Close cerró el motor del yaml")
	default:
	}
}

// La subida mientras se baja se cambia en marcha, se recuerda y el motor
// la usa al encenderse; el estado dice el puerto.
func TestSwitch_Subida(t *testing.T) {
	store := memStore{}
	sw := NewSwitch(SwitchConfig{Options: Options{DataDir: t.TempDir()}, Store: store})
	if st := sw.State(); st.Upload != UploadLow || st.Net != nil {
		t.Fatalf("de serie: %+v", st)
	}
	if err := sw.Set(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sw.Close() })
	if err := sw.SetUpload(context.Background(), UploadUnlimited); err != nil {
		t.Fatal(err)
	}
	if sw.Manager().upload.Limit() != rate.Inf || store[uploadKey] != UploadUnlimited {
		t.Fatalf("en marcha: %v %q", sw.Manager().upload.Limit(), store[uploadKey])
	}
	if st := sw.State(); st.Net == nil || st.Net.Port != ListenPort || st.Net.IncomingAt != nil {
		t.Fatalf("red: %+v", st.Net)
	}

	store[switchKey] = "true"
	store[uploadKey] = UploadMedium
	again := NewSwitch(SwitchConfig{Options: Options{DataDir: t.TempDir()}, Store: store})
	if err := again.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if again.State().Upload != UploadMedium || int64(again.Manager().upload.Limit()) != 1<<20 {
		t.Fatalf("no se recordó: %+v %v", again.State(), again.Manager().upload.Limit())
	}
}
