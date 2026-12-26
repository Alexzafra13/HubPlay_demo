package torrentstream

import (
	"io"
	"time"

	"hubplay/internal/probe"
)

// Playable is the slice of *Session the transmux needs. Exported so the HTTP
// handler can name it (it passes a *Session, which satisfies this).
type Playable interface {
	InfoHash() string
	FileName() string
	Length() int64
	Reader() io.ReadSeekCloser // cada lectura cuenta como uso de la sesión
	Touch()
}

// PlayResult tells the handler how to deliver a source.
type PlayResult struct {
	Mode PlayMode
	// HLS is true when a transcode (remux OR reencode) is running and the
	// content should be played from the HLS playlist. False for direct play
	// and for reencode that was declined (disabled).
	HLS      bool
	InfoHash string // for HLS, the key under which the playlist/segments live
	// Audio: las pistas de audio del fichero y la que lleva el HLS.
	Audio      []AudioTrack
	AudioIndex int
	// Duration: la del fichero (s). Start: dónde empieza el HLS dentro de
	// él; el segundo 0 del HLS es este.
	Duration float64
	Start    float64
	// Forceable: hacía falta recodificar, no se ha hecho y se puede pedir
	// (ReencodeForcer).
	Forceable bool
	// Sequential: la fuente se lee de corrido; solo se puede saltar dentro
	// de lo ya convertido.
	Sequential bool
}

// AudioTrack: una pista de audio; Index es su número entre las de audio
// (el N de -map 0:a:N).
type AudioTrack struct {
	Index    int    `json:"index"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Codec    string `json:"codec"`
	Channels int    `json:"channels,omitempty"`
	Default  bool   `json:"default,omitempty"`
}

// AudioChooser: una fuente que elige su pista de audio una vez vistas
// las del fichero. Sin él, la primera.
type AudioChooser interface {
	ChooseAudio(tracks []AudioTrack) int
}

// ReencodeForcer: una fuente que pide recodificar aunque no esté
// permitido de oficio (VODConfig.ReencodeOnRequest).
type ReencodeForcer interface {
	ForceReencode() bool
}

func forced(sess Playable) bool {
	f, ok := sess.(ReencodeForcer)
	return ok && f.ForceReencode()
}

// Starter: una fuente que se quiere ver desde un punto aún sin convertir.
// La conversión arranca en el keyframe anterior (con -c:v copy no se
// puede cortar en otro sitio).
type Starter interface {
	StartAt() float64
}

// VODConfig configures the transmux. Zero values get sane defaults.
type VODConfig struct {
	WorkRoot    string
	FFmpegBin   string
	Prober      probe.Prober
	IdleTimeout time.Duration
	// Encoder + HWAccelInputArgs select the reencode encoder (from
	// stream.DetectHWAccel); empty Encoder defaults to software libx264.
	Encoder          string
	HWAccelInputArgs []string
	// Limits: lo que aguanta el equipo para una fuente de ese alto. Se
	// pregunta en cada conversión porque se mide después de arrancar.
	Limits func(height int, hdr bool) ReencodeLimits
	// AllowReencode gates the CPU-heavy reencode path. Default true.
	AllowReencode bool
	// ReencodeOnRequest: con AllowReencode apagado, recodificar igualmente
	// cuando la fuente lo pide (el usuario pulsó "convertir igualmente").
	// Sin GPU se recodifica por CPU, que satura el servidor: solo a mano.
	ReencodeOnRequest bool
}

// SequentialSource: una fuente que solo se puede leer de corrido (el
// origen no admite rangos). Se reempaqueta siempre y no salta.
type SequentialSource interface {
	Sequential() bool
}

func isSequential(p Playable) bool {
	s, ok := p.(SequentialSource)
	return ok && s.Sequential()
}

// ProbeKeyer: varias sesiones (un salto, otra pista de audio) de la misma
// fuente comparten su análisis: ffprobe por la red cuesta segundos.
type ProbeKeyer interface {
	ProbeKey() string
}
