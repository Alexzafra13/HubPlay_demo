package torrentstream

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// downloadsKey: la fila de app_settings con las descargas pendientes.
const downloadsKey = "addons.downloads"

// resumeMetadataWait: tras un corte de luz el servidor arranca antes que el
// router; con la espera normal todas fallaban sin red.
const resumeMetadataWait = 15 * time.Minute

type savedDownload struct {
	URI    string     `json:"uri"`
	Target FileTarget `json:"target"`
}

// saveDownloads guarda las que están en cola o en marcha, y las que solo
// faltó pasar a la biblioteca. Al apagarse no: se cortan todas, y es lo que
// hay que seguir al volver.
func (m *Manager) saveDownloads() {
	if m.opts.Store == nil {
		return
	}
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	var jobs []*downloadJob
	m.mu.Lock()
	for _, j := range m.downloads {
		if s := j.get(); j.ft != nil && (isActiveDownload(s.Status) || s.Retryable) {
			jobs = append(jobs, j)
		}
	}
	m.mu.Unlock()
	if m.dlCtx.Err() != nil {
		return
	}
	slices.SortFunc(jobs, func(a, b *downloadJob) int { return cmp.Compare(a.seq, b.seq) })
	list := make([]savedDownload, 0, len(jobs))
	for _, j := range jobs {
		list = append(list, savedDownload{URI: j.uri, Target: *j.ft})
	}
	b, err := json.Marshal(list)
	if err == nil {
		err = m.opts.Store.Set(context.Background(), downloadsKey, string(b))
	}
	if err != nil {
		m.logger.Warn("torrentstream: no se guardó la cola de descargas", "error", err)
	}
}

// resumeDownloads sigue las que quedaron pendientes al apagarse. Lo ya
// bajado en la carpeta de la biblioteca se comprueba y no se baja otra vez.
func (m *Manager) resumeDownloads() {
	if m.opts.Store == nil {
		return
	}
	raw, _ := m.opts.Store.Get(context.Background(), downloadsKey)
	if raw == "" {
		return // sin fila: nunca se ha descargado nada
	}
	var list []savedDownload
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		m.logger.Warn("torrentstream: cola de descargas ilegible", "error", err)
		return
	}
	for _, d := range list {
		lib := d.Target.LibraryID
		m.startFile(d.URI, d.Target, func(err error) {
			if err == nil && m.opts.Downloaded != nil {
				m.opts.Downloaded(lib)
			}
		}, true)
	}
	if len(list) > 0 {
		m.logger.Info("torrentstream: descargas retomadas", "n", len(list))
	}
}

// reserveSpace: ¿cabe lo que falta de esta descarga en el disco donde baja,
// contando lo que aún les falta a las otras? Llenarlo tumba lo demás.
func (m *Manager) reserveSpace(j *downloadJob, missing int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	root := m.rootOf(j.infoHash)
	need := missing + diskMargin
	for _, other := range m.downloads {
		if other == j || !other.reserved || m.rootOf(other.infoHash) != root {
			continue
		}
		if s := other.get(); s.Status == DownloadDownloading {
			need += s.BytesTotal - s.BytesDone
		}
	}
	if free, err := freeDisk(root); err == nil && need > int64(free) {
		return fmt.Errorf("%w: %d MB y quedan %d MB", ErrNoSpace, missing>>20, free>>20)
	}
	j.reserved = true
	return nil
}

// enqueueLocked pone la descarga a la cola; empieza ya si hay hueco. Por
// orden de llegada. Con m.mu tomado.
func (m *Manager) enqueueLocked(j *downloadJob) {
	j.turn = make(chan struct{})
	m.dlQueue = append(m.dlQueue, j)
	m.nextLocked()
}

func (m *Manager) nextLocked() {
	for m.dlRunning < m.opts.MaxDownloads && len(m.dlQueue) > 0 {
		close(m.dlQueue[0].turn)
		m.dlQueue = m.dlQueue[1:]
		m.dlRunning++
	}
}

// leaveQueue: acabó, o se quitó mientras esperaba.
func (m *Manager) leaveQueue(j *downloadJob) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := slices.Index(m.dlQueue, j); i >= 0 {
		m.dlQueue = slices.Delete(m.dlQueue, i, i+1)
		return
	}
	m.dlRunning--
	m.nextLocked()
}
