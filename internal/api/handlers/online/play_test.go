package online

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	"hubplay/internal/torrentstream"
)

type fakeStreamer struct{ err error }

func (f fakeStreamer) Streams(context.Context, string, string) ([]addons.Candidate, error) {
	return []addons.Candidate{{Key: "k1", Addon: "A", Label: "1080p"}}, nil
}
func (f fakeStreamer) Source(context.Context, string) (*addons.HTTPSource, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &addons.HTTPSource{}, nil
}

type fakeVOD struct{ res torrentstream.PlayResult }

func (f fakeVOD) Prepare(context.Context, torrentstream.Playable) (torrentstream.PlayResult, error) {
	return f.res, nil
}
func (f fakeVOD) PlaylistPath(string) (string, bool)        { return "", false }
func (f fakeVOD) SegmentPath(string, string) (string, bool) { return "", false }

func play(t *testing.T, p *Player) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/addons/play/{key}", p.Play)
	req := httptest.NewRequest(http.MethodGet, "/addons/play/k1", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestPlay_DecideComoSeReproduceYFallaParaPasarALaSiguiente(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		name string
		p    *Player
		code int
		want string
	}{
		{"directo", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayDirect}}, fakeUsers{}, log),
			200, `"url":"/api/v1/addons/stream/k1"`},
		{"remux a hls", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayRemux, HLS: true}}, fakeUsers{}, log),
			200, `"url":"/api/v1/addons/hls/k1/index.m3u8"`},
		{"recodificar apagado", NewPlayer(fakeStreamer{}, fakeVOD{res: torrentstream.PlayResult{Mode: torrentstream.PlayReencode}}, fakeUsers{}, log),
			422, "NEEDS_TRANSCODE"},
		{"fuente caída", NewPlayer(fakeStreamer{err: errors.New("status 403")}, nil, fakeUsers{}, log),
			502, "SOURCE_FAILED"},
		{"clave desconocida", NewPlayer(fakeStreamer{err: addons.ErrNoStream}, nil, fakeUsers{}, log),
			404, "NO_STREAM"},
		{"sin ffmpeg va directo", NewPlayer(fakeStreamer{}, nil, fakeUsers{}, log),
			200, `"mode":"direct"`},
		{"perfil infantil", NewPlayer(fakeStreamer{}, nil, fakeUsers{cap: "PG"}, log),
			403, "FORBIDDEN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := play(t, c.p)
			if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
				t.Fatalf("%d %s, quería %d con %s", rec.Code, rec.Body, c.code, c.want)
			}
		})
	}
}
