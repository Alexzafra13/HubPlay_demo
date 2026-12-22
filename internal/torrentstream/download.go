package torrentstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/google/uuid"
)

// DownloadEventSink recibe el snapshot de un job cada vez que cambia, para
// que un transporte (SSE) lo empuje al cliente. Es opcional: nil desactiva
// el push y el front cae al fetch puntual. Interfaz local (sink pattern)
// para no importar el paquete event desde el motor — misma regla anti-ciclo
// que usa observability en stream/iptv.
type DownloadEventSink interface {
	PublishDownload(job DownloadJob)
}

// DownloadStatus is the lifecycle of a download-to-library job.
type DownloadStatus string

const (
	DownloadQueued      DownloadStatus = "queued"
	DownloadDownloading DownloadStatus = "downloading"
	DownloadCopying     DownloadStatus = "copying"
	DownloadCompleted   DownloadStatus = "completed"
	DownloadFailed      DownloadStatus = "failed"
)

// DownloadJob is a snapshot of one download (safe to serialise to the API).
// Dest es ruta del filesystem del servidor: no se expone al cliente (json:"-").
type DownloadJob struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Dest       string         `json:"-"`
	Status     DownloadStatus `json:"status"`
	BytesDone  int64          `json:"bytes_done"`
	BytesTotal int64          `json:"bytes_total"`
	Error      string         `json:"error,omitempty"`
	// Retryable: falló y se puede reintentar (lo bajado sigue en disco).
	Retryable bool `json:"retryable,omitempty"`
	DownloadInfo
}

// DownloadInfo: lo que enseña la lista de descargas (póster, título,
// episodio y adónde lleva al pulsarla). Lo pone quien la lanza.
type DownloadInfo struct {
	Title     string `json:"title,omitempty"`
	Subtitle  string `json:"subtitle,omitempty"` // "T1 · E2", el año…
	PosterURL string `json:"poster_url,omitempty"`
	Link      string `json:"link,omitempty"` // ruta de la web
}

// isActiveDownload indica un job en vuelo (todavía consume el src/scratch).
func isActiveDownload(s DownloadStatus) bool {
	return s == DownloadQueued || s == DownloadDownloading || s == DownloadCopying
}

// downloadJob is the internal, mutable record. Además del snapshot público
// guarda el src (de-dup), el infohash (sólo cuando resuelve metadata) y el
// instante en que alcanzó estado terminal (para el prune del reaper).
type downloadJob struct {
	mu       sync.Mutex
	snap     DownloadJob
	src      string
	infoHash string
	fileKey  string // FileSpec.alias(): dos episodios del mismo pack son dos jobs
	finished time.Time
	// Para reintentar una que falló al pasarla a la biblioteca (lo bajado
	// se queda en su carpeta): el magnet, el destino y el aviso al acabar.
	uri    string
	ft     *FileTarget
	onDone func(error)
	seq    int
	turn   chan struct{} // cerrado: le toca bajar
	// resumed: viene de antes de un reinicio.
	resumed bool
	// leftover: lo bajado que se quedó en disco al fallar.
	leftover string
	// reserved: su espacio ya se comprobó y cuenta para las siguientes
	// (con Manager.mu).
	reserved bool

	// ctx/cancel: contexto propio del job (hijo de Manager.dlCtx) para que
	// RemoveDownload pueda cancelar uno solo. canceled marca que lo quitó el
	// admin: ya no está en el listado, así que no se publica más por SSE (si
	// no, el panel lo volvería a pintar como "Error").
	ctx      context.Context
	cancel   context.CancelFunc
	canceled bool
}

func (j *downloadJob) markCanceled() {
	j.mu.Lock()
	j.canceled = true
	j.mu.Unlock()
}

func (j *downloadJob) isCanceled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.canceled
}

func (j *downloadJob) set(fn func(*DownloadJob)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	fn(&j.snap)
}

func (j *downloadJob) get() DownloadJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snap
}

// terminalSince devuelve el estado actual y, si es terminal, cuándo lo
// alcanzó (cero si sigue activo). Lo usa el prune.
func (j *downloadJob) terminalSince() (DownloadStatus, time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snap.Status, j.finished
}

// StartDownload fully downloads src (magnet or http .torrent) and copies its
// files into destDir, then calls onDone. It returns immediately with a
// queued job; progress is observed via Downloads(). The download runs on the
// manager's background context (it survives the originating HTTP request and
// is cancelled on Close).
//
// De-dup: si ya hay un job activo para el mismo src, devuelve ese en vez de
// lanzar otra goroutine — dos descargas del mismo torrent competirían por los
// mismos ficheros de scratch y gastarían ancho de banda doble. Un src
// distinto del mismo contenido (magnet vs .torrent) solo se detecta al
// conocer el infohash: ese segundo job falla con ErrDuplicateDownload (ver
// claimDownload).
func (m *Manager) StartDownload(src, destDir string, onDone func(error)) DownloadJob {
	m.mu.Lock()
	for _, j := range m.downloads {
		if j.src == src {
			if s := j.get(); isActiveDownload(s.Status) {
				m.mu.Unlock()
				return s
			}
		}
	}
	ctx, cancel := context.WithCancel(m.dlCtx)
	j := &downloadJob{src: src, ctx: ctx, cancel: cancel, snap: DownloadJob{
		ID:     uuid.NewString(),
		Dest:   destDir,
		Status: DownloadQueued,
	}}
	m.downloads[j.snap.ID] = j
	m.enqueueLocked(j)
	m.mu.Unlock()

	m.publishDownload(j)
	go m.runDownload(j, src, destDir, onDone, nil)
	return j.get()
}

// FileTarget: bajar solo un fichero del torrent (el episodio de un pack, la
// película) y dejarlo en Dest, ruta sin extensión: la pone el fichero. Al
// acabar no queda nada más (ni el torrent ni el resto del pack).
type FileTarget struct {
	Spec FileSpec
	Dest string
	// ScratchDir: dónde bajan las piezas (en el disco de Dest: al acabar
	// solo se mueve); "" = el scratch.
	ScratchDir string
	// Info: lo que enseña la lista de descargas.
	Info DownloadInfo
	// LibraryID: la biblioteca de Dest (ver Options.Downloaded).
	LibraryID string
}

// StartFileDownload: como StartDownload, con un solo fichero y su nombre en
// la biblioteca (descargar desde una fuente de un add-on).
func (m *Manager) StartFileDownload(src string, ft FileTarget, onDone func(error)) DownloadJob {
	job := m.startFile(src, ft, onDone, false)
	m.saveDownloads()
	return job
}

func (m *Manager) startFile(src string, ft FileTarget, onDone func(error), resumed bool) DownloadJob {
	key := src + ft.Spec.alias()
	m.mu.Lock()
	for _, j := range m.downloads {
		if j.src == key {
			if s := j.get(); isActiveDownload(s.Status) {
				m.mu.Unlock()
				return s
			}
		}
	}
	ctx, cancel := context.WithCancel(m.dlCtx)
	j := &downloadJob{src: key, fileKey: ft.Spec.alias(), uri: src, ft: &ft, onDone: onDone, seq: m.dlSeq, resumed: resumed, ctx: ctx, cancel: cancel, snap: DownloadJob{
		ID:           uuid.NewString(),
		Name:         filepath.Base(ft.Dest),
		Dest:         ft.Dest,
		Status:       DownloadQueued,
		DownloadInfo: ft.Info,
	}}
	m.dlSeq++
	m.downloads[j.snap.ID] = j
	m.enqueueLocked(j)
	m.mu.Unlock()

	m.publishDownload(j)
	go m.runDownload(j, src, "", onDone, &ft)
	return j.get()
}

// Downloads returns a snapshot of every known download job.
func (m *Manager) Downloads() []DownloadJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]DownloadJob, 0, len(m.downloads))
	for _, j := range m.downloads {
		out = append(out, j.get())
	}
	return out
}

// publishDownload empuja el snapshot del job al sink (SSE), si lo hay. Un
// job cancelado ya salió del listado: no se vuelve a anunciar.
func (m *Manager) publishDownload(j *downloadJob) {
	if m.sink == nil || j.isCanceled() {
		return
	}
	m.sink.PublishDownload(j.get())
}

// claimDownload registra el job como holder del torrent y fija su infohash,
// salvo que otro job ACTIVO ya tenga ese infohash (T-8): entonces devuelve
// el id de ese job y no registra nada. Todo bajo m.mu para que dos jobs del
// mismo contenido no puedan colarse a la vez.
func (m *Manager) claimDownload(j *downloadJob, ih string) (dupOf string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, other := range m.downloads {
		if other == j {
			continue
		}
		other.mu.Lock()
		same := other.infoHash == ih && other.fileKey == j.fileKey && isActiveDownload(other.snap.Status)
		other.mu.Unlock()
		if same {
			return id
		}
	}
	m.holders[ih]++
	j.mu.Lock()
	j.infoHash = ih
	j.mu.Unlock()
	return ""
}

// downloadErr traduce la cancelación del ctx del job a su causa: el admin
// lo canceló, o el manager se está cerrando.
func (m *Manager) downloadErr(j *downloadJob) error {
	if m.dlCtx.Err() == nil && j.isCanceled() {
		return ErrDownloadCanceled
	}
	return j.ctx.Err()
}

func (m *Manager) runDownload(j *downloadJob, src, destDir string, onDone func(error), ft *FileTarget) {
	var t *torrent.Torrent
	defer j.cancel() // libera el ctx hijo en cualquier salida

	// finish marca el estado terminal, suelta la referencia al torrent
	// (refcount: drop + limpieza de scratch sólo cuando es el último holder,
	// para no tirar una sesión de streaming del mismo infohash), empuja el
	// snapshot final por SSE y avisa al caller.
	// keep: lo bajado se queda en disco (falló al pasarlo a la biblioteca:
	// se puede reintentar sin volver a bajar 12 GB).
	keep := false
	finish := func(status DownloadStatus, derr error) {
		j.set(func(s *DownloadJob) {
			s.Status = status
			if derr != nil {
				s.Error = derr.Error()
			}
			s.Retryable = keep
		})
		if keep {
			j.mu.Lock()
			j.leftover = scratchPathIn(m.rootOfTorrent(t), t.Name())
			j.mu.Unlock()
		}
		j.mu.Lock()
		j.finished = m.now()
		j.mu.Unlock()
		if t != nil {
			m.drop(t, keep)
		}
		m.publishDownload(j)
		if ft != nil {
			m.saveDownloads()
		}
		if onDone != nil {
			onDone(derr)
		}
	}
	fail := func(err error) {
		if errors.Is(err, ErrDownloadCanceled) {
			m.logger.Info("torrentstream: download canceled", "src", src)
		} else {
			m.logger.Warn("torrentstream: download failed", "src", src, "error", err)
		}
		finish(DownloadFailed, err)
	}

	// Cola: como mucho MaxDownloads a la vez (sigue "queued" mientras).
	defer m.leaveQueue(j)
	select {
	case <-j.turn:
	case <-j.ctx.Done():
		fail(m.downloadErr(j))
		return
	}

	dir := ""
	if ft != nil {
		dir = ft.ScratchDir
	}
	added, err := m.addTorrentIn(src, dir)
	if err != nil {
		fail(err) // t == nil: nada que soltar
		return
	}
	// El infohash de un magnet/torrent se conoce ya tras addTorrent (antes
	// de la metadata). Lo registramos como holder de inmediato para que un
	// reap concurrente no nos lo quite — salvo que sea un duplicado.
	if dup := m.claimDownload(j, added.InfoHash().HexString()); dup != "" {
		// No somos holder: t se queda nil para no soltar el torrent (lo
		// comparte el job original).
		fail(fmt.Errorf("%w (job %s)", ErrDuplicateDownload, dup))
		return
	}
	t = added
	if j.ctx.Err() != nil { // cancelado mientras se añadía el torrent
		fail(m.downloadErr(j))
		return
	}

	wait := m.opts.MetadataTimeout
	if j.resumed {
		wait = max(wait, resumeMetadataWait)
	}
	select {
	case <-t.GotInfo():
	case <-j.ctx.Done():
		fail(m.downloadErr(j))
		return
	case <-time.After(wait):
		fail(ErrMetadataTimeout)
		return
	}

	total := t.Length()
	name := t.Name()
	// done/missing: del torrent entero o solo del fichero pedido.
	done, missing := t.BytesCompleted, t.BytesMissing
	var file *torrent.File
	dest := destDir
	if ft != nil {
		file, _ = ft.Spec.pick(t)
		if file == nil {
			fail(ErrNoFiles)
			return
		}
		total, name = file.Length(), filepath.Base(ft.Dest)
		done = file.BytesCompleted
		missing = func() int64 { return file.Length() - file.BytesCompleted() }
		// Antes de bajar 12 GB, no después.
		dest = ft.Dest + strings.ToLower(filepath.Ext(file.Path()))
		if _, err := os.Stat(dest); err == nil {
			fail(fmt.Errorf("%w: %s", ErrExists, filepath.Base(dest)))
			return
		}
	}
	if total <= 0 {
		fail(ErrNoFiles)
		return
	}
	j.set(func(s *DownloadJob) {
		s.Name = name
		s.Status = DownloadDownloading
		s.BytesTotal = total
	})
	m.publishDownload(j)
	if file != nil {
		// Reintento: lo que ya estaba bajado en su carpeta se comprueba en
		// vez de volver a bajarlo.
		if onDisk(m.rootOfTorrent(t), file.Path()) {
			_ = t.VerifyDataContext(j.ctx)
		}
		if err := m.reserveSpace(j, missing()); err != nil {
			fail(err)
			return
		}
		file.Download()
	} else {
		t.DownloadAll()
	}

	tick := time.NewTicker(m.downloadTick)
	defer tick.Stop()
	lastDone, lastProgress := int64(-1), m.now()
	for {
		select {
		case <-j.ctx.Done():
			fail(m.downloadErr(j))
			return
		case <-tick.C:
			done := done()
			j.set(func(s *DownloadJob) { s.BytesDone = done })
			m.publishDownload(j)
			if missing() == 0 {
				goto complete
			}
			// T-9: un swarm muerto no avanza nunca; sin este corte el job
			// retenía goroutine, holder y scratch indefinidamente.
			now := m.now()
			if done != lastDone {
				lastDone, lastProgress = done, now
			} else if now.Sub(lastProgress) > m.opts.DownloadStallTimeout {
				fail(fmt.Errorf("%w for %s", ErrDownloadStalled, m.opts.DownloadStallTimeout))
				return
			}
		}
	}

complete:
	j.set(func(s *DownloadJob) { s.Status = DownloadCopying })
	m.publishDownload(j)
	if ft != nil {
		m.mu.Lock()
		root := m.rootOf(t.InfoHash().HexString())
		m.mu.Unlock()
		err = copyOne(root, file.Path(), dest, file.Length())
		keep = err != nil && !errors.Is(err, ErrExists)
	} else {
		err = copyFiles(m.opts.DataDir, selectDownloadFiles(t), destDir)
	}
	if err != nil {
		fail(fmt.Errorf("copy to library: %w", err))
		return
	}
	j.set(func(s *DownloadJob) { s.BytesDone = total })
	m.logger.Info("torrentstream: download completed", "name", name, "dest", dest)
	finish(DownloadCompleted, nil)
}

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

// RetryDownload vuelve a lanzar una descarga a la biblioteca que falló:
// lo ya bajado se comprueba y no se baja otra vez.
func (m *Manager) RetryDownload(id string) (DownloadJob, error) {
	m.mu.Lock()
	j, ok := m.downloads[id]
	m.mu.Unlock()
	if !ok {
		return DownloadJob{}, ErrNoDownload
	}
	snap := j.get()
	if snap.Status != DownloadFailed || j.ft == nil {
		return DownloadJob{}, ErrNotRetryable
	}
	m.mu.Lock()
	delete(m.downloads, id)
	m.mu.Unlock()
	return m.StartFileDownload(j.uri, *j.ft, j.onDone), nil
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
