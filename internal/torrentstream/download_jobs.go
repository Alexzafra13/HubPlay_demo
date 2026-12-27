package torrentstream

import (
	"context"
	"os"
	"sync"
	"time"
)

// downloadRetention es cuánto se conserva un job terminal (completed/failed)
// antes de que el reaper lo purgue. Suficiente para que el panel admin lo vea
// un rato; sin esto el mapa de descargas crecería indefinidamente.
const downloadRetention = 10 * time.Minute

// pruneDownloads elimina los jobs terminales que llevan más de
// downloadRetention en ese estado. Los que se pueden reintentar guardan
// gigas ya bajados: un día (staleAfter), y se borran con su job.
func (m *Manager) pruneDownloads(now time.Time) {
	var old []*downloadJob
	m.mu.Lock()
	for id, j := range m.downloads {
		keep := downloadRetention
		if j.get().Retryable {
			keep = staleAfter
		}
		if st, fin := j.terminalSince(); !isActiveDownload(st) && !fin.IsZero() && now.Sub(fin) > keep {
			delete(m.downloads, id)
			old = append(old, j)
		}
	}
	m.mu.Unlock()
	for _, j := range old {
		m.removeLeftover(j)
	}
	if len(old) > 0 {
		m.saveDownloads()
	}
}

// removeLeftover borra lo bajado de una descarga que falló al pasar a la
// biblioteca y ya no se va a reintentar, si nadie más usa ese torrent.
func (m *Manager) removeLeftover(j *downloadJob) {
	j.mu.Lock()
	path, ih := j.leftover, j.infoHash
	j.mu.Unlock()
	m.mu.Lock()
	used := m.holders[ih] > 0
	m.mu.Unlock()
	if path == "" || used {
		return
	}
	if err := os.RemoveAll(path); err != nil {
		m.logger.Warn("torrentstream: scratch cleanup failed", "path", path, "error", err)
	}
}

// RemoveDownload quita un job del listado (el "×" del panel). Si es
// terminal solo lo descarta; si está en cola o descargando lo CANCELA (su
// goroutine suelta el torrent y limpia el scratch al salir) y desaparece
// del listado de inmediato. Un job copiando a la biblioteca no se toca
// (ErrDownloadActive): está a punto de acabar y cortarlo dejaría ficheros
// a medias en la biblioteca. (false, nil) si el id no existe.
func (m *Manager) RemoveDownload(id string) (bool, error) {
	j, err := m.takeDownload(id)
	if j == nil || err != nil {
		return false, err
	}
	m.removeLeftover(j)
	m.saveDownloads()
	return true, nil
}

func (m *Manager) takeDownload(id string) (*downloadJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.downloads[id]
	if !ok {
		return nil, nil
	}
	switch s := j.get(); {
	case s.Status == DownloadCopying:
		return nil, ErrDownloadActive
	case isActiveDownload(s.Status):
		j.markCanceled()
		j.cancel()
	}
	delete(m.downloads, id)
	return j, nil
}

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
	// Stalled: nadie lo comparte (lleva stalledAfter sin recibir nada, o falló
	// por eso): la web ofrece elegir otra fuente.
	Stalled bool `json:"stalled,omitempty"`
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
