package scanner

import (
	"testing"
	"time"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/probe"
)

// "ash 1.mkv" no dice qué película es; a veces lo dice el propio vídeo.
func TestEmbeddedTitle(t *testing.T) {
	cover := probe.Stream{CodecType: "video", Title: "Carátula", IsAttachedPic: true}
	video := probe.Stream{CodecType: "video", Title: "Pista"}
	for want, res := range map[string]*probe.Result{
		"Ash":   {Format: probe.Format{Title: "Ash"}, Streams: []probe.Stream{video}},
		"Pista": {Streams: []probe.Stream{cover, video}},
		"":      {Streams: []probe.Stream{{CodecType: "audio", Title: "Castellano"}}},
	} {
		s, items, _ := newTestScanner(t)
		s.prober = &mockProber{result: res}
		now := time.Now()
		if err := items.Create(t.Context(), &librarymodel.Item{
			ID: "p", LibraryID: "lib-test", Type: "movie", Title: "ash 1", Path: "/p/ash 1.mkv", AddedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.EmbeddedTitle(t.Context(), "p"); err != nil || got != want {
			t.Errorf("%q %v, quiero %q", got, err, want)
		}
	}
}
