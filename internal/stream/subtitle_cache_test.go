package stream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

type subtitleEnv struct {
	cache   *SubtitleCache
	path    string
	streams []*librarymodel.MediaStream
	passes  [][]int // pistas de cada pasada de ffmpeg
	fail    func(tracks []int) error
}

func newSubtitleEnv(t *testing.T) *subtitleEnv {
	e := &subtitleEnv{
		cache: NewSubtitleCache(filepath.Join(t.TempDir(), "subtitles"), testutil.NopLogger()),
		path:  filepath.Join(t.TempDir(), "movie.mkv"),
		streams: []*librarymodel.MediaStream{
			{StreamIndex: 0, StreamType: "video", Codec: "h264"},
			{StreamIndex: 3, StreamType: "subtitle", Codec: "subrip"},
			{StreamIndex: 4, StreamType: "subtitle", Codec: "hdmv_pgs_subtitle"},
			{StreamIndex: 5, StreamType: "subtitle", Codec: "ass"},
		},
	}
	if err := os.WriteFile(e.path, []byte("no es un vídeo"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.cache.extract = func(ctx context.Context, _ string, outputs map[int]string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		tracks := slices.Sorted(maps.Keys(outputs))
		e.passes = append(e.passes, tracks)
		if e.fail != nil {
			if err := e.fail(tracks); err != nil {
				return err
			}
		}
		for i, out := range outputs {
			if err := os.WriteFile(out, fmt.Appendf(nil, "WEBVTT %d", i), 0o644); err != nil {
				return err
			}
		}
		return nil
	}
	return e
}

func (e *subtitleEnv) want(t *testing.T, ctx context.Context, track int) {
	t.Helper()
	f, err := e.cache.Track(ctx, e.path, e.streams, track)
	if err != nil {
		t.Fatalf("pista %d: %v", track, err)
	}
	defer f.Close() //nolint:errcheck
	if got, _ := io.ReadAll(f); string(got) != fmt.Sprintf("WEBVTT %d", track) {
		t.Errorf("pista %d = %q", track, got)
	}
}

func TestSubtitleCache_OnePassForAllTextTracks(t *testing.T) {
	e := newSubtitleEnv(t)
	for _, track := range []int{3, 5, 3} {
		e.want(t, context.Background(), track)
	}
	if len(e.passes) != 1 || !slices.Equal(e.passes[0], []int{3, 5}) {
		t.Errorf("pasadas = %v, want una con las pistas de texto", e.passes)
	}
}

func TestSubtitleCache_BrokenTrackDoesNotSpoilTheRest(t *testing.T) {
	e := newSubtitleEnv(t)
	e.fail = func(tracks []int) error {
		if slices.Contains(tracks, 5) {
			return errors.New("pista rara")
		}
		return nil
	}
	e.want(t, context.Background(), 3)
	if len(e.passes) != 2 {
		t.Errorf("pasadas = %v, want la conjunta y la suelta", e.passes)
	}
}

// Un amigo espera 45 s como mucho; si al irse se cortara la extracción, un
// fichero grande no terminaría nunca.
func TestSubtitleCache_FinishesWhenTheRequestGoesAway(t *testing.T) {
	e := newSubtitleEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.want(t, ctx, 3)
}
