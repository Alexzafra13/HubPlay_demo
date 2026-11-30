package iptvhandler

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	iptvmodel "hubplay/internal/iptv/model"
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

// The curation panel needs the same logo placeholder as the user list;
// without it every channel with a dead logo URL rendered as "?".
func TestIPTVHandler_ListLibraryChannelsAdmin_IncludesLogoPlaceholder(t *testing.T) {
	env := newIPTVTestEnv(t)
	env.svc.channels["lib-1"] = []*iptvmodel.Channel{
		{ID: "ch-1", LibraryID: "lib-1", Name: "La 1", Number: 1, IsActive: true},
	}
	r := chi.NewRouter()
	r.Get("/libraries/{id}/channels/admin-view", env.handler.ListLibraryChannelsAdmin)
	env.router = r

	rr := env.do(http.MethodGet, "/libraries/lib-1/channels/admin-view", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	rows := iptvDecodeData(t, rr).([]any)
	row := rows[0].(map[string]any)
	if row["logo_initials"] == "" || row["logo_initials"] == nil || row["logo_bg"] == nil || row["logo_fg"] == nil {
		t.Errorf("logo placeholder missing: %v", row)
	}
}
