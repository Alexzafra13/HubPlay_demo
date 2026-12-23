package torrentstream

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anacrolix/torrent"
)

// copyFiles copies each relative path from the scratch dataDir into destDir,
// preserving the torrent's folder structure (so a movie's own folder lands
// inside destDir). Copy (not rename) because the scratch and the library are
// usually different mounts.
func copyFiles(dataDir string, paths []string, destDir string) error {
	for _, rel := range paths {
		// Las rutas vienen del metainfo del torrent (no del operador):
		// un ".." o una ruta absoluta no puede sacar la copia de destDir
		// ni la lectura de dataDir. anacrolix ya rechaza escapes en el
		// scratch, pero la escritura en la biblioteca es NUESTRA frontera.
		src, err := containedPath(dataDir, rel)
		if err != nil {
			return err
		}
		dst, err := containedPath(destDir, rel)
		if err != nil {
			return err
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// copyOne lleva un fichero del scratch a dst (lo decide quien descarga, no
// el torrent). En el mismo disco se mueve (instantáneo, sin ocupar el
// doble); si no, se copia a dst.part y se renombra: el escáner no ve un
// fichero a medias. Uno que ya existe no se pisa. Las carpetas de dst se
// crean ya con el fichero en mano y, si algo falla, se quitan las que
// queden vacías.
func copyOne(dataDir, rel, dst string, size int64) error {
	src, err := containedPath(dataDir, rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(src); err != nil {
		// anacrolix no siempre llega a quitarle el ".part" (en un pack, la
		// última pieza es también del siguiente fichero): completo, vale.
		fi, perr := os.Stat(src + ".part")
		if perr != nil || fi.Size() != size {
			return fmt.Errorf("%w: %s", ErrNotOnDisk, rel)
		}
		src += ".part"
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%w: %s", ErrExists, filepath.Base(dst))
	}
	made, err := mkdirs(filepath.Dir(dst))
	if err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	part := dst + ".part"
	err = copyFile(src, part)
	if err == nil {
		err = os.Rename(part, dst)
	}
	if err != nil {
		_ = os.Remove(part)
		removeEmpty(made)
	}
	return err
}

// mkdirs crea dir y devuelve las carpetas que no existían (de dentro afuera).
func mkdirs(dir string) ([]string, error) {
	var made []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil || filepath.Dir(d) == d {
			break
		}
		made = append(made, d)
	}
	return made, os.MkdirAll(dir, 0o755)
}

// removeEmpty quita las carpetas creadas que siguen vacías (os.Remove no
// borra una con algo dentro).
func removeEmpty(dirs []string) {
	for _, d := range dirs {
		_ = os.Remove(d)
	}
}

// onDisk: está el fichero (o su .part) en la carpeta del torrent.
func onDisk(root, rel string) bool {
	p, err := containedPath(root, rel)
	if err != nil {
		return false
	}
	if _, err := os.Stat(p); err == nil {
		return true
	}
	_, err = os.Stat(p + ".part")
	return err == nil
}

// containedPath resuelve root/rel y garantiza que el resultado queda
// estrictamente dentro de root (ni root mismo ni fuera de él).
func containedPath(root, rel string) (string, error) {
	cleanRoot := filepath.Clean(root)
	p := filepath.Clean(filepath.Join(cleanRoot, rel))
	if p == cleanRoot || !strings.HasPrefix(p, cleanRoot+string(os.PathSeparator)) {
		return "", fmt.Errorf("torrentstream: path %q escapes %q", rel, root)
	}
	return p, nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src) //nolint:gosec // paths derived from torrent metadata under our scratch dir
	if err != nil {
		return err
	}
	defer in.Close()           //nolint:errcheck
	out, err := os.Create(dst) //nolint:gosec // dst under the operator's library dir
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck
		return err
	}
	return out.Close()
}

// videoExts / subtitleExts son los ficheros que vale la pena bajar a la
// biblioteca. El resto (.nfo, .txt, .jpg, .exe, "RARBG.txt"…) sólo ensucia
// y el scanner podría indexar basura. Mantenemos los subtítulos sidecar
// porque el scanner los engancha como pistas externas del vídeo.
var videoExts = map[string]bool{
	".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true,
	".wmv": true, ".flv": true, ".webm": true, ".ts": true, ".m2ts": true,
	".mpg": true, ".mpeg": true,
}

var subtitleExts = map[string]bool{
	".srt": true, ".ass": true, ".ssa": true, ".sub": true, ".vtt": true, ".idx": true,
}

// sampleRe: "sample" como palabra suelta ("Sample/", "-sample.mkv"), no
// dentro de otra ("The.Sampler", que es un título).
var sampleRe = regexp.MustCompile(`(?i)(^|[^a-z])sample($|[^a-z])`)

// isSamplePath descarta los típicos "sample" (clip de 30s que viene aparte)
// para que no acabe indexado como si fuera la película.
func isSamplePath(p string) bool {
	return sampleRe.MatchString(p)
}

// torrentFile es el par (ruta, tamaño) que necesita el selector — extraído
// de *torrent.Torrent para poder testear selectFiles sin un cliente real.
type torrentFile struct {
	path   string
	length int64
}

// selectDownloadFiles elige qué ficheros del torrent copiar a la biblioteca.
func selectDownloadFiles(t *torrent.Torrent) []string {
	files := make([]torrentFile, 0, len(t.Files()))
	for _, f := range t.Files() {
		files = append(files, torrentFile{path: f.Path(), length: f.Length()})
	}
	return selectFiles(files)
}

// selectFiles se queda con los vídeos (todos: un pack de temporada trae varios
// episodios) y sus subtítulos sidecar, descartando samples y basura. Si no
// reconoce ningún vídeo cae al fichero más grande, para no copiar nada vacío.
func selectFiles(files []torrentFile) []string {
	var keep []string
	hasVideo := false
	var largest torrentFile
	for _, f := range files {
		if f.length > largest.length {
			largest = f
		}
		if isSamplePath(f.path) {
			continue
		}
		switch ext := strings.ToLower(filepath.Ext(f.path)); {
		case videoExts[ext]:
			keep = append(keep, f.path)
			hasVideo = true
		case subtitleExts[ext]:
			keep = append(keep, f.path)
		}
	}
	if hasVideo {
		return keep
	}
	if largest.path != "" {
		return []string{largest.path}
	}
	return nil
}
