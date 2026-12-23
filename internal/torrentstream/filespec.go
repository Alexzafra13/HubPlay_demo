package torrentstream

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anacrolix/torrent"
)

// FileSpec: qué fichero ver de un torrent con varios (un pack de
// temporada trae todos los episodios). Name, el que da el add-on, manda:
// no depende de cómo cuente cada uno los ficheros. Si no casa, Index; sin
// ninguno de los dos, el mayor.
type FileSpec struct {
	Index int // -1: sin índice
	Name  string
	// SizeHint: bytes que dice la fuente (antes de los metadatos); con él
	// se elige un disco donde quepa. 0: no se sabe.
	SizeHint int64
}

func (f FileSpec) alias() string {
	if f.Index < 0 && f.Name == "" {
		return ""
	}
	return "#" + strconv.Itoa(f.Index) + "/" + f.Name
}

// pick: el fichero pedido y su posición en el torrent.
func (f FileSpec) pick(t *torrent.Torrent) (*torrent.File, int) {
	files := t.Files()
	if f.Name != "" {
		for i, file := range files {
			if strings.EqualFold(path.Base(file.DisplayPath()), f.Name) {
				return file, i
			}
		}
	}
	if f.Index >= 0 && f.Index < len(files) {
		return files[f.Index], f.Index
	}
	best := -1
	for i, file := range files {
		if best < 0 || file.Length() > files[best].Length() {
			best = i
		}
	}
	if best < 0 {
		return nil, -1
	}
	return files[best], best
}

// guessContentType maps a filename to a Content-Type for the <video> tag.
// Browsers can play mp4/webm natively; mkv/avi/ts would want a remux step
// (future work, reusing the IPTV ffmpeg path) — we still label them so a
// direct download / VLC works.
func guessContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".ts":
		return "video/mp2t"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	default:
		return "application/octet-stream"
	}
}
