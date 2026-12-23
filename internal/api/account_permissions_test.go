package api_test

import (
	"context"
	"net/http"
	"testing"
)

// login devuelve el token de acceso y el id del usuario.
func (a *testApp) login(t *testing.T, username, password string) (token, id string) {
	t.Helper()
	resp := a.do(t, "POST", "/api/v1/auth/login", map[string]string{"username": username, "password": password}, "")
	body := a.decode(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s: %d %v", username, resp.StatusCode, body)
	}
	data := body["data"].(map[string]any)
	return data["access_token"].(string), data["user"].(map[string]any)["id"].(string)
}

func (a *testApp) status(t *testing.T, method, path string, body any, token string) int {
	t.Helper()
	resp := a.do(t, method, path, body, token)
	_ = resp.Body.Close()
	return resp.StatusCode
}

// createUser crea la cuenta con el token dado y devuelve su id.
func (a *testApp) createUser(t *testing.T, token string, body map[string]string) string {
	t.Helper()
	resp := a.do(t, "POST", "/api/v1/users", body, token)
	got := a.decode(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %v: %d %v", body, resp.StatusCode, got)
	}
	return got["data"].(map[string]any)["id"].(string)
}

// Un admin con can_manage_users gestiona cuentas normales, pero no la del
// propietario ni las de otros admins: reiniciar su clave era entrar como él.
func TestUsers_AdminSecundarioNoTocaAOtrosAdmins(t *testing.T) {
	app := newStreamTestApp(t)
	ownerTok := app.setupUser(t)
	_, ownerID := app.login(t, "admin", "admin12345")
	helperID := app.createUser(t, ownerTok, map[string]string{"username": "helper", "password": "password123", "role": "admin"})
	otherID := app.createUser(t, ownerTok, map[string]string{"username": "other", "password": "password123", "role": "admin"})
	plainID := app.createUser(t, ownerTok, map[string]string{"username": "plain", "password": "password123"})
	if err := app.repos.Users.SetPermission(context.Background(), helperID, "can_manage_users", true); err != nil {
		t.Fatal(err)
	}
	helperTok, _ := app.login(t, "helper", "password123")

	calls := []struct {
		method, path string
		body         any
	}{
		{"POST", "/reset-password", map[string]any{}},
		{"PUT", "/active", map[string]any{"active": true}},
		{"PUT", "/access", map[string]any{}},
		{"PUT", "/content-rating", map[string]any{"rating": ""}},
		{"PUT", "/upload", map[string]any{"can_upload": true, "quota_bytes": 1000}},
		{"PUT", "/pin", map[string]any{"pin": "1234"}},
		{"PUT", "/display-name", map[string]any{"display_name": "x"}},
		{"DELETE", "", nil},
	}
	for _, target := range []struct {
		id    string
		allow bool
	}{{ownerID, false}, {otherID, false}, {plainID, true}} {
		for _, c := range calls {
			got := app.status(t, c.method, "/api/v1/users/"+target.id+c.path, c.body, helperTok)
			if target.allow && got >= 300 || !target.allow && got != http.StatusForbidden {
				t.Errorf("%s %s (allow=%v): status %d", c.method, c.path, target.allow, got)
			}
		}
	}

	// Un perfil en la cuenta del propietario puede cambiar a él sin clave.
	if got := app.status(t, "POST", "/api/v1/users", map[string]string{"display_name": "x", "parent_user_id": ownerID}, helperTok); got != http.StatusForbidden {
		t.Errorf("profile on owner's account: status %d, want 403", got)
	}
}

// Un perfil nunca nace admin, aunque lo pida la petición.
func TestUsers_PerfilNoEsAdmin(t *testing.T) {
	app := newStreamTestApp(t)
	ownerTok := app.setupUser(t)
	_, ownerID := app.login(t, "admin", "admin12345")
	id := app.createUser(t, ownerTok, map[string]string{"display_name": "Peques", "parent_user_id": ownerID, "role": "admin"})
	u, err := app.repos.Users.GetByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != "user" {
		t.Errorf("profile role = %q, want user", u.Role)
	}
}

// El titular gestiona sus propios perfiles sin ser admin, y nadie más.
func TestUsers_TitularGestionaSusPerfiles(t *testing.T) {
	app := newStreamTestApp(t)
	ownerTok := app.setupUser(t)
	parentID := app.createUser(t, ownerTok, map[string]string{"username": "parent", "password": "password123"})
	app.createUser(t, ownerTok, map[string]string{"username": "stranger", "password": "password123"})
	kidID := app.createUser(t, ownerTok, map[string]string{"display_name": "Peque", "parent_user_id": parentID})
	parentTok, _ := app.login(t, "parent", "password123")
	strangerTok, _ := app.login(t, "stranger", "password123")

	path, body := "/api/v1/users/"+kidID+"/display-name", map[string]string{"display_name": "Leo"}
	if got := app.status(t, "PUT", path, body, parentTok); got != http.StatusNoContent && got != http.StatusOK {
		t.Errorf("parent: status %d", got)
	}
	if got := app.status(t, "PUT", path, body, strangerTok); got != http.StatusForbidden {
		t.Errorf("stranger: status %d, want 403", got)
	}
}

// Cambiar carátulas pide can_change_artwork; antes bastaba con tener cuenta.
func TestImages_CambiarPidePermiso(t *testing.T) {
	app := newStreamTestApp(t)
	ownerTok := app.setupUser(t)
	app.createLibrary(t)
	app.createItem(t, "movie-1", "mkv", "/media/a.mkv")
	app.createUser(t, ownerTok, map[string]string{"username": "plain", "password": "password123"})
	plainTok, _ := app.login(t, "plain", "password123")

	const base = "/api/v1/items/movie-1/images"
	for _, c := range [][2]string{
		{"GET", "/available"}, {"PUT", "/primary/select"}, {"POST", "/primary/upload"},
		{"PUT", "/img-1/primary"}, {"PUT", "/img-1/lock"}, {"DELETE", "/img-1"},
	} {
		if got := app.status(t, c[0], base+c[1], map[string]any{}, plainTok); got != http.StatusForbidden {
			t.Errorf("%s %s: status %d, want 403", c[0], c[1], got)
		}
	}
	if got := app.status(t, "DELETE", base+"/img-1", nil, ownerTok); got == http.StatusForbidden {
		t.Error("owner blocked")
	}
}

// Los ajustes del sistema, las fuentes y los canales de HubPlay TV son del
// propietario: bastaba con ser admin, sin ningún permiso concreto.
func TestSystem_AjustesSoloDelPropietario(t *testing.T) {
	app := newStreamTestApp(t)
	ownerTok := app.setupUser(t)
	app.createUser(t, ownerTok, map[string]string{"username": "helper", "password": "password123", "role": "admin"})
	helperTok, _ := app.login(t, "helper", "password123")

	for _, c := range [][2]string{
		{"GET", "/admin/system/settings"}, {"PUT", "/admin/system/settings"}, {"DELETE", "/admin/system/settings/base_url"},
		{"GET", "/admin/system/addons"}, {"POST", "/admin/system/addons"}, {"DELETE", "/admin/system/addons"},
		{"GET", "/admin/system/addons/torrents"}, {"PUT", "/admin/system/addons/torrents"},
		{"GET", "/admin/system/addons/languages"}, {"PUT", "/admin/system/addons/languages"},
		{"GET", "/admin/hubtv/channels"}, {"POST", "/admin/hubtv/channels"}, {"PUT", "/admin/hubtv/channels/x"},
		{"DELETE", "/admin/hubtv/channels/x"}, {"POST", "/admin/hubtv/preview"},
	} {
		if got := app.status(t, c[0], "/api/v1"+c[1], map[string]any{}, helperTok); got != http.StatusForbidden {
			t.Errorf("%s %s: status %d, want 403", c[0], c[1], got)
		}
		if got := app.status(t, c[0], "/api/v1"+c[1], map[string]any{}, ownerTok); got == http.StatusForbidden {
			t.Errorf("%s %s: owner blocked", c[0], c[1])
		}
	}
	if got := app.status(t, "GET", "/api/v1/admin/system/stats", nil, helperTok); got != http.StatusOK {
		t.Errorf("stats: status %d, want 200", got)
	}
}
