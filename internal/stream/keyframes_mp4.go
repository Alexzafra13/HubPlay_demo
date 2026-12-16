package stream

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// Índice de keyframes de un MP4 sin leer el vídeo: la caja moov trae la
// tabla de cada muestra (stts: tiempos de decodificación, ctts: desfase
// de presentación, stss: cuáles son keyframes) y con ella sale el índice
// exacto, adelanto (Lead) incluido. Ocupa unos KB frente a leer gigas con
// ffprobe. Lo que no encaja (MP4 fragmentado, listas de edición raras) da
// errNoContainerIndex y se indexa con ffprobe como siempre.

var errNoContainerIndex = errors.New("stream: el contenedor no trae un índice utilizable")

// noIndex: errNoContainerIndex con el motivo, para el log del indexado.
func noIndex(reason string) error { return fmt.Errorf("%w: %s", errNoContainerIndex, reason) }

// moovMax: una moov de una película de 3 h ronda pocos MB; más es raro.
const moovMax = 256 << 20

type mp4Box struct {
	typ  string
	body []byte
}

// mp4Boxes parte un trozo de moov en sus cajas hijas.
func mp4Boxes(b []byte) ([]mp4Box, error) {
	var out []mp4Box
	for len(b) >= 8 {
		size := uint64(binary.BigEndian.Uint32(b))
		typ := string(b[4:8])
		hdr := uint64(8)
		switch size {
		case 1:
			if len(b) < 16 {
				return nil, errNoContainerIndex
			}
			size, hdr = binary.BigEndian.Uint64(b[8:]), 16
		case 0:
			size = uint64(len(b))
		}
		if size < hdr || size > uint64(len(b)) {
			return nil, errNoContainerIndex
		}
		out = append(out, mp4Box{typ: typ, body: b[hdr:size]})
		b = b[size:]
	}
	return out, nil
}

func mp4Child(b []byte, path ...string) []byte {
	for _, want := range path {
		boxes, err := mp4Boxes(b)
		if err != nil {
			return nil
		}
		var next []byte
		for _, x := range boxes {
			if x.typ == want {
				next = x.body
				break
			}
		}
		if next == nil {
			return nil
		}
		b = next
	}
	return b
}

// readMoov busca la caja moov entre las de primer nivel (al principio con
// faststart, al final si no) sin leer el resto del fichero.
func readMoov(f *os.File) ([]byte, error) {
	var off int64
	hdr := make([]byte, 16)
	for {
		if _, err := f.ReadAt(hdr[:8], off); err != nil {
			return nil, errNoContainerIndex
		}
		size := int64(binary.BigEndian.Uint32(hdr))
		typ := string(hdr[4:8])
		head := int64(8)
		switch size {
		case 1:
			if _, err := f.ReadAt(hdr[8:16], off+8); err != nil {
				return nil, errNoContainerIndex
			}
			size, head = int64(binary.BigEndian.Uint64(hdr[8:])), 16
		case 0:
			return nil, errNoContainerIndex // hasta el final: no hay moov detrás
		}
		if size < head {
			return nil, errNoContainerIndex
		}
		if typ == "moov" {
			if size-head > moovMax {
				return nil, errNoContainerIndex
			}
			body := make([]byte, size-head)
			if _, err := f.ReadAt(body, off+head); err != nil && !errors.Is(err, io.EOF) {
				return nil, errNoContainerIndex
			}
			return body, nil
		}
		off += size
	}
}

// mp4Keyframes saca el índice de la primera pista de vídeo, con los
// mismos tiempos que da ffprobe (lista de edición aplicada).
func mp4Keyframes(path string) (*KeyframeIndex, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck
	moov, err := readMoov(f)
	if err != nil {
		return nil, err
	}
	if mp4Child(moov, "mvex") != nil {
		return nil, noIndex("mp4 fragmentado: las muestras van en moof")
	}
	mvhd := mp4Child(moov, "mvhd")
	boxes, err := mp4Boxes(moov)
	if err != nil {
		return nil, err
	}
	for _, trak := range boxes {
		if trak.typ != "trak" {
			continue
		}
		hdlr := mp4Child(trak.body, "mdia", "hdlr")
		if len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
			continue
		}
		return mp4TrackIndex(trak.body, mvhd)
	}
	return nil, errNoContainerIndex
}

func mp4Timescale(fullBox []byte) (uint32, bool) {
	if len(fullBox) < 4 {
		return 0, false
	}
	at := 12 // versión 0: flags, creación, modificación (32 bits)
	if fullBox[0] == 1 {
		at = 20
	}
	if len(fullBox) < at+4 {
		return 0, false
	}
	ts := binary.BigEndian.Uint32(fullBox[at:])
	return ts, ts > 0
}

func mp4TrackIndex(trak, mvhd []byte) (*KeyframeIndex, error) {
	ts, ok := mp4Timescale(mp4Child(trak, "mdia", "mdhd"))
	if !ok {
		return nil, errNoContainerIndex
	}
	shift, ok := mp4EditShift(mp4Child(trak, "edts", "elst"), ts, mvhd)
	if !ok {
		return nil, noIndex("lista de edición del mp4 no soportada")
	}
	stbl := mp4Child(trak, "mdia", "minf", "stbl")
	stts := mp4Child(stbl, "stts")
	if stts == nil {
		return nil, errNoContainerIndex
	}
	ctts := mp4Child(stbl, "ctts")
	sync := map[uint32]bool(nil) // sin stss, todas son keyframe
	if stss := mp4Child(stbl, "stss"); stss != nil {
		n, entries, ok := mp4Table(stss, 4)
		if !ok {
			return nil, errNoContainerIndex
		}
		sync = make(map[uint32]bool, n)
		for i := 0; i < n; i++ {
			sync[binary.BigEndian.Uint32(entries[4*i:])] = true
		}
	}

	nDur, durs, ok := mp4Table(stts, 8)
	if !ok {
		return nil, errNoContainerIndex
	}
	nOff, offs, okOff := 0, []byte(nil), true
	if ctts != nil {
		nOff, offs, okOff = mp4Table(ctts, 8)
	}
	if !okOff {
		return nil, errNoContainerIndex
	}

	var b indexBuilder
	var dts int64
	sample := uint32(0)
	oi, oLeft := 0, uint32(0)
	var off int64
	for i := 0; i < nDur; i++ {
		count := binary.BigEndian.Uint32(durs[8*i:])
		delta := int64(binary.BigEndian.Uint32(durs[8*i+4:]))
		for c := uint32(0); c < count; c++ {
			sample++
			if offs != nil {
				for oLeft == 0 && oi < nOff {
					oLeft = binary.BigEndian.Uint32(offs[8*oi:])
					// Con signo en las dos versiones, como lo lee ffmpeg.
					off = int64(int32(binary.BigEndian.Uint32(offs[8*oi+4:])))
					oi++
				}
				if oLeft > 0 {
					oLeft--
				}
			}
			pts := float64(dts+off)/float64(ts) + shift
			b.add(pts, sync == nil || sync[sample])
			dts += delta
		}
	}
	if sample == 0 {
		return nil, errNoContainerIndex
	}
	return b.finish()
}

// mp4Table devuelve el número de entradas y los bytes de una tabla de
// caja completa (versión/flags + cuenta + entradas de tamaño fijo).
func mp4Table(box []byte, entry int) (int, []byte, bool) {
	if len(box) < 8 {
		return 0, nil, false
	}
	n := int(binary.BigEndian.Uint32(box[4:]))
	if n < 0 || len(box)-8 < n*entry {
		return 0, nil, false
	}
	return n, box[8:], true
}

// mp4EditShift: cuánto mueve la lista de edición los tiempos (s). Vale la
// edición normal (empezar en media_time) con, como mucho, un hueco vacío
// delante; lo demás no se intenta imitar.
func mp4EditShift(elst []byte, ts uint32, mvhd []byte) (float64, bool) {
	if elst == nil {
		return 0, true
	}
	if len(elst) < 8 {
		return 0, false
	}
	v1 := elst[0] == 1
	n := int(binary.BigEndian.Uint32(elst[4:]))
	size := 12
	if v1 {
		size = 20
	}
	if n < 1 || n > 2 || len(elst)-8 < n*size {
		return 0, false
	}
	var empty float64
	for i := 0; i < n; i++ {
		e := elst[8+i*size:]
		var dur uint64
		var media int64
		if v1 {
			dur, media = binary.BigEndian.Uint64(e), int64(binary.BigEndian.Uint64(e[8:]))
		} else {
			dur, media = uint64(binary.BigEndian.Uint32(e)), int64(int32(binary.BigEndian.Uint32(e[4:])))
		}
		rate := binary.BigEndian.Uint32(e[size-4:])
		if media == -1 && i == 0 && n == 2 {
			mts, ok := mp4Timescale(mvhd)
			if !ok {
				return 0, false
			}
			empty = float64(dur) / float64(mts)
			continue
		}
		if media < 0 || rate != 1<<16 || i != n-1 {
			return 0, false
		}
		return empty - float64(media)/float64(ts), true
	}
	return 0, false
}
