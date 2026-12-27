package torrentstream

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/anacrolix/torrent"
)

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
		ID:     uuid.NewV4().String(),
		Dest:   destDir,
		Status: DownloadQueued,
	}}
	m.downloads[j.snap.ID] = j
	m.enqueueLocked(j)
	m.mu.Unlock()

	m.publishDownload(j)
	// La copia, antes de lanzarla: después ya puede estar bajando.
	snap := j.get()
	go m.runDownload(j, src, destDir, onDone, nil)
	return snap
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
		ID:           uuid.NewV4().String(),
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
	snap := j.get()
	go m.runDownload(j, src, "", onDone, &ft)
	return snap
}

// runDownload lleva una descarga de la cola a la biblioteca y publica cómo
// acabó.
func (m *Manager) runDownload(j *downloadJob, src, destDir string, onDone func(error), ft *FileTarget) {
	defer j.cancel() // libera el ctx hijo en cualquier salida
	defer m.leaveQueue(j)

	t, keep, err := m.download(j, src, destDir, ft)
	status := DownloadCompleted
	switch {
	case errors.Is(err, ErrDownloadCanceled):
		status = DownloadFailed
		m.logger.Info("torrentstream: download canceled", "src", src)
	case err != nil:
		status = DownloadFailed
		m.logger.Warn("torrentstream: download failed", "src", src, "error", err)
	}

	msg := ""
	if err != nil {
		msg = err.Error()
	}
	leftover := ""
	if keep {
		leftover = m.dataDir(t)
	}
	j.mu.Lock()
	j.snap.Status, j.snap.Error, j.snap.Retryable = status, msg, keep
	j.snap.Stalled = errors.Is(err, ErrDownloadStalled) || errors.Is(err, ErrMetadataTimeout)
	j.leftover, j.finished = leftover, m.now()
	j.mu.Unlock()
	// Solo borra el scratch si es el último que usa el torrent: puede estar
	// viéndose.
	m.drop(t, keep)
	m.publishDownload(j)
	if ft != nil {
		m.saveDownloads()
	}
	if onDone != nil {
		onDone(err)
	}
}

// download hace el trabajo. t es el torrent que hay que soltar (nil si no
// llegó a ser de este job) y keep, que lo bajado se quede en disco: falló al
// pasarlo a la biblioteca y se reintenta sin volver a bajar 12 GB.
func (m *Manager) download(j *downloadJob, src, destDir string, ft *FileTarget) (t *torrent.Torrent, keep bool, err error) {
	// Cola: como mucho MaxDownloads a la vez (sigue "queued" mientras).
	select {
	case <-j.turn:
	case <-j.ctx.Done():
		return nil, false, m.downloadErr(j)
	}

	dir := ""
	if ft != nil {
		dir = ft.ScratchDir
	}
	added, err := m.addTorrentIn(src, dir)
	if err != nil {
		return nil, false, err
	}
	// El infohash se conoce ya, antes que los metadatos: se registra como
	// holder de inmediato para que un reap concurrente no lo quite. Un
	// duplicado no es holder: el torrent es del job original.
	if dup := m.claimDownload(j, added.InfoHash().HexString()); dup != "" {
		return nil, false, fmt.Errorf("%w (job %s)", ErrDuplicateDownload, dup)
	}
	t = added
	if err := m.awaitInfo(j, t); err != nil {
		return t, false, err
	}
	want, err := wantedFrom(t, destDir, ft)
	if err != nil {
		return t, false, err
	}
	j.set(func(s *DownloadJob) {
		s.Name, s.Status, s.BytesTotal = want.name, DownloadDownloading, want.total
	})
	m.publishDownload(j)
	if err := m.startPieces(j, t, want); err != nil {
		return t, false, err
	}
	if err := m.awaitPieces(j, want); err != nil {
		return t, false, err
	}

	j.set(func(s *DownloadJob) { s.Status = DownloadCopying })
	m.publishDownload(j)
	if want.file != nil {
		err = copyOne(m.dataDir(t), want.file.Path(), want.dest, want.total)
		keep = err != nil && !errors.Is(err, ErrExists)
	} else {
		err = copyFiles(m.dataDir(t), selectDownloadFiles(t), want.dest)
	}
	if err != nil {
		return t, keep, fmt.Errorf("copy to library: %w", err)
	}
	j.set(func(s *DownloadJob) { s.BytesDone = want.total })
	m.logger.Info("torrentstream: download completed", "name", want.name, "dest", want.dest)
	return t, false, nil
}

// awaitInfo espera los metadatos del torrent.
func (m *Manager) awaitInfo(j *downloadJob, t *torrent.Torrent) error {
	if j.ctx.Err() != nil { // cancelado mientras se añadía el torrent
		return m.downloadErr(j)
	}
	wait := m.opts.MetadataTimeout
	if j.resumed {
		wait = max(wait, resumeMetadataWait)
	}
	select {
	case <-t.GotInfo():
		return nil
	case <-j.ctx.Done():
		return m.downloadErr(j)
	case <-time.After(wait):
		return ErrMetadataTimeout
	}
}

// wanted: lo que se baja, el torrent entero o un solo fichero (file).
type wanted struct {
	file          *torrent.File
	name, dest    string
	total         int64
	done, missing func() int64
}

func wantedFrom(t *torrent.Torrent, destDir string, ft *FileTarget) (wanted, error) {
	w := wanted{name: t.Name(), dest: destDir, total: t.Length(), done: t.BytesCompleted, missing: t.BytesMissing}
	if ft != nil {
		file, _ := ft.Spec.pick(t)
		if file == nil {
			return w, ErrNoFiles
		}
		w = wanted{
			file: file, name: filepath.Base(ft.Dest), total: file.Length(),
			dest:    ft.Dest + strings.ToLower(filepath.Ext(file.Path())),
			done:    file.BytesCompleted,
			missing: func() int64 { return file.Length() - file.BytesCompleted() },
		}
		// Antes de bajar 12 GB, no después.
		if _, err := os.Stat(w.dest); err == nil {
			return w, fmt.Errorf("%w: %s", ErrExists, filepath.Base(w.dest))
		}
	}
	if w.total <= 0 {
		return w, ErrNoFiles
	}
	return w, nil
}

// startPieces pide las piezas. En un reintento, lo que ya estaba bajado se
// comprueba en vez de volver a bajarlo.
func (m *Manager) startPieces(j *downloadJob, t *torrent.Torrent, w wanted) error {
	if w.file == nil {
		t.DownloadAll()
		return nil
	}
	if onDisk(m.dataDir(t), w.file.Path()) {
		_ = t.VerifyDataContext(j.ctx)
	}
	if err := m.reserveSpace(j, w.missing()); err != nil {
		return err
	}
	w.file.Download()
	return nil
}

// stalledAfter: sin nada nuevo en este rato, se avisa; se sigue esperando
// hasta DownloadStallTimeout por si vuelve alguien.
const stalledAfter = 2 * time.Minute

// awaitPieces publica el avance hasta tenerlo todo. Un swarm muerto no
// avanza nunca: sin el corte, el job retenía su goroutine, el torrent y el
// scratch para siempre (T-9).
func (m *Manager) awaitPieces(j *downloadJob, w wanted) error {
	tick := time.NewTicker(m.downloadTick)
	defer tick.Stop()
	lastDone, lastProgress := int64(-1), m.now()
	for {
		select {
		case <-j.ctx.Done():
			return m.downloadErr(j)
		case <-tick.C:
		}
		done, now := w.done(), m.now()
		if done != lastDone {
			lastDone, lastProgress = done, now
		}
		j.set(func(s *DownloadJob) { s.BytesDone, s.Stalled = done, now.Sub(lastProgress) > stalledAfter })
		m.publishDownload(j)
		if w.missing() == 0 {
			return nil
		}
		if now.Sub(lastProgress) > m.opts.DownloadStallTimeout {
			return fmt.Errorf("%w for %s", ErrDownloadStalled, m.opts.DownloadStallTimeout)
		}
	}
}
