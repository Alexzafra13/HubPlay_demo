package iptvhandler

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
)

func presetRouter(env *iptvTestEnv) chi.Router {
	r := chi.NewRouter()
	r.Get("/libraries/{id}/channels/order/presets", env.handler.ListChannelOrderPresets)
	r.Post("/libraries/{id}/channels/order/preset", env.handler.ApplyChannelOrderPreset)
	env.router = r
	return r
}

func TestIPTVHandler_ListChannelOrderPresets(t *testing.T) {
	env := newIPTVTestEnv(t)
	presetRouter(env)
	rr := env.do(http.MethodGet, "/libraries/lib-1/channels/order/presets", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	data, ok := iptvDecodeData(t, rr).([]any)
	if !ok || len(data) != 1 || data[0].(map[string]any)["code"] != "es" {
		t.Errorf("unexpected body: %v", data)
	}
}

func TestIPTVHandler_ApplyChannelOrderPreset(t *testing.T) {
	env := newIPTVTestEnv(t)
	presetRouter(env)
	rr := env.do(http.MethodPost, "/libraries/lib-1/channels/order/preset", `{"preset":"es"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if env.svc.lastPresetApplied != "lib-1:es" {
		t.Errorf("service got %q", env.svc.lastPresetApplied)
	}
	if data := iptvDecodeData(t, rr).(map[string]any); data["applied"] != true {
		t.Errorf("applied flag missing: %v", data)
	}
}

func TestIPTVHandler_ApplyChannelOrderPreset_Errors(t *testing.T) {
	env := newIPTVTestEnv(t)
	presetRouter(env)
	if rr := env.do(http.MethodPost, "/libraries/lib-1/channels/order/preset", `{bad`); rr.Code != http.StatusBadRequest {
		t.Errorf("malformed JSON: status = %d", rr.Code)
	}
	if rr := env.do(http.MethodPost, "/libraries/lib-1/channels/order/preset", `{"preset":"zz"}`); rr.Code != http.StatusBadRequest {
		t.Errorf("unknown preset: status = %d, body = %s", rr.Code, rr.Body.String())
	}
}
