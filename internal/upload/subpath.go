package upload

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrSubpathInvalid: el subpath no es seguro (absoluto, "..", caracteres
// de control o nombre nuevo vacío tras sanear). El handler lo da como 400.
var ErrSubpathInvalid = errors.New("upload subpath is invalid")

// CleanSubpath valida un subpath relativo a la librería y lo deja con "/"
// como separador, sin barras sobrantes. "" es la raíz.
//
// No reescribe los nombres: apunta a carpetas que ya existen, y sanear
// "Ocean's Eleven" a "Ocean_s Eleven" apuntaba a otra que no existe.
func CleanSubpath(raw string) (string, error) {
	p := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(p, "/") && strings.Trim(p, "/") != "" {
		return "", ErrSubpathInvalid
	}
	if len(p) >= 2 && p[1] == ':' { // letra de unidad de Windows
		return "", ErrSubpathInvalid
	}

	var segs []string
	for _, seg := range strings.Split(p, "/") {
		switch {
		case strings.TrimSpace(seg) == "" || seg == ".":
			continue
		case seg == ".." || strings.IndexFunc(seg, unicode.IsControl) >= 0:
			return "", ErrSubpathInvalid
		}
		segs = append(segs, seg)
	}
	return strings.Join(segs, "/"), nil
}

// NewEntryPath es CleanSubpath con el último segmento saneado: es el
// nombre que se va a crear (carpeta nueva o destino de un renombrado).
func NewEntryPath(raw string) (string, error) {
	p, err := CleanSubpath(raw)
	if err != nil || p == "" {
		return p, err
	}
	dir, name := "", p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		dir, name = p[:i+1], p[i+1:]
	}
	if name = SanitizeFilename(name); name == "" {
		return "", ErrSubpathInvalid
	}
	return dir + name, nil
}

// ResolveSubpath devuelve la ruta absoluta de subpath dentro de
// libraryRoot, comprobando que no se sale de ella.
func ResolveSubpath(libraryRoot, subpath string) (string, error) {
	clean, err := CleanSubpath(subpath)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(libraryRoot)
	if err != nil {
		return "", err
	}
	full := filepath.Join(abs, filepath.FromSlash(clean))
	if rel, err := filepath.Rel(abs, full); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrSubpathInvalid
	}
	return full, nil
}
