package system

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hubplay/internal/addons"
	"hubplay/internal/domain"
)

type fakeAddonSources struct {
	added, removed string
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

func TestAddonsHandler(t *testing.T) {
	f := &fakeAddonSources{}
	h := NewAddonsHandler(f)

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
