package federation

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"
)

// Un amigo con una versión anterior contesta 400 a los campos que no
// conoce: hay que repetir sin ellos en vez de no poder reproducir nada.
func TestStartPeerStreamSession_OlderFriend(t *testing.T) {
	var bodies []map[string]any
	f := newPeerSearchFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		caps, _ := body["client_capabilities"].(map[string]any)
		if caps["hdr"] != nil || caps["channels"] != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"INVALID_BODY","message":"unknown field"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"session_id":"s1","method":"transcode"}`)
	})
	defer f.close()

	resp, err := f.mgr.StartPeerStreamSession(context.Background(), "peer-a", "i", PeerStreamSessionRequest{
		Capabilities: &PeerStreamCapabilities{Video: []string{"hevc"}, HDR: []string{"hdr10"}, Channels: 6},
	})
	if err != nil || resp.SessionID != "s1" || len(bodies) != 2 {
		t.Fatalf("resp = %+v, err = %v, intentos = %d", resp, err, len(bodies))
	}
	if caps := bodies[1]["client_capabilities"].(map[string]any); caps["video"] == nil {
		t.Errorf("el segundo intento perdió los códecs: %v", caps)
	}
}

// El vídeo usaba el cliente de las llamadas normales, que corta a los
// HTTPTimeout: una descarga lenta se quedaba a medias.
func TestProxyPeerStream_BodyMayOutliveHTTPTimeout(t *testing.T) {
	f := newPeerSearchFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a")
		w.(http.Flusher).Flush()
		time.Sleep(400 * time.Millisecond)
		_, _ = io.WriteString(w, "b")
	})
	defer f.close()
	f.mgr.httpClt.Timeout = 100 * time.Millisecond

	resp, err := f.mgr.ProxyPeerStreamRequest(context.Background(), "peer-a", "/api/v1/peer/stream/session/s/720p/segment00001.ts")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if b, err := io.ReadAll(resp.Body); err != nil || string(b) != "ab" {
		t.Errorf("cuerpo = %q, err = %v", b, err)
	}
}
