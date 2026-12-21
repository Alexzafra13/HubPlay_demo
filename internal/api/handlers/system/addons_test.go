package system

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hubplay/internal/addons"
	"hubplay/internal/domain"
	"hubplay/internal/torrentstream"
)

type fakeAddonSources struct {
	added, removed string
	langs          []string
}

func (f *fakeAddonSources) Sources(context.Context) ([]addons.Source, error) {
	return []addons.Source{{ManifestURL: "https://v3-cinemeta.strem.io/manifest.json", Name: "Cinemeta", Builtin: true}}, nil
}
func (f *fakeAddonSources) Add(_ context.Context, u string) (addons.Source, error) {
	if !strings.HasSuffix(u, "/manifest.json") {
		return addons.Source{}, domain.NewInvalidInput("INVALID_MANIFEST_URL", "mal")
	}
	f.added = u
	return addons.Source{ManifestURL: u, Name: "Fuente"}, nil
}
func (f *fakeAddonSources) Remove(_ context.Context, u string) error { f.removed = u; return nil }
func (f *fakeAddonSources) Languages() []string                      { return f.langs }
func (f *fakeAddonSources) SetLanguages(_ context.Context, l []string) ([]string, error) {
	for _, x := range l {
		if x == "xx" {
			return nil, domain.NewInvalidInput("INVALID_LANGUAGE", "no")
		}
	}
	f.langs = l
	return l, nil
}

func TestAddonsHandler(t *testing.T) {
	f := &fakeAddonSources{}
	h := NewAddonsHandler(f, nil)

	rec := httptest.NewRecorder()
	h.List(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"builtin":true`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.Add(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"manifest_url":"https://a.example/manifest.json"}`)))
	if rec.Code != 201 || f.added != "https://a.example/manifest.json" {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.Add(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"manifest_url":"https://a.example"}`)))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "INVALID_MANIFEST_URL") {
		t.Fatalf("add inválido: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.Delete(rec, httptest.NewRequest(http.MethodDelete, "/?manifest_url=https%3A%2F%2Fa.example%2Fx%3D1%2Fmanifest.json", nil))
	if rec.Code != 204 || f.removed != "https://a.example/x=1/manifest.json" {
		t.Fatalf("delete: %d %q", rec.Code, f.removed)
	}
}

type fakeSwitch struct{ st torrentstream.SwitchState }

func (f *fakeSwitch) State() torrentstream.SwitchState { return f.st }
func (f *fakeSwitch) Set(_ context.Context, on bool) error {
	f.st.Enabled = on
	return nil
}
func (f *fakeSwitch) SetUpload(_ context.Context, mode string) error {
	f.st.Upload = mode
	return nil
}

// La subida mientras se baja se elige desde el panel; un modo raro, no.
func TestAddonsHandler_Upload(t *testing.T) {
	sw := &fakeSwitch{}
	h := NewAddonsHandler(&fakeAddonSources{}, sw)
	rec := httptest.NewRecorder()
	h.SetTorrents(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"upload":"medium"}`)))
	if rec.Code != http.StatusOK || sw.st.Upload != "medium" || sw.st.Enabled {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, sw.st)
	}
	rec = httptest.NewRecorder()
	h.SetTorrents(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"upload":"todo"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("modo raro: %d", rec.Code)
	}
}

// El motor de los torrents se enciende desde el panel; el del yaml no se
// apaga desde aquí.
func TestAddonsHandler_Torrents(t *testing.T) {
	sw := &fakeSwitch{}
	h := NewAddonsHandler(&fakeAddonSources{}, sw)

	rec := httptest.NewRecorder()
	h.SetTorrents(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"enabled":true}`)))
	if rec.Code != 200 || !sw.st.Enabled || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("encender: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.SetTorrents(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{}`)))
	if rec.Code != 400 {
		t.Fatalf("sin enabled: %d", rec.Code)
	}

	sw.st = torrentstream.SwitchState{Enabled: true, Locked: true}
	rec = httptest.NewRecorder()
	h.SetTorrents(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"enabled":false}`)))
	if rec.Code != 403 || !sw.st.Enabled {
		t.Fatalf("yaml: %d %s", rec.Code, rec.Body)
	}
}

// "Solo castellano" (o cualquier otro) se guarda desde el panel.
func TestAddonsHandler_Languages(t *testing.T) {
	f := &fakeAddonSources{}
	h := NewAddonsHandler(f, nil)
	rec := httptest.NewRecorder()
	h.SetLanguages(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"languages":["spa"]}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"languages":["spa"]`) || !strings.Contains(rec.Body.String(), `"available":[`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.SetLanguages(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"languages":["xx"]}`)))
	if rec.Code != 400 {
		t.Fatalf("idioma raro: %d", rec.Code)
	}
}
