package addons

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"hubplay/internal/db"
	"hubplay/internal/domain"
)

type memStore struct{ rows []db.StreamAddonRow }

func (m *memStore) List(context.Context) ([]db.StreamAddonRow, error) { return m.rows, nil }
func (m *memStore) Insert(_ context.Context, r db.StreamAddonRow) error {
	for _, x := range m.rows {
		if x.ManifestURL == r.ManifestURL {
			return db.ErrStreamAddonExists
		}
	}
	m.rows = append(m.rows, r)
	return nil
}
func (m *memStore) Delete(_ context.Context, u string) error {
	for i, x := range m.rows {
		if x.ManifestURL == u {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
		}
	}
	return nil
}

const streamManifest = `{"id":"org.fuente","name":"Fuente","resources":["stream"],"types":["movie"]}`

func newTestService(builtin []string, store Store) *Service {
	s := NewService(builtin, store, plainFetcher, "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.checkGap = 0
	return s
}

func TestService_AddValidaGuardaYOrdena(t *testing.T) {
	cine, _ := fakeAddon(t, map[string]string{"/manifest.json": `{"id":"cinemeta","name":"Cinemeta","resources":["catalog","meta"]}`})
	fuente, hits := fakeAddon(t, map[string]string{"/manifest.json": streamManifest})
	store := &memStore{}
	s := newTestService([]string{cine.URL + "/manifest.json"}, store)
	ctx := context.Background()

	src, err := s.Add(ctx, fuente.URL+"/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if src.Name != "Fuente" || len(store.rows) != 1 || store.rows[0].Name != "Fuente" {
		t.Fatalf("no se guardó con su nombre: %+v %+v", src, store.rows)
	}

	_, err = s.Add(ctx, fuente.URL+"/manifest.json")
	if !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("duplicado: %v", err)
	}
	_, err = s.Add(ctx, cine.URL+"/manifest.json")
	if !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("el del yaml ya está: %v", err)
	}

	got, err := s.Addons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Manifest.ID != "cinemeta" || got[1].Manifest.ID != "org.fuente" {
		t.Fatalf("orden yaml → BD perdido: %+v", got)
	}
	n := len(*hits)
	_, _ = s.Addons(ctx)
	if len(*hits) != n {
		t.Fatal("el manifest debería salir de la caché")
	}
}

func TestService_AddRechazaLoQueNoEsUnAddon(t *testing.T) {
	web, _ := fakeAddon(t, map[string]string{"/manifest.json": `<html>hola</html>`})
	store := &memStore{}
	s := newTestService(nil, store)
	for _, u := range []string{"https://x.example/catalog.json", web.URL + "/manifest.json", web.URL + "/otro/manifest.json"} {
		_, err := s.Add(context.Background(), u)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != 400 {
			t.Errorf("%s: quería 400, hay %v", u, err)
		}
	}
	if len(store.rows) != 0 {
		t.Fatalf("se guardó algo inválido: %+v", store.rows)
	}
}

func TestService_AddRedLocalConMensajeClaro(t *testing.T) {
	s := NewService(nil, &memStore{}, SafeFetcher(timeoutForTests), "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, err := s.Add(context.Background(), "http://127.0.0.1:1/manifest.json")
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != "ADDON_PRIVATE_URL" {
		t.Fatalf("quería ADDON_PRIVATE_URL, hay %v", err)
	}
}

func TestService_RemoveYCaido(t *testing.T) {
	fuente, _ := fakeAddon(t, map[string]string{"/manifest.json": streamManifest})
	store := &memStore{rows: []db.StreamAddonRow{
		{ManifestURL: fuente.URL + "/caido/manifest.json"},
		{ManifestURL: fuente.URL + "/manifest.json"},
	}}
	s := newTestService([]string{"https://v3-cinemeta.strem.io/manifest.json"}, store)
	ctx := context.Background()

	if err := s.Remove(ctx, "https://v3-cinemeta.strem.io/manifest.json"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("el del yaml no se quita desde la UI: %v", err)
	}
	s.builtin = nil
	got, _ := s.Addons(ctx)
	if len(got) != 1 || got[0].Manifest.ID != "org.fuente" {
		t.Fatalf("el caído debía saltarse: %+v", got)
	}
	srcs, _ := s.Sources(ctx)
	if len(srcs) != 2 || srcs[0].Error == "" || srcs[1].Error != "" {
		t.Fatalf("Ajustes debe ver cuál falla: %+v", srcs)
	}
	if err := s.Remove(ctx, fuente.URL+"/caido/manifest.json"); err != nil || len(store.rows) != 1 {
		t.Fatalf("remove: %v %+v", err, store.rows)
	}
}

// Una petición cancelada (recargar la web) no deja el add-on como caído:
// se recordaba un minuto y todo daba "addon sin responder".
func TestManifest_CancelarNoSeRecuerda(t *testing.T) {
	srv, hits := fakeAddon(t, map[string]string{"/manifest.json": streamManifest})
	u := srv.URL + "/manifest.json"
	s := newTestService([]string{u}, &memStore{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Addons(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelado: %v", err)
	}
	got, err := s.Addons(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("tras cancelar, el add-on sigue caído: %+v %v", got, err)
	}
	n := len(*hits)
	_, _ = s.Addons(context.Background())
	if len(*hits) != n {
		t.Error("el manifest bueno no quedó en caché")
	}
}
