package stream

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Saltos en un MKV sin índice (sin Cues). Para `-ss`, ffmpeg lo lee entero
// desde el principio hasta el punto pedido, y el remux por segmentos lo hacía
// en cada uno: gigas cada 6 s de película. Los clusters del MKV llevan su
// tiempo, así que se busca por dicotomía el anterior al punto y ffmpeg lee la
// cabecera del fichero seguida de él a partir de ahí.

const (
	mkvClusterTimeID = 0xE7
	mkvCRCID         = 0xBF
	mkvVoidID        = 0xEC

	// mkvJumpMargin: con B-frames un cluster puede marcar un poco menos que
	// un keyframe que ya ha pasado. Se busca algo antes; lo sobrante lo quita
	// noise=drop.
	mkvJumpMargin = 2.0
	// mkvJumpWindow: con menos que esto no compensa seguir buscando.
	mkvJumpWindow = 4 << 20
	mkvScanChunk  = 256 << 10
	// mkvScanMax: un cluster normal pesa menos; si no aparece ninguno, el
	// fichero es raro y se deja a ffmpeg.
	mkvScanMax = 128 << 20
)

var (
	mkvClusterMagic   = []byte{0x1F, 0x43, 0xB6, 0x75}
	errMKVNoCluster   = errors.New("stream: no se encuentra el siguiente cluster del mkv")
	errMKVHeaderShort = errors.New("stream: cabecera del mkv incompleta")
)

type mkvCluster struct {
	off  int64
	time float64 // s
}

// mkvJumper salta en un MKV sin índice. Seguro para uso concurrente.
type mkvJumper struct {
	path   string
	header string // copia en disco de lo que va antes del primer cluster
	size   int64
	scale  float64 // segundos por unidad de tiempo del fichero
	first  int64
	window int64
	logger *slog.Logger

	// Los puntos de la búsqueda se repiten de un segmento al siguiente.
	mu   sync.Mutex
	seen map[int64]mkvCluster
}

// newMKVJumper prepara los saltos en path y deja la cabecera en dir. nil si
// no hacen falta: no es un MKV o ffmpeg ya sabe saltar en él.
func newMKVJumper(path, dir string, logger *slog.Logger) (*mkvJumper, error) {
	// `concat:` separa por "|" y no se puede escapar.
	if strings.Contains(path+dir, "|") {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	seg, ok := mkvSegmentStart(f)
	if !ok {
		return nil, nil
	}

	j := &mkvJumper{path: path, size: info.Size(), scale: 1e-3, window: mkvJumpWindow, logger: logger, seen: map[int64]mkvCluster{}}
	var seekHeads [][2]int64 // [inicio, tamaño entero]
	for off := seg; j.first == 0; {
		id, size, n, ok := readElemHeader(f, off)
		switch {
		case !ok:
			return nil, errMKVHeaderShort
		case id == mkvCuesID:
			return nil, nil
		case id == mkvClusterID:
			j.first = off
			continue
		case size < 0:
			return nil, errMKVHeaderShort
		case id == mkvSeekHeadID:
			if seekHeadHasCues(f, seg, off) {
				return nil, nil
			}
			seekHeads = append(seekHeads, [2]int64{off, n + size})
		case id == mkvInfoID:
			if body, ok := readElemAt(f, off, mkvInfoID); ok {
				kids, _ := ebmlChildren(body)
				for _, k := range kids {
					if k.id == mkvTimeScaleID {
						j.scale = float64(ebmlUint(k.body)) / 1e9
					}
				}
			}
		}
		off += n + size
	}

	head := make([]byte, j.first)
	if _, err := f.ReadAt(head, 0); err != nil {
		return nil, err
	}
	// La SeekHead apunta a sitios del fichero entero: aquí serían otros.
	for _, s := range seekHeads {
		voidElem(head[s[0] : s[0]+s[1]])
	}
	j.header = filepath.Join(dir, "header.mkv")
	if err := os.WriteFile(j.header, head, 0o600); err != nil {
		return nil, err
	}
	return j, nil
}

// input es la entrada de ffmpeg para leer desde un poco antes de t. false:
// abrir el fichero y saltar con `-ss` (t está al principio, o no se encuentran
// los clusters: irá lento, pero va).
func (j *mkvJumper) input(t float64) (string, bool) {
	c, err := j.clusterBefore(t - mkvJumpMargin)
	if err != nil {
		j.logger.Warn("mkv without index: slow seek", "path", j.path, "at", t, "error", err)
		return "", false
	}
	if c.off == j.first {
		return "", false
	}
	return fmt.Sprintf("concat:%s|subfile,,start,%d,end,0,,:%s", j.header, c.off, j.path), true
}

// clusterBefore busca el último cluster que empieza en t o antes (o uno
// anterior a menos de window bytes).
func (j *mkvJumper) clusterBefore(t float64) (mkvCluster, error) {
	f, err := os.Open(j.path)
	if err != nil {
		return mkvCluster{}, err
	}
	defer f.Close() //nolint:errcheck

	best, end := mkvCluster{off: j.first}, j.size
	for end-best.off > j.window {
		mid := best.off + (end-best.off)/2
		c, err := j.clusterFrom(f, mid)
		if err != nil {
			return mkvCluster{}, err
		}
		if c.off < end && c.time <= t {
			best = c
		} else {
			end = mid
		}
	}
	return best, nil
}

// clusterFrom es el primer cluster que empieza en off o después; si no queda
// ninguno, el final del fichero.
func (j *mkvJumper) clusterFrom(f *os.File, off int64) (mkvCluster, error) {
	j.mu.Lock()
	c, ok := j.seen[off]
	j.mu.Unlock()
	if ok {
		return c, nil
	}
	c = mkvCluster{off: j.size}
	buf := make([]byte, mkvScanChunk)
	// Los trozos se solapan: la marca puede caer entre dos.
	for at := off; at < j.size; at += mkvScanChunk - int64(len(mkvClusterMagic)) {
		if at-off > mkvScanMax {
			return mkvCluster{}, errMKVNoCluster
		}
		n, _ := f.ReadAt(buf, at)
		if n == 0 {
			return mkvCluster{}, errMKVNoCluster
		}
		if hit, ok := j.clusterIn(f, buf[:n], at); ok {
			c = hit
			break
		}
	}
	j.mu.Lock()
	j.seen[off] = c
	j.mu.Unlock()
	return c, nil
}

func (j *mkvJumper) clusterIn(f *os.File, b []byte, at int64) (mkvCluster, bool) {
	for i := 0; ; {
		k := bytes.Index(b[i:], mkvClusterMagic)
		if k < 0 {
			return mkvCluster{}, false
		}
		i += k
		if t, ok := clusterTime(f, at+int64(i)); ok {
			return mkvCluster{off: at + int64(i), time: float64(t) * j.scale}, true
		}
		i++
	}
}

// clusterTime lee el tiempo del cluster en off. false si esos bytes no son un
// cluster sino vídeo que se le parece: el tiempo va siempre primero, con un
// CRC delante como mucho.
func clusterTime(f *os.File, off int64) (uint64, bool) {
	_, _, n, ok := readElemHeader(f, off)
	if !ok {
		return 0, false
	}
	off += n
	id, size, n, ok := readElemHeader(f, off)
	if ok && id == mkvCRCID && size == 4 {
		off += n + size
		id, size, _, ok = readElemHeader(f, off)
	}
	if !ok || id != mkvClusterTimeID || size < 1 || size > 8 {
		return 0, false
	}
	body, ok := readElemAt(f, off, mkvClusterTimeID)
	return ebmlUint(body), ok
}

// seekHeadHasCues dice si la SeekHead en off lleva a unos Cues que existen
// (en un fichero a medio copiar apunta más allá del final).
func seekHeadHasCues(f *os.File, seg, off int64) bool {
	body, ok := readElemAt(f, off, mkvSeekHeadID)
	if !ok {
		return false
	}
	at, ok := seekHeadPositions(body, seg)[mkvCuesID]
	if !ok {
		return false
	}
	_, ok = readElemAt(f, at, mkvCuesID)
	return ok
}

// voidElem convierte un elemento entero en relleno del mismo tamaño.
func voidElem(b []byte) {
	if len(b) < 9 {
		return
	}
	size := uint64(len(b) - 9)
	b[0], b[1] = mkvVoidID, 0x01
	for i := 8; i >= 2; i-- {
		b[i] = byte(size)
		size >>= 8
	}
}
