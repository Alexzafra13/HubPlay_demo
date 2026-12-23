package torrentstream

import (
	"hubplay/internal/diskutil"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/storage"
)

// Dónde baja cada torrent. El scratch (/cache/torrent) suele estar en el
// disco del sistema: con 27 GB libres se ocultaban 70 fuentes de una
// película y una descarga de 15 GB ocupaba el doble (scratch + copia). Una
// descarga baja en el disco de su biblioteca y luego solo se mueve; al ver
// uno que no cabe en el scratch, se usa la biblioteca con más sitio.

// spareDirName: la carpeta oculta en cada biblioteca (el escáner no entra
// en las que empiezan por punto).
const spareDirName = ".hubplay-torrent"

// SpareDir: la carpeta de scratch dentro de una biblioteca; "" si no se
// puede escribir en ella (muchas se montan de solo lectura).
func SpareDir(libraryRoot string) string {
	dir := filepath.Join(libraryRoot, spareDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return ""
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return dir
}

// pickDir: dónde bajar size bytes. "" es el scratch de siempre. Con size
// desconocido, o si cabe, el scratch; si no, la carpeta de reserva con más
// sitio donde quepa; si no cabe en ninguna, el scratch (y fallará el
// chequeo de espacio con su motivo).
func (m *Manager) pickDir(size int64) string {
	if size <= 0 || m.opts.SpareDirs == nil {
		return ""
	}
	if free, err := freeDisk(filepath.Join(m.opts.DataDir, ".")); err != nil || size+diskMargin <= int64(free) {
		return ""
	}
	best, bestFree := "", int64(0)
	for _, d := range m.opts.SpareDirs() {
		free, err := freeDisk(d)
		if err == nil && int64(free) > bestFree && size+diskMargin <= int64(free) {
			best, bestFree = d, int64(free)
		}
	}
	return best
}

// FreeSpace: los bytes libres donde puede bajar un torrent (el mayor del
// scratch y las carpetas de reserva): con esto se decide qué fuentes caben.
func (m *Manager) FreeSpace() (int64, error) {
	free, err := freeDisk(filepath.Join(m.opts.DataDir, "."))
	best := int64(free)
	if m.opts.SpareDirs != nil {
		for _, d := range m.opts.SpareDirs() {
			if f, e := freeDisk(d); e == nil && int64(f) > best {
				best, err = int64(f), nil
			}
		}
	}
	return best, err
}

// staleAfter: lo que se deja en una carpeta de reserva antes de darlo por
// resto: una descarga que falló al pasar a la biblioteca se puede
// reintentar también tras un reinicio.
const staleAfter = 24 * time.Hour

// rootOfTorrent: dónde están los datos de t.
func (m *Manager) rootOfTorrent(t *torrent.Torrent) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rootOf(t.InfoHash().HexString())
}

// prepareDir: al usar por primera vez una carpeta (de este proceso) se
// borran los restos de hace más de un día.
func (m *Manager) prepareDir(dir string) {
	m.mu.Lock()
	done := m.purged[dir]
	m.purged[dir] = true
	m.mu.Unlock()
	if !done {
		if n := purgeOlder(dir, m.now().Add(-staleAfter)); n > 0 {
			m.logger.Info("torrentstream: restos de antes borrados", "dir", dir, "entradas", n)
		}
	}
}

// fileStorage: el almacenamiento de un torrent en dir, con lo bajado en
// memoria (sin base de datos en la carpeta de la biblioteca).
func fileStorage(dir string) storage.ClientImplCloser {
	return storage.NewFileOpts(storage.NewFileClientOpts{
		ClientBaseDir:   dir,
		PieceCompletion: storage.NewMapPieceCompletion(),
	})
}

// rootOf: dónde están los datos de un torrent (su carpeta o el scratch).
// Con m.mu tomado.
func (m *Manager) rootOf(ih string) string {
	if d := m.dirs[ih]; d != "" {
		return d
	}
	return m.opts.DataDir
}

// sessionIdleForEviction: una sesión sin lecturas en este rato no la está
// viendo nadie (al reproducir se lee sin parar; en pausa, el búfer del
// navegador aguanta poco más).
const sessionIdleForEviction = 90 * time.Second

// evictForRoom: con el cupo lleno, cierra la sesión más vieja que nadie
// está viendo. Antes, las fuentes que se probaban y descartaban llenaban
// el cupo 5 min y la siguiente película fallaba con todas sus fuentes.
func (m *Manager) evictForRoom() {
	m.mu.Lock()
	if len(m.sessions) < m.opts.MaxSessions {
		m.mu.Unlock()
		return
	}
	now := m.now()
	var victim *Session
	for _, s := range m.sessions {
		if s.idle(now, sessionIdleForEviction) && (victim == nil || s.lastTouchUnixNano.Load() < victim.lastTouchUnixNano.Load()) {
			victim = s
		}
	}
	if victim != nil {
		m.forgetLocked(victim)
	}
	m.mu.Unlock()
	if victim != nil {
		m.release(victim.torrent)
		m.logger.Info("torrentstream: sesión cerrada para hacer sitio", "infohash", victim.infoHash)
	}
}

// forgetLocked: quita la sesión de los mapas. Con m.mu tomado.
func (m *Manager) forgetLocked(s *Session) {
	for k, v := range m.sessions {
		if v == s {
			delete(m.sessions, k)
		}
	}
	for src, v := range m.bySrc {
		if v == s {
			delete(m.bySrc, src)
		}
	}
}

// CloseInfoHash cierra ya las sesiones de ese torrent (una fuente que se
// descartó, o el reproductor que se cerró): no esperan 5 min ocupando el
// cupo. Una descarga del mismo torrent sigue: tiene su propio holder.
func (m *Manager) CloseInfoHash(ih string) {
	m.mu.Lock()
	var closed []*Session
	for _, s := range m.sessions {
		if s.infoHash == ih {
			closed = append(closed, s)
		}
	}
	for _, s := range closed {
		m.forgetLocked(s)
	}
	m.mu.Unlock()
	for _, s := range closed {
		m.release(s.torrent)
	}
	if len(closed) > 0 {
		m.logger.Info("torrentstream: sesión cerrada", "infohash", ih, "sesiones", len(closed))
	}
}

// lastWrite: lo último que se escribió dentro de p. La fecha de la carpeta
// no vale: es de cuando empezó, y una descarga larga parecía un resto.
func lastWrite(p string) time.Time {
	var last time.Time
	_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // lo que no se puede leer no cuenta
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
		return nil
	})
	return last
}

// purgeOlder borra lo de dir que no se tocó desde before.
func purgeOlder(dir string, before time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if p := filepath.Join(dir, e.Name()); lastWrite(p).Before(before) {
			if os.RemoveAll(p) == nil {
				n++
			}
		}
	}
	return n
}

// diskMargin: lo que se deja libre en el disco del scratch al empezar una
// sesión; la base de datos y las cachés suelen estar en el mismo.
const diskMargin = 2 << 30

// freeDisk: los bytes libres en el scratch (seam de tests).
var freeDisk = diskutil.FreeBytes

// scratchPathIn devuelve la ruta en disco de los datos de un torrent bajo
// dataDir, o "" si no puede determinarla con seguridad. anacrolix
// escribe en dataDir/<name> tanto para torrents de un fichero como de varios,
// así que ese es el nodo a borrar. El guard impide jamás devolver el propio
// DataDir o escapar de él (evita un RemoveAll catastrófico).
func scratchPathIn(dataDir, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	root := filepath.Clean(dataDir)
	p := filepath.Clean(filepath.Join(root, name))
	if p == root || !strings.HasPrefix(p, root+string(os.PathSeparator)) {
		return ""
	}
	return p
}

func purgeScratch(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.Name() == "transcode" {
			continue
		}
		if os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
			n++
		}
	}
	return n
}
