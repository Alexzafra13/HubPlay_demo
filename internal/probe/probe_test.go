package probe

import (
	"testing"
	"time"
)

func TestParseOutput_Movie(t *testing.T) {
	data := []byte(`{
		"format": {
			"filename": "/media/movie.mkv",
			"duration": "7325.123",
			"size": "4294967296",
			"bit_rate": "4690000",
			"format_name": "matroska,webm"
		},
		"streams": [
			{
				"index": 0,
				"codec_type": "video",
				"codec_name": "h264",
				"profile": "High",
				"bit_rate": "4500000",
				"width": 1920,
				"height": 1080,
				"r_frame_rate": "24000/1001",
				"color_transfer": "",
				"color_space": "bt709",
				"disposition": {"default": 1, "forced": 0}
			},
			{
				"index": 1,
				"codec_type": "audio",
				"codec_name": "aac",
				"bit_rate": "128000",
				"channels": 6,
				"sample_rate": "48000",
				"tags": {"language": "eng", "title": "Surround 5.1"},
				"disposition": {"default": 1}
			},
			{
				"index": 2,
				"codec_type": "subtitle",
				"codec_name": "subrip",
				"tags": {"language": "spa", "title": "Spanish"},
				"disposition": {"default": 0, "forced": 0, "hearing_impaired": 1}
			}
		]
	}`)

	result, err := parseOutput(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Format
	if result.Format.Filename != "/media/movie.mkv" {
		t.Errorf("expected filename, got %q", result.Format.Filename)
	}
	if result.Format.Size != 4294967296 {
		t.Errorf("expected size 4294967296, got %d", result.Format.Size)
	}
	if result.Format.BitRate != 4690000 {
		t.Errorf("expected bitrate 4690000, got %d", result.Format.BitRate)
	}
	if result.Format.FormatName != "matroska,webm" {
		t.Errorf("expected format 'matroska,webm', got %q", result.Format.FormatName)
	}

	// Duration — ~7325 seconds
	expectedDuration := time.Duration(7325.123 * float64(time.Second))
	diff := result.Format.Duration - expectedDuration
	if diff < 0 {
		diff = -diff
	}
	if diff > time.Millisecond {
		t.Errorf("expected duration ~%v, got %v", expectedDuration, result.Format.Duration)
	}

	// Streams
	if len(result.Streams) != 3 {
		t.Fatalf("expected 3 streams, got %d", len(result.Streams))
	}

	video := result.Streams[0]
	if video.CodecType != "video" {
		t.Errorf("expected video stream, got %q", video.CodecType)
	}
	if video.CodecName != "h264" {
		t.Errorf("expected h264, got %q", video.CodecName)
	}
	if video.Width != 1920 || video.Height != 1080 {
		t.Errorf("expected 1920x1080, got %dx%d", video.Width, video.Height)
	}
	// 24000/1001 ≈ 23.976
	if video.FrameRate < 23.975 || video.FrameRate > 23.977 {
		t.Errorf("expected frame rate ~23.976, got %f", video.FrameRate)
	}
	if !video.IsDefault {
		t.Error("expected video to be default")
	}

	audio := result.Streams[1]
	if audio.Channels != 6 {
		t.Errorf("expected 6 channels, got %d", audio.Channels)
	}
	if audio.Language != "eng" {
		t.Errorf("expected language 'eng', got %q", audio.Language)
	}
	if audio.Title != "Surround 5.1" {
		t.Errorf("expected title 'Surround 5.1', got %q", audio.Title)
	}

	sub := result.Streams[2]
	if sub.Language != "spa" {
		t.Errorf("expected language 'spa', got %q", sub.Language)
	}
	if !sub.IsHearingImpaired {
		t.Error("expected hearing impaired flag")
	}
}

func TestParseOutput_HDR(t *testing.T) {
	dovi := func(profile, compatID int) []ffprobeSideData {
		return []ffprobeSideData{{
			SideDataType: "DOVI configuration record",
			DVProfile:    profile,
			DVBLCompatID: compatID,
		}}
	}
	tests := []struct {
		name          string
		colorTransfer string
		profile       string
		sideData      []ffprobeSideData
		wantHDR       string
	}{
		{"HDR10", "smpte2084", "", nil, "HDR10"},
		{"HLG", "arib-std-b67", "", nil, "HLG"},
		{"DolbyVision via profile", "", "Dolby Vision profile 5", nil, "DolbyVision"},
		{"SDR", "bt709", "", nil, ""},
		// PB-23: el DOVI record manda sobre color_transfer. Un DV P5
		// (compat 0) anuncia smpte2084 y se etiquetaba HDR10 — colores
		// verde/morado al reproducirlo como PQ normal.
		{"DV P5 sin base compatible", "smpte2084", "Main 10", dovi(5, 0), "DolbyVision"},
		{"DV P8.1 base HDR10", "smpte2084", "Main 10", dovi(8, 1), "HDR10"},
		{"DV P7 base HDR10 (Blu-ray)", "smpte2084", "Main 10", dovi(7, 6), "HDR10"},
		{"DV P8.4 base HLG", "arib-std-b67", "Main 10", dovi(8, 4), "HLG"},
		{"DV P8.2 base SDR", "bt709", "Main 10", dovi(8, 2), ""},
		// Otros side data (ej. Display Matrix) no disparan la rama DV.
		{"side data no-DOVI", "smpte2084", "", []ffprobeSideData{{SideDataType: "Display Matrix"}}, "HDR10"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectHDR(tt.colorTransfer, tt.profile, tt.sideData)
			if got != tt.wantHDR {
				t.Errorf("expected %q, got %q", tt.wantHDR, got)
			}
		})
	}
}

// TestParseOutput_DOVISideData pinea el wire-shape: el JSON real de
// ffprobe con side_data_list debe terminar en HDRType=DolbyVision.
func TestParseOutput_DOVISideData(t *testing.T) {
	raw := `{
		"format": {"filename": "dv.mkv", "duration": "10.0", "format_name": "matroska,webm"},
		"streams": [{
			"index": 0,
			"codec_type": "video",
			"codec_name": "hevc",
			"profile": "Main 10",
			"color_transfer": "smpte2084",
			"side_data_list": [
				{"side_data_type": "DOVI configuration record",
				 "dv_profile": 5, "dv_level": 6,
				 "dv_bl_signal_compatibility_id": 0}
			]
		}]
	}`
	result, err := parseOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}
	if got := result.Streams[0].HDRType; got != "DolbyVision" {
		t.Errorf("expected DolbyVision, got %q", got)
	}
}

func TestParseFrameRate(t *testing.T) {
	tests := []struct {
		input string
		want  float64
	}{
		{"24000/1001", 23.976},
		{"30/1", 30.0},
		{"25/1", 25.0},
		{"0/0", 0},
		{"invalid", 0},
	}

	for _, tt := range tests {
		got := parseFrameRate(tt.input)
		diff := got - tt.want
		if diff < 0 {
			diff = -diff
		}
		if diff > 0.001 {
			t.Errorf("parseFrameRate(%q) = %f, want %f", tt.input, got, tt.want)
		}
	}
}

func TestDurationTicks(t *testing.T) {
	d := 2*time.Hour + 30*time.Minute
	ticks := DurationTicks(d)

	// 2.5 hours = 9000 seconds = 90,000,000,000 ticks
	expected := int64(90000000000)
	if ticks != expected {
		t.Errorf("expected %d ticks, got %d", expected, ticks)
	}

	// Round-trip
	back := TicksToDuration(ticks)
	if back != d {
		t.Errorf("expected %v, got %v", d, back)
	}
}

func TestParseOutput_InvalidJSON(t *testing.T) {
	_, err := parseOutput([]byte("not json"))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParseOutput_Empty(t *testing.T) {
	result, err := parseOutput([]byte(`{"format":{},"streams":[]}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Streams) != 0 {
		t.Errorf("expected 0 streams, got %d", len(result.Streams))
	}
}

// PB-24 (audit 2026-06-10): la carátula embebida llega como "video
// stream" con disposition attached_pic=1 — debe marcarse para que el
// scanner no la persista como pista de vídeo real (un MP3 con carátula
// caía a transcode completo).
func TestParseOutput_AttachedPic(t *testing.T) {
	data := []byte(`{
		"format": {"format_name": "mp3", "duration": "180.5"},
		"streams": [
			{"index": 0, "codec_type": "audio", "codec_name": "mp3"},
			{"index": 1, "codec_type": "video", "codec_name": "mjpeg",
			 "disposition": {"attached_pic": 1}}
		]
	}`)
	res, err := parseOutput(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Streams) != 2 {
		t.Fatalf("expected 2 streams, got %d", len(res.Streams))
	}
	if res.Streams[0].IsAttachedPic {
		t.Error("audio stream must not be attached_pic")
	}
	if !res.Streams[1].IsAttachedPic {
		t.Error("mjpeg cover art must be flagged IsAttachedPic")
	}
}

// PB-26: sin duración de contenedor se usa la de la pista más larga.
func TestParseOutput_DurationFallsBackToStreams(t *testing.T) {
	raw := `{"format":{"duration":"N/A"},"streams":[
		{"index":0,"codec_type":"video","codec_name":"h264","duration":"5400.5"},
		{"index":1,"codec_type":"audio","codec_name":"aac","duration":"5399.9"},
		{"index":2,"codec_type":"subtitle","codec_name":"subrip","duration":"N/A"}]}`
	result, err := parseOutput([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Duration(5400.5 * float64(time.Second)); result.Format.Duration != want {
		t.Errorf("duration = %v, want %v", result.Format.Duration, want)
	}
}

// Algunos MKV traen las etiquetas en mayúsculas ("LANGUAGE"): se leía solo
// "language" y las pistas salían sin idioma, así que pedir castellano
// acababa en la pista 0 (hindi) en vez de caer al inglés.
func TestParseOutput_EtiquetasEnMayusculas(t *testing.T) {
	data := []byte(`{"format":{"duration":"10"},"streams":[
		{"index":0,"codec_type":"audio","codec_name":"aac","tags":{"LANGUAGE":"hin","TITLE":"Hindi"}},
		{"index":1,"codec_type":"audio","codec_name":"aac","tags":{"Language":"eng"}}]}`)
	res, err := parseOutput(data)
	if err != nil {
		t.Fatal(err)
	}
	if res.Streams[0].Language != "hin" || res.Streams[0].Title != "Hindi" || res.Streams[1].Language != "eng" {
		t.Fatalf("%+v", res.Streams)
	}
}
