package imaging

import (
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// ThumbnailQuality es la calidad JPEG de las miniaturas generadas por
// ?w=N. 85 en vez de 80: los backdrops a pantalla completa en TV enseñan
// el blocking de JPEG en degradados (cielos, fundidos a negro) y el coste
// en bytes es ~15 %.
const ThumbnailQuality = 85

// PosterThumbWidth: el ancho que pide la web en las rejillas. Se crea al
// descargar el póster, no la primera vez que alguien lo mira.
const PosterThumbWidth = 480

// ThumbVariant va en el nombre del fichero y en el ETag: al cambiar la forma
// de generar las miniaturas, súbelo y las viejas dejan de servirse.
const ThumbVariant = "_r2"

// thumbSlots: un póster original ocupa unos 50 MB al descodificarlo. Sin
// límite, abrir una biblioteca recién escaneada pasaba de 1,5 GB.
var thumbSlots = make(chan struct{}, min(4, runtime.GOMAXPROCS(0)))

// Thumbnail devuelve la ruta de la miniatura de una imagen; la crea si falta.
func Thumbnail(imageDir, imageID, srcPath string, width int) (string, error) {
	dst := filepath.Join(imageDir, ".thumbnails",
		fmt.Sprintf("%s_w%d%s%s", imageID, width, ThumbVariant, filepath.Ext(srcPath)))
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	thumbSlots <- struct{}{}
	defer func() { <-thumbSlots }()
	if _, err := os.Stat(dst); err == nil { // la hizo otra petición mientras
		return dst, nil
	}
	return dst, GenerateThumbnail(srcPath, dst, width)
}

// GenerateThumbnail: resize a maxWidth (aspect-ratio preservado, filtro
// Catmull-Rom) y escribe a dstPath. Sólo JPEG y PNG (std-lib + x/image).
//
// Antes se usaba vecino más cercano: un backdrop "original" de TMDb
// (3840 px) reducido a 1280 px salía con aliasing visible ("pixelado")
// en la TV. Catmull-Rom es un resampler bicúbico que promedia los píxeles
// fuente: nítido sin escalera. Cuesta ~100-300 ms por backdrop 4K en un
// x86 modesto, pero se paga una vez por (imagen, ancho) — el handler
// cachea el resultado en disco.
func GenerateThumbnail(srcPath, dstPath string, maxWidth int) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer src.Close() //nolint:errcheck

	img, format, err := image.Decode(src)
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}

	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()

	if srcW <= maxWidth {
		// Imagen ya más pequeña; copiamos tal cual.
		return copyFile(srcPath, dstPath)
	}

	dstW := maxWidth
	dstH := srcH * maxWidth / srcW
	if dstH < 1 {
		dstH = 1
	}

	resized := resample(img, dstW, dstH)

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create thumbnail dir: %w", err)
	}

	// A un temporal propio y luego se renombra: con dos peticiones a la vez,
	// la segunda servía el fichero a medio escribir.
	out, err := os.CreateTemp(filepath.Dir(dstPath), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create thumbnail file: %w", err)
	}
	defer os.Remove(out.Name()) //nolint:errcheck // ya no existe si salió bien

	if strings.EqualFold(format, "png") {
		err = png.Encode(out, resized)
	} else {
		err = jpeg.Encode(out, resized, &jpeg.Options{Quality: ThumbnailQuality})
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("encode thumbnail: %w", err)
	}
	return os.Rename(out.Name(), dstPath)
}

// resample escala src a dstW×dstH con el kernel Catmull-Rom de x/image
// (bicúbico, buen equilibrio nitidez/suavidad tanto reduciendo como
// ampliando). Devuelve siempre un *image.RGBA nuevo.
func resample(src image.Image, dstW, dstH int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return AtomicWriteFile(dst, data, 0o644)
}
