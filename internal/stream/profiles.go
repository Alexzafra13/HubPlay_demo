package stream

import (
	"strings"

	librarymodel "hubplay/internal/library/model"
)

// Profile define un perfil de calidad de transcoding.
type Profile struct {
	Name         string
	Width        int
	Height       int
	VideoBitrate string // ej. "4000k"
	AudioBitrate string // ej. "192k"
	MaxFrameRate int
}

// Profiles mapea nombres de perfil a sus definiciones.
var Profiles = map[string]Profile{
	"1080p":    {Name: "1080p", Width: 1920, Height: 1080, VideoBitrate: "4000k", AudioBitrate: "192k", MaxFrameRate: 30},
	"720p":     {Name: "720p", Width: 1280, Height: 720, VideoBitrate: "2500k", AudioBitrate: "128k", MaxFrameRate: 30},
	"480p":     {Name: "480p", Width: 854, Height: 480, VideoBitrate: "1200k", AudioBitrate: "128k", MaxFrameRate: 30},
	"360p":     {Name: "360p", Width: 640, Height: 360, VideoBitrate: "600k", AudioBitrate: "96k", MaxFrameRate: 30},
	"original": {Name: "original"}, // Direct play, sin transcoding
}

// hlsQualities son las calidades que se ofrecen, de mayor a menor.
var hlsQualities = []string{"1080p", "720p", "480p", "360p"}

// convertSuffix distingue "720p-convert" (elegida a mano: siempre se convierte)
// de "720p" (automática: si el vídeo sirve tal cual, se copia). Va en el nombre
// para que viaje en las URLs y en la clave de la sesión.
const convertSuffix = "-convert"

// qualityProfile traduce el nombre de una variante; el desconocido, al perfil
// por defecto.
func qualityProfile(name string) (p Profile, convert bool) {
	name, convert = strings.CutSuffix(name, convertSuffix)
	p, ok := Profiles[name]
	if !ok {
		p = DefaultProfile()
	}
	return p, convert
}

// Qualities son las calidades que tienen sentido para una fuente: por encima
// de ella solo se gastaría conversión en agrandar (PB-10). Un panorámico de
// 1920x800 cuenta como 1080p. Siempre queda al menos la más baja.
func Qualities(streams []*librarymodel.MediaStream) []string {
	video, _ := pickStreams(streams, -1)
	if video == nil || video.Height == 0 {
		return hlsQualities
	}
	for i, name := range hlsQualities {
		if p := Profiles[name]; p.Height <= video.Height || p.Width <= video.Width {
			return hlsQualities[i:]
		}
	}
	return hlsQualities[len(hlsQualities)-1:]
}

// DefaultProfile devuelve el perfil de transcoding por defecto.
func DefaultProfile() Profile {
	return Profiles["720p"]
}
