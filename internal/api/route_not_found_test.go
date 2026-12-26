package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Una ruta de API que no existe contesta con el mismo sobre que el resto,
// también dentro de los subrouters, y no con la web ni con texto suelto.
func TestAPI_RutaInexistenteConSobreDeError(t *testing.T) {
	app := newTestApp(t)
	for _, tc := range []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/api/v1/no-existe", http.StatusNotFound, "ROUTE_NOT_FOUND"},
		{http.MethodGet, "/api/v1/auth/no-existe", http.StatusNotFound, "ROUTE_NOT_FOUND"},
		{http.MethodDelete, "/api/v1/health", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
	} {
		resp := app.do(t, tc.method, tc.path, nil, "")
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		err := json.NewDecoder(resp.Body).Decode(&body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != tc.status || body.Error.Code != tc.code {
			t.Errorf("%s %s: %d %q (%v), quería %d %s",
				tc.method, tc.path, resp.StatusCode, body.Error.Code, err, tc.status, tc.code)
		}
	}
}
