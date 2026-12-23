package fedhandler

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hubplay/internal/federation"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

func (e *fedTestEnv) request(t *testing.T, method, path string, body io.Reader) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.peerToken())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

const sessionPath = "/api/v1/peer/stream/session/"

// El amigo recibía el manifest que ffmpeg va escribiendo: no podía saltar
// más allá de lo ya convertido.
func TestFederationStream_QualityPlaylistCoversWholeMovie(t *testing.T) {
	env := newFedTestEnv(t)
	env.share(federation.ShareScopes{CanBrowse: true, CanPlay: true})
	env.items.byID[env.itemID].DurationTicks = 60 * 10_000_000
	sid := env.startSessionAndGetSID(t)

	code, body := env.request(t, http.MethodGet, sessionPath+sid+"/720p/index.m3u8", nil)
	if code != http.StatusOK || !strings.Contains(body, "#EXT-X-ENDLIST") || strings.Count(body, "\nsegment") != 10 {
		t.Fatalf("status = %d, playlist:\n%s", code, body)
	}
}

func TestFederationStream_FarSeekRestartsTranscode(t *testing.T) {
	env := newFedTestEnv(t)
	env.share(federation.ShareScopes{CanBrowse: true, CanPlay: true})
	dir := t.TempDir()
	ms := &stream.ManagedSession{Session: &stream.Session{OutputDir: dir}}
	var started []stream.StartSessionRequest
	env.streams.startSessionFn = func(_ context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error) {
		started = append(started, req)
		env.streams.sessions[req.SessionKey()] = ms
		return ms, nil
	}
	restarts := []int{}
	env.streams.onRestart = func(seg int) {
		restarts = append(restarts, seg)
		_ = os.WriteFile(filepath.Join(dir, "segment00300.ts"), []byte("TS"), 0o644)
	}
	sid := env.startSessionAndGetSID(t)
	quality := started[0].ProfileName

	code, body := env.request(t, http.MethodGet, sessionPath+sid+"/"+quality+"/segment00300.ts", nil)
	if code != http.StatusOK || body != "TS" || len(restarts) != 1 || restarts[0] != 300 {
		t.Fatalf("status = %d, body = %q, reinicios = %v", code, body, restarts)
	}
}

// Quitar una biblioteca a un amigo tiene que cortar también lo que esté
// viendo, no solo impedir que empiece algo nuevo.
func TestFederationStream_UnsharingStopsActiveSession(t *testing.T) {
	env := newFedTestEnv(t)
	env.share(federation.ShareScopes{CanBrowse: true, CanPlay: true})
	env.items.byID[env.itemID].DurationTicks = 60 * 10_000_000
	sid := env.startSessionAndGetSID(t)
	env.share(federation.ShareScopes{CanBrowse: true, CanPlay: false})

	for _, p := range []string{"/720p/index.m3u8", "/720p/segment00001.ts", "/subtitles"} {
		if code, _ := env.request(t, http.MethodGet, sessionPath+sid+p, nil); code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", p, code)
		}
	}
}

func TestFederationStream_MasterSkipsQualitiesAboveSource(t *testing.T) {
	env := newFedTestEnv(t)
	env.share(federation.ShareScopes{CanBrowse: true, CanPlay: true})
	env.mediaStreams.byItem[env.itemID] = []*librarymodel.MediaStream{{StreamType: "video", Height: 720}}
	sid := env.startSessionAndGetSID(t)

	code, body := env.request(t, http.MethodGet, sessionPath+sid+"/master.m3u8", nil)
	if code != http.StatusOK || strings.Contains(body, "1080p/") || !strings.Contains(body, "\n720p/index.m3u8") {
		t.Fatalf("status = %d, master:\n%s", code, body)
	}
}

// Un cuerpo sin Content-Length se ignoraba entero, y uno con un campo
// nuevo (amigo más actualizado) daba 400.
func TestFederationStream_StartSessionReadsAnyBody(t *testing.T) {
	env := newFedTestEnv(t)
	env.share(federation.ShareScopes{CanBrowse: true, CanPlay: true})
	var got *stream.Capabilities
	env.streams.startSessionFn = func(_ context.Context, req stream.StartSessionRequest) (*stream.ManagedSession, error) {
		got = req.Caps
		return &stream.ManagedSession{}, nil
	}
	path := "/api/v1/peer/stream/" + env.itemID + "/session"
	body := `{"campo_futuro":1,"client_capabilities":{"video":["av1"],"audio":["aac"],"container":["mp4"],"hdr":["hdr10"],"channels":6}}`

	// io.MultiReader oculta el tamaño: el cliente lo manda por trozos.
	if code, b := env.request(t, http.MethodPost, path, io.MultiReader(strings.NewReader(body))); code != http.StatusOK {
		t.Fatalf("status = %d: %s", code, b)
	}
	if got == nil || !got.VideoCodecs["av1"] || !got.HDRFormats["hdr10"] || got.MaxAudioChannels != 6 {
		t.Errorf("capacidades = %+v", got)
	}
	if code, b := env.request(t, http.MethodPost, path, io.MultiReader(strings.NewReader(""))); code != http.StatusOK {
		t.Errorf("cuerpo vacío: status = %d: %s", code, b)
	}
}

func TestFederationPublic_GetItem(t *testing.T) {
	env := newFedTestEnv(t)
	path := "/api/v1/peer/items/" + env.itemID
	if code, body := env.request(t, http.MethodGet, path, nil); code != http.StatusNotFound || !strings.Contains(body, "ITEM_NOT_FOUND") {
		t.Fatalf("sin compartir: %d %s", code, body)
	}
	env.share(federation.ShareScopes{CanBrowse: true})
	if code, body := env.request(t, http.MethodGet, path, nil); code != http.StatusOK || !strings.Contains(body, `"title":"Test Movie"`) || !strings.Contains(body, env.libraryID) {
		t.Fatalf("compartido: %d %s", code, body)
	}
}
