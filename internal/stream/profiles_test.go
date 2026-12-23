package stream_test

import (
	"strings"
	"testing"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

func TestQualities(t *testing.T) {
	for _, c := range []struct {
		name          string
		width, height int
		want          string
	}{
		{"4K", 3840, 2160, "1080p 720p 480p 360p"},
		{"panorámico 1080p", 1920, 800, "1080p 720p 480p 360p"},
		{"4:3 en 1080p", 1440, 1080, "1080p 720p 480p 360p"},
		{"720p", 1280, 720, "720p 480p 360p"},
		{"DVD", 720, 480, "480p 360p"},
		{"más pequeño que todas", 320, 240, "360p"},
		{"sin datos", 0, 0, "1080p 720p 480p 360p"},
	} {
		video := []*librarymodel.MediaStream{{StreamType: "video", Width: c.width, Height: c.height}}
		if got := strings.Join(stream.Qualities(video), " "); got != c.want {
			t.Errorf("%s: %s, quiero %s", c.name, got, c.want)
		}
	}
}

func TestProfiles_ResolutionDecreasing(t *testing.T) {
	order := []string{"1080p", "720p", "480p", "360p"}
	for i := 1; i < len(order); i++ {
		prev := stream.Profiles[order[i-1]]
		curr := stream.Profiles[order[i]]
		if curr.Width >= prev.Width || curr.Height >= prev.Height {
			t.Errorf("%s (%dx%d) should be smaller than %s (%dx%d)",
				curr.Name, curr.Width, curr.Height, prev.Name, prev.Width, prev.Height)
		}
	}
}

func TestProfiles_OriginalHasNoEncoding(t *testing.T) {
	p := stream.Profiles["original"]
	if p.Width != 0 || p.Height != 0 {
		t.Error("original profile should have zero dimensions (direct play)")
	}
	if p.VideoBitrate != "" || p.AudioBitrate != "" {
		t.Error("original profile should have no bitrate settings")
	}
}

func TestProfiles_TranscodingHaveRequiredFields(t *testing.T) {
	for _, name := range []string{"1080p", "720p", "480p", "360p"} {
		p := stream.Profiles[name]
		if p.Width == 0 || p.Height == 0 {
			t.Errorf("%s: width and height must be set", name)
		}
		if p.VideoBitrate == "" {
			t.Errorf("%s: video bitrate must be set", name)
		}
		if p.AudioBitrate == "" {
			t.Errorf("%s: audio bitrate must be set", name)
		}
		if p.MaxFrameRate == 0 {
			t.Errorf("%s: max frame rate must be set", name)
		}
	}
}

func TestDefaultProfile(t *testing.T) {
	p := stream.DefaultProfile()
	if p.Name != "720p" {
		t.Errorf("expected default profile '720p', got %q", p.Name)
	}
}
