package imaging

import (
	"bytes"
	"image"
	_ "image/jpeg" // register JPEG decoder for image.Decode
	_ "image/png"  // register PNG decoder for image.Decode
	"log/slog"

	_ "golang.org/x/image/webp" // register WebP decoder for image.Decode

	"hubplay/internal/blurhash"
)

// Analyze saca de una imagen su vista previa borrosa (blurhash) y los dos
// colores del degradado (paletteFromImage). Todo de una vez: descodificar un
// póster grande es lo que más CPU gasta al dar de alta una película.
//
// Acepta JPEG, PNG y WebP. WebP hace falta para los logos de Fanart —
// si se quita ese decoder, devolvería cadena vacía silenciosamente y el
// frontend pintaría el placeholder gris en su lugar.
//
// Devuelve cadenas vacías para formatos no soportados (GIF animado, AVIF,
// BMP, etc.). Se admite un logger nulo.
func Analyze(data []byte, logger *slog.Logger) (hash, vibrant, muted string) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		if logger != nil {
			logger.Warn("failed to decode image", "error", err)
		}
		return "", "", ""
	}
	vibrant, muted = paletteFromImage(img)
	return blurhash.Encode(4, 3, img), vibrant, muted
}
