package online

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/torrentstream"
)

type fakeEngine struct {
	got    *torrentstream.FileTarget
	src    *string
	onDone *func(error)
}

func (f fakeEngine) StartFileDownload(src string, ft torrentstream.FileTarget, onDone func(error)) torrentstream.DownloadJob {
	*f.got, *f.src, *f.onDone = ft, src, onDone
	return torrentstream.DownloadJob{ID: "j1", Name: filepath.Base(ft.Dest), Status: torrentstream.DownloadQueued}
}
func (fakeEngine) Downloads() []torrentstream.DownloadJob { return nil }
func (fakeEngine) RemoveDownload(string) (bool, error)    { return true, nil }
func (fakeEngine) RetryDownload(id string) (torrentstream.DownloadJob, error) {
	if id != "falló" {
		return torrentstream.DownloadJob{}, torrentstream.ErrNotRetryable
	}
	return torrentstream.DownloadJob{ID: "j2", Status: torrentstream.DownloadQueued}, nil
}

type fakeRoots struct{ scanned *[]string }

func (fakeRoots) Root(_ context.Context, series bool) (string, string, error) {
	if series {
		return "lib-series", "/media/series", nil
	}
	return "lib-movies", "/media/pelis", nil
}
func (f fakeRoots) Scan(_ context.Context, id string) error {
	*f.scanned = append(*f.scanned, id)
	return nil
}

type fakeTorrentKeys map[string]addons.TorrentRef

func (f fakeTorrentKeys) Torrent(key string) (addons.TorrentRef, bool) {
	r, ok := f[key]
	return r, ok
}

// Hijos para "la serie ya está": serie → temporada → episodio con ruta.
type fakeChildren map[string][]*librarymodel.Item

func (f fakeChildren) GetChildren(_ context.Context, id string) ([]*librarymodel.Item, error) {
	return f[id], nil
}

type downloadSetup struct {
	h       *Handler
	got     torrentstream.FileTarget
	src     string
	onDone  func(error)
	scanned []string
}

func newDownloadSetup(meta addons.Meta, ext fakeExt, items fakeItems, children fakeChildren, engineOn bool) *downloadSetup {
	d := &downloadSetup{}
	h := NewHandler(fakeDisc{meta: meta}, fakeTr{f: &fakeFinder{}}, ext, items, fakeLibs{"lib-series"}, fakeUsers{},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.SetDownloads(DownloadDeps{
		Torrents: fakeTorrentKeys{"k1": {Magnet: "magnet:?xt=urn:btih:x", FileIdx: 3, FileName: "Pride.S01E02.mkv"}},
		Engine: func() FileDownloader {
			if !engineOn {
				return nil
			}
			return fakeEngine{got: &d.got, src: &d.src, onDone: &d.onDone}
		},
		Library:  fakeRoots{scanned: &d.scanned},
		Children: children,
		Spare:    func(root string) string { return filepath.Join(root, ".hubplay-torrent") },
	})
	d.h = h
	return d
}

func (d *downloadSetup) post(t *testing.T, role, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/addons/download", bytes.NewBufferString(body))
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1", Role: role}))
	rec := httptest.NewRecorder()
	d.h.Download(rec, req)
	return rec
}

// Una película va a su carpeta con el id de TMDb, como Jellyfin y Radarr:
// el escáner la reconoce sin buscar. Al acabar se escanea su biblioteca.
func TestDownload_PeliculaConSuNombre(t *testing.T) {
	meta := addons.Meta{MetaPreview: addons.MetaPreview{ID: "tt1375666", Type: "movie", Name: "Inception: Origen", ReleaseInfo: "2010"}}
	d := newDownloadSetup(meta, fakeExt{}, fakeItems{}, nil, true)
	rec := d.post(t, "admin", `{"type":"movie","id":"tt1375666","key":"k1"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	want := filepath.Join("/media/pelis", "Inception Origen (2010) [tmdbid-27205]", "Inception Origen (2010) [tmdbid-27205]")
	if d.got.Dest != want || d.src != "magnet:?xt=urn:btih:x" || d.got.Spec.Index != 3 || d.got.Spec.Name != "Pride.S01E02.mkv" ||
		d.got.ScratchDir != filepath.Join("/media/pelis", ".hubplay-torrent") {
		t.Fatalf("destino %q, %q %+v", d.got.Dest, d.src, d.got.Spec)
	}
	if i := d.got.Info; i.Title != "Inception: Origen" || i.Subtitle != "2010" || i.Link != "/online/movie/tt1375666" {
		t.Errorf("lo que enseña la lista: %+v", i)
	}
	d.onDone(nil)
	if len(d.scanned) != 1 || d.scanned[0] != "lib-movies" {
		t.Errorf("escaneo: %v", d.scanned)
	}
}

// Un episodio va a "Season NN" de su serie; si la serie ya está en la
// biblioteca, a su carpeta (otra la duplicaría).
func TestDownload_EpisodioEnSuSerie(t *testing.T) {
	meta := addons.Meta{MetaPreview: addons.MetaPreview{ID: "tt36475261", Type: "series", Name: "Pride and Prejudice", ReleaseInfo: "2026–"}}
	d := newDownloadSetup(meta, fakeExt{}, fakeItems{}, nil, true)
	if rec := d.post(t, "admin", `{"type":"series","id":"tt36475261:1:2","key":"k1"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	want := filepath.Join("/media/series", "Pride and Prejudice (2026)", "Season 01", "Pride and Prejudice S01E02")
	if d.got.Dest != want {
		t.Fatalf("nueva: %q", d.got.Dest)
	}
	if i := d.got.Info; i.Subtitle != "T1 · E2" || i.Link != "/online/series/tt36475261" {
		t.Errorf("lo que enseña la lista: %+v", i)
	}

	children := fakeChildren{
		"s1": {{ID: "t1"}},
		"t1": {{ID: "e1", Path: "/media/series/Orgullo y prejuicio/Temporada 1/ep1.mkv"}},
	}
	d = newDownloadSetup(meta, fakeExt{"imdb:tt36475261": "s1"}, fakeItems{"s1": "lib-series"}, children, true)
	if rec := d.post(t, "admin", `{"type":"series","id":"tt36475261:1:3","key":"k1"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	want = filepath.Join("/media/series", "Orgullo y prejuicio", "Season 01", "Pride and Prejudice S01E03")
	if d.got.Dest != want {
		t.Fatalf("ya estaba: %q", d.got.Dest)
	}
}

func TestDownload_Rechazos(t *testing.T) {
	meta := addons.Meta{MetaPreview: addons.MetaPreview{ID: "tt1", Type: "movie", Name: "Peli"}}
	cases := []struct {
		name, role, body string
		engine           bool
		code             int
		text             string
	}{
		{"no admin", "user", `{"type":"movie","id":"tt1","key":"k1"}`, true, 403, "FORBIDDEN"},
		{"enlace", "admin", `{"type":"movie","id":"tt1","key":"otra"}`, true, 422, "NOT_TORRENT"},
		{"motor apagado", "admin", `{"type":"movie","id":"tt1","key":"k1"}`, false, 409, "TORRENTS_OFF"},
		{"episodio sin número", "admin", `{"type":"series","id":"tt1:1","key":"k1"}`, true, 400, "INVALID_ID"},
		{"ruta en el id", "admin", `{"type":"movie","id":"../tt1","key":"k1"}`, true, 400, "INVALID_ID"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDownloadSetup(meta, fakeExt{}, fakeItems{}, nil, c.engine)
			rec := d.post(t, c.role, c.body)
			if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.text) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
		})
	}
}

// El título no puede sacar el fichero de su carpeta ni romper el nombre.
func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"Star Wars: Episodio IV": "Star Wars Episodio IV",
		"../../etc/passwd":       "etc passwd",
		"AC/DC  Live?":           "AC DC Live",
		"...":                    "",
	} {
		if got := safeName(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

// Reintentar una que falló al pasarla a la biblioteca; otra, no.
func TestRetryDownload(t *testing.T) {
	d := newDownloadSetup(addons.Meta{}, fakeExt{}, fakeItems{}, nil, true)
	r := chi.NewRouter()
	r.Post("/addons/downloads/{id}/retry", d.h.RetryDownload)
	do := func(id, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/addons/downloads/"+id+"/retry", nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1", Role: role}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("falló", "admin"); rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"j2"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := do("otra", "admin"); rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := do("falló", "user"); rec.Code != http.StatusForbidden {
		t.Fatalf("%d", rec.Code)
	}
}

// Antes de bajar 12 GB, lo que trae de verdad: el nombre puede mentir.
func TestCheckDownload(t *testing.T) {
	cases := []struct {
		name, body string
		info       torrentstream.MediaInfo
		err        error
		code       int
		want       string
	}{
		{"miente", `{"key":"k1","lang":"es","resolution":"2160p"}`,
			torrentstream.MediaInfo{Height: 1080, Audio: []torrentstream.AudioTrack{{Language: "eng"}}}, nil, 200,
			`"resolution":"1080p","audio":["eng"],"lang_ok":false,"resolution_ok":false`},
		{"cuadra (un 4K recortado mide menos)", `{"key":"k1","lang":"es","resolution":"2160p"}`,
			torrentstream.MediaInfo{Height: 1600, Audio: []torrentstream.AudioTrack{{Language: "eng"}, {Language: "spa", Title: "Castellano"}}}, nil, 200,
			`"lang_ok":true,"resolution_ok":true`},
		{"latino no es castellano", `{"key":"k1","lang":"es"}`,
			torrentstream.MediaInfo{Height: 1080, Audio: []torrentstream.AudioTrack{{Language: "es-419"}}}, nil, 200,
			`"audio":["lat"],"lang_ok":false`},
		{"sin pares", `{"key":"k1","lang":"es"}`, torrentstream.MediaInfo{}, torrentstream.ErrNoPeers, 502, "CHECK_FAILED"},
		{"enlace", `{"key":"otra"}`, torrentstream.MediaInfo{}, nil, 422, "NOT_TORRENT"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDownloadSetup(addons.Meta{}, fakeExt{}, fakeItems{}, nil, true)
			d.h.dl.Inspect = func(context.Context, addons.TorrentRef) (torrentstream.MediaInfo, error) { return c.info, c.err }
			req := httptest.NewRequest(http.MethodPost, "/addons/download/check", bytes.NewBufferString(c.body))
			req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1", Role: "admin"}))
			rec := httptest.NewRecorder()
			d.h.CheckDownload(rec, req)
			if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
		})
	}
	// Sin ffmpeg no se puede comprobar.
	d := newDownloadSetup(addons.Meta{}, fakeExt{}, fakeItems{}, nil, true)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"key":"k1"}`))
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1", Role: "admin"}))
	rec := httptest.NewRecorder()
	d.h.CheckDownload(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("sin ffmpeg: %d", rec.Code)
	}
}
