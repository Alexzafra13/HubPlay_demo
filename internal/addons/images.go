package addons

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hubplay/internal/imaging"
)

// Los pósters de los add-ons viven en hosts de terceros. Pasan por el
// servidor para que la CSP no tenga que abrir img-src a cualquiera y
// para que esos hosts no vean la IP de cada espectador. Solo se sirven
// URLs que el propio servidor ha entregado (ImageKey): no es un proxy
// abierto.

var ErrNoImage = errors.New("addon image unavailable")

// ImageKey registra la URL y devuelve su clave; "" si no hay imagen.
func (s *Service) ImageKey(rawURL string) string {
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return ""
	}
	sum := sha256.Sum256([]byte(rawURL))
	key := hex.EncodeToString(sum[:16])
	s.mu.Lock()
	s.images[key] = rawURL
	s.mu.Unlock()
	return key
}

// ImagePath devuelve el fichero en disco de una imagen ya entregada,
// descargándola la primera vez.
func (s *Service) ImagePath(ctx context.Context, key string) (string, error) {
	// La clave llega de la URL y acaba en una ruta de disco.
	if !isKey(key) {
		return "", ErrNoImage
	}
	path := filepath.Join(s.imageDir, key)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	s.mu.Lock()
	rawURL, ok := s.images[key]
	failedAt, failed := s.badImages[key]
	s.mu.Unlock()
	if !ok {
		return "", ErrNoImage
	}
	// Una imagen que no existe se pedía al add-on en cada carga.
	if failed && s.now().Sub(failedAt) < badImageTTL {
		return "", ErrNoImage
	}
	data, err := s.fetch(ctx, rawURL)
	if err == nil && !strings.HasPrefix(http.DetectContentType(data), "image/") {
		err = errors.New("no es una imagen")
	}
	if err != nil {
		s.mu.Lock()
		if len(s.badImages) >= urlsMax {
			clear(s.badImages)
		}
		s.badImages[key] = s.now()
		s.mu.Unlock()
		return "", errors.Join(ErrNoImage, err)
	}
	if err := os.MkdirAll(s.imageDir, 0o755); err != nil {
		return "", err
	}
	if err := imaging.AtomicWriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func isKey(k string) bool {
	if len(k) != 32 {
		return false
	}
	for _, c := range k {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// badImageTTL: una imagen que falló no se vuelve a pedir en este rato.
const badImageTTL = time.Hour

// imagesMaxAge: los pósters en disco no se limpiaban nunca y "ver todo"
// no tiene fin. Uno que se vuelva a ver tras esto se baja otra vez.
const imagesMaxAge = 30 * 24 * time.Hour

// PruneImages borra los pósters bajados hace más de imagesMaxAge. Se
// llama al arrancar: el servidor se reinicia con cada actualización.
func (s *Service) PruneImages() {
	entries, err := os.ReadDir(s.imageDir)
	if err != nil {
		return // sin carpeta aún: nada que limpiar
	}
	n := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !isKey(e.Name()) || s.now().Sub(info.ModTime()) < imagesMaxAge {
			continue
		}
		if os.Remove(filepath.Join(s.imageDir, e.Name())) == nil {
			n++
		}
	}
	if n > 0 {
		s.logger.Info("pósters viejos borrados", "count", n)
	}
}
