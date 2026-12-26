package iptvhandler

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"hubplay/internal/iptv"
	iptvmodel "hubplay/internal/iptv/model"
	"hubplay/internal/testutil"
)

// Los códigos los leen la web y la app de TV para elegir el aviso.
func TestStream_ErrorConCausa(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"no contesta", &net.OpError{Op: "dial", Err: errors.New("connection refused")},
			http.StatusGatewayTimeout, "UPSTREAM_TIMEOUT"},
		{"sin causa conocida", errors.New("boom"), http.StatusBadGateway, "UPSTREAM_ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newIPTVTestEnv(t)
			env.svc.channelByID["c-1"] = &iptvmodel.Channel{
				ID: "c-1", LibraryID: "lib-1", IsActive: true, StreamURL: "http://up/live.m3u8",
			}
			env.proxy.streamFn = func(http.ResponseWriter, string, string) error { return tc.err }
			rr := env.do(http.MethodGet, "/api/v1/channels/c-1/stream", "")
			wantError(t, rr, tc.status, tc.code)
		})
	}
}

// Con el proxy de verdad: del código del proveedor al que damos nosotros.
func TestStream_ErrorConCausa_ProxyReal(t *testing.T) {
	proxy := iptv.NewStreamProxy(testutil.NopLogger())
	proxy.SetAllowPrivateUpstreams(true)
	for upstream, code := range map[int]string{
		http.StatusForbidden: "UPSTREAM_REJECTED",
		http.StatusNotFound:  "UPSTREAM_NOT_FOUND",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(upstream)
		}))
		env := newIPTVTestEnv(t)
		env.svc.channelByID["c-1"] = &iptvmodel.Channel{
			ID: "c-1", LibraryID: "lib-1", IsActive: true, StreamURL: srv.URL + "/live.m3u8",
		}
		env.proxy.streamFn = func(w http.ResponseWriter, id, url string) error {
			return proxy.ProxyStream(context.Background(), w, id, url)
		}
		rr := env.do(http.MethodGet, "/api/v1/channels/c-1/stream", "")
		srv.Close()
		wantError(t, rr, http.StatusBadGateway, code)
	}
}

func wantError(t *testing.T, rr *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("respuesta sin sobre de error: %q", rr.Body.String())
	}
	if rr.Code != status || body.Error.Code != code {
		t.Errorf("%d %s, quería %d %s", rr.Code, body.Error.Code, status, code)
	}
}
