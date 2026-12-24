package stream

import (
	"context"
	"errors"
	"slices"
	"testing"

	"hubplay/internal/domain"
)

// Un canal que ven varios usuarios se convierte una vez, y sigue mientras
// quede alguien.
func TestStartSession_CompartidaEntreUsuarios(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "matroska,webm", "hevc")
	f.m.cfg.MaxTranscodeSessions = 1
	req := func(user string) StartSessionRequest {
		r := startReq("peli", nil)
		r.UserID, r.Shared = user, true
		return r
	}
	first := mustStart(t, f.m, req("ana"))
	key := req("ana").SessionKey()
	viewer := req("ana").Viewer
	if f.m.Watching(key, "luis", viewer) {
		t.Error("luis todavía no la ha abierto")
	}
	if second := mustStart(t, f.m, req("luis")); second != first {
		t.Fatal("dos conversiones de lo mismo")
	}
	if !f.m.Watching(key, "luis", viewer) {
		t.Error("luis ya la ha abierto")
	}
	if n := f.m.StopSessionsByItem("ana", "peli", viewer); n != 0 {
		t.Errorf("luis la sigue viendo: paradas %d", n)
	}
	if s := f.m.ListAllSessions(); len(s) != 1 || s[0].UserID != "luis" {
		t.Errorf("en el panel, quien la ve: %+v", s)
	}
	if n := f.m.StopSessionsByItem("luis", "peli", viewer); n != 1 {
		t.Errorf("ya no la ve nadie: paradas %d", n)
	}
}

// El cupo por usuario cuenta las compartidas que ve, no las que abrió.
func TestStartSession_CompartidaCuentaAQuienLaVe(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "matroska,webm", "hevc")
	f.add(t, "otra", "matroska,webm", "hevc")
	f.m.cfg.MaxTranscodeSessionsPerUser = 1
	shared := startReq("peli", nil)
	shared.Shared = true
	mustStart(t, f.m, shared)
	if _, err := f.m.StartSession(context.Background(), startReq("otra", nil)); !errors.Is(err, domain.ErrTranscodeBusy) {
		t.Fatalf("la está viendo: err = %v", err)
	}
	luis := shared
	luis.UserID = "luis"
	mustStart(t, f.m, luis)
	f.m.StopSessionsByItem("u1", "peli", shared.Viewer)
	if _, err := f.m.StartSession(context.Background(), startReq("otra", nil)); err != nil {
		t.Fatalf("ya no la ve: %v", err)
	}
}

// El panel enseña a todos los que ven una sesión compartida, y solo cuenta
// como conversión lo que recodifica (lo que limita MaxTranscodeSessions).
func TestListAllSessions_CompartidaSaleUnaVezPorPersona(t *testing.T) {
	m := NewManagerForTest()
	SetSessionForTest(m, "tv", &ManagedSession{UserID: SharedOwner, Shared: true,
		viewers: map[string]string{"ana/tele": "ana", "ana/movil": "ana", "luis/tele": "luis"}})
	SetSessionForTest(m, "copia", &ManagedSession{UserID: "eva", Decision: PlaybackDecision{CopyVideo: true}})

	var got []string
	for _, s := range m.ListAllSessions() {
		got = append(got, s.ID+":"+s.UserID)
	}
	slices.Sort(got)
	if want := []string{"copia:eva", "tv:ana", "tv:luis"}; !slices.Equal(got, want) {
		t.Errorf("sesiones = %v, want %v", got, want)
	}
	if n := m.ActiveTranscodes(); n != 1 {
		t.Errorf("conversiones = %d, want 1", n)
	}
}
