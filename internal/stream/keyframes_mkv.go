package stream

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"time"

	"hubplay/internal/procutil"
)

// Índice de keyframes de un MKV sin leer el vídeo: sus Cues (el índice de
// búsqueda, como hace Jellyfin) dicen dónde está cada keyframe. No dicen
// el adelanto (Lead) de los GOP abiertos, así que se comprueba en unos
// pocos puntos con lecturas cortas: si en todos Lead == PTS (GOP cerrado,
// lo normal en x264) y los Cues traen todos los keyframes, vale; si no
// (x265 con GOP abierto: el adelanto cambia en cada keyframe) se indexa
// con ffprobe leyendo el fichero, como siempre.

const (
	ebmlHeaderID   = 0x1A45DFA3
	mkvSegmentID   = 0x18538067
	mkvSeekHeadID  = 0x114D9B74
	mkvSeekID      = 0x4DBB
	mkvSeekIDID    = 0x53AB
	mkvSeekPosID   = 0x53AC
	mkvInfoID      = 0x1549A966
	mkvTimeScaleID = 0x2AD7B1
	mkvDurationID  = 0x4489
	mkvTracksID    = 0x1654AE6B
	mkvTrackID     = 0xAE
	mkvTrackNumID  = 0xD7
	mkvTrackTypeID = 0x83
	mkvCuesID      = 0x1C53BB6B
	mkvCuePointID  = 0xBB
	mkvCueTimeID   = 0xB3
	mkvCuePosID    = 0xB7
	mkvCueTrackID  = 0xF7
	mkvClusterID   = 0x1F43B675

	mkvElemMax = 64 << 20 // Cues de una película de 3 h: pocos MB
)

// ebmlVint lee un entero EBML de longitud variable. Con keepMarker es un
// ID (se queda con el bit de longitud); si no, un tamaño (sin él; todo a
// unos = tamaño desconocido, devuelve -1).
func ebmlVint(b []byte, keepMarker bool) (val int64, n int, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n = 1
	for mask := byte(0x80); b[0]&mask == 0; mask >>= 1 {
		n++
	}
	if n > 8 || len(b) < n {
		return 0, 0, false
	}
	v := uint64(b[0])
	if !keepMarker {
		v &= uint64(0xFF >> n)
	}
	allOnes := v == uint64(0xFF>>n)
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[i])
		allOnes = allOnes && b[i] == 0xFF
	}
	if !keepMarker && allOnes {
		return -1, n, true
	}
	return int64(v), n, true
}

type ebmlElem struct {
	id   int64
	body []byte
}

// ebmlChildren parte el cuerpo de un elemento maestro en sus hijos.
func ebmlChildren(b []byte) ([]ebmlElem, bool) {
	var out []ebmlElem
	for len(b) > 0 {
		id, n1, ok := ebmlVint(b, true)
		if !ok {
			return nil, false
		}
		size, n2, ok := ebmlVint(b[n1:], false)
		if !ok || size < 0 || int64(len(b)-n1-n2) < size {
			return nil, false
		}
		start := n1 + n2
		out = append(out, ebmlElem{id: id, body: b[start : start+int(size)]})
		b = b[start+int(size):]
	}
	return out, true
}

func ebmlUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func ebmlFloat(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}

// readElemHeader lee la cabecera del elemento en off: su ID, lo que ocupa el
// cuerpo (-1 = desconocido) y lo que ocupa la propia cabecera.
func readElemHeader(f *os.File, off int64) (id, size, n int64, ok bool) {
	hdr := make([]byte, 12)
	got, _ := f.ReadAt(hdr, off)
	id, n1, ok := ebmlVint(hdr[:got], true)
	if !ok {
		return 0, 0, 0, false
	}
	size, n2, ok := ebmlVint(hdr[n1:got], false)
	return id, size, int64(n1 + n2), ok
}

// readElemAt lee el cuerpo del elemento en off si es want.
func readElemAt(f *os.File, off int64, want int64) ([]byte, bool) {
	id, size, n, ok := readElemHeader(f, off)
	if !ok || id != want || size < 0 || size > mkvElemMax {
		return nil, false
	}
	body := make([]byte, size)
	if _, err := f.ReadAt(body, off+n); err != nil && err != io.EOF {
		return nil, false
	}
	return body, true
}

// mkvSegmentStart es dónde empieza el contenido del Segment, justo tras la
// cabecera EBML. false si no es un MKV.
func mkvSegmentStart(f *os.File) (int64, bool) {
	id, size, n, ok := readElemHeader(f, 0)
	if !ok || id != ebmlHeaderID || size < 0 {
		return 0, false
	}
	off := n + size
	id, _, n, ok = readElemHeader(f, off) // el tamaño puede ser desconocido
	return off + n, ok && id == mkvSegmentID
}

// seekHeadPositions: dónde dice una SeekHead que está cada elemento.
func seekHeadPositions(body []byte, seg int64) map[int64]int64 {
	pos := map[int64]int64{}
	seeks, _ := ebmlChildren(body)
	for _, s := range seeks {
		if s.id != mkvSeekID {
			continue
		}
		kids, _ := ebmlChildren(s.body)
		var target, at int64 = 0, -1
		for _, k := range kids {
			switch k.id {
			case mkvSeekIDID:
				target = int64(ebmlUint(k.body))
			case mkvSeekPosID:
				at = int64(ebmlUint(k.body))
			}
		}
		if at >= 0 {
			pos[target] = seg + at
		}
	}
	return pos
}

// mkvCues devuelve los tiempos (s) de los Cues de la primera pista de
// vídeo, ordenados, y la duración del fichero.
func mkvCues(path string) (cues []float64, duration float64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close() //nolint:errcheck

	seg, ok := mkvSegmentStart(f)
	if !ok {
		return nil, 0, errNoContainerIndex
	}
	seekHead, ok := readElemAt(f, seg, mkvSeekHeadID)
	if !ok {
		return nil, 0, noIndex("mkv sin SeekHead al principio")
	}
	pos := seekHeadPositions(seekHead, seg)
	for _, need := range []int64{mkvInfoID, mkvTracksID, mkvCuesID} {
		if _, ok := pos[need]; !ok {
			return nil, 0, noIndex("la SeekHead del mkv no apunta a Info, Tracks y Cues")
		}
	}

	scale := uint64(1_000_000)
	info, ok := readElemAt(f, pos[mkvInfoID], mkvInfoID)
	if !ok {
		return nil, 0, errNoContainerIndex
	}
	infoKids, _ := ebmlChildren(info)
	for _, k := range infoKids {
		switch k.id {
		case mkvTimeScaleID:
			scale = ebmlUint(k.body)
		case mkvDurationID:
			duration = ebmlFloat(k.body)
		}
	}
	if scale == 0 {
		return nil, 0, errNoContainerIndex
	}
	duration = duration * float64(scale) / 1e9

	tracks, ok := readElemAt(f, pos[mkvTracksID], mkvTracksID)
	if !ok {
		return nil, 0, errNoContainerIndex
	}
	video := uint64(0)
	entries, _ := ebmlChildren(tracks)
	for _, e := range entries {
		if e.id != mkvTrackID {
			continue
		}
		kids, _ := ebmlChildren(e.body)
		var num, typ uint64
		for _, k := range kids {
			switch k.id {
			case mkvTrackNumID:
				num = ebmlUint(k.body)
			case mkvTrackTypeID:
				typ = ebmlUint(k.body)
			}
		}
		if typ == 1 {
			video = num
			break
		}
	}
	if video == 0 {
		return nil, 0, errNoContainerIndex
	}

	cuesBody, ok := readElemAt(f, pos[mkvCuesID], mkvCuesID)
	if !ok {
		return nil, 0, errNoContainerIndex
	}
	points, ok := ebmlChildren(cuesBody)
	if !ok {
		return nil, 0, errNoContainerIndex
	}
	seen := map[uint64]bool{}
	for _, p := range points {
		if p.id != mkvCuePointID {
			continue
		}
		kids, _ := ebmlChildren(p.body)
		var t uint64
		forVideo := false
		for _, k := range kids {
			switch k.id {
			case mkvCueTimeID:
				t = ebmlUint(k.body)
			case mkvCuePosID:
				pk, _ := ebmlChildren(k.body)
				for _, x := range pk {
					if x.id == mkvCueTrackID && ebmlUint(x.body) == video {
						forVideo = true
					}
				}
			}
		}
		if forVideo && !seen[t] {
			seen[t] = true
			cues = append(cues, float64(t)*float64(scale)/1e9)
		}
	}
	if len(cues) < 2 {
		return nil, 0, noIndex("el mkv no trae Cues del vídeo")
	}
	sort.Float64s(cues)
	return cues, duration, nil
}

// mkvMaxCueGap: si los Cues no traen todos los keyframes, se corta solo
// en los que sí; con huecos mayores los segmentos serían demasiado largos.
const mkvMaxCueGap = 12.0

func maxCueGap(cues []float64) float64 {
	gap := 0.0
	for i := 1; i < len(cues); i++ {
		gap = max(gap, cues[i]-cues[i-1])
	}
	return gap
}

// mkvSamples: cuántos puntos se comprueban con ffprobe.
const mkvSamples = 5

// mkvKeyframes usa los Cues si las muestras confirman GOP cerrado y que
// no falta ningún keyframe; si no, errNoContainerIndex.
func mkvKeyframes(ctx context.Context, ffprobe, path string) (*KeyframeIndex, error) {
	cues, duration, err := mkvCues(path)
	if err != nil {
		return nil, err
	}
	checked := 0
	for i := 1; i <= mkvSamples; i++ {
		at := cues[i*(len(cues)-1)/(mkvSamples+1)]
		window, err := probeWindow(ctx, ffprobe, path, at)
		if err != nil {
			return nil, noIndex("falló la muestra con ffprobe: " + err.Error())
		}
		why, complete := cuesMatchWindow(cues, window)
		if why != "" {
			return nil, noIndex(fmt.Sprintf("%s (muestra en %.0f s)", why, at))
		}
		if complete {
			checked++
		}
	}
	if checked < 3 {
		return nil, noIndex("GOP más largo que las muestras: no se pudo comprobar")
	}
	if gap := maxCueGap(cues); gap > mkvMaxCueGap {
		return nil, noIndex(fmt.Sprintf("Cues con huecos de %.0f s: los segmentos saldrían largos", gap))
	}
	idx := &KeyframeIndex{Points: make([]KeyPoint, len(cues)), MaxPTS: duration}
	for i, t := range cues {
		idx.Points[i] = KeyPoint{PTS: t, Lead: t}
	}
	if idx.MaxPTS < cues[len(cues)-1] {
		idx.MaxPTS = cues[len(cues)-1]
	}
	return idx, nil
}

// probeWindow: los keyframes de un trozo corto a partir de at (s), con
// ffprobe leyendo solo ese trozo.
func probeWindow(ctx context.Context, ffprobe, path string, at float64) (*KeyframeIndex, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffprobe,
		"-v", "error",
		"-select_streams", "V:0",
		"-read_intervals", strconv.FormatFloat(at, 'f', 3, 64)+"%+12",
		"-show_entries", "packet=pts_time,flags",
		"-of", "csv=p=0",
		"file:"+path,
	)
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	procutil.Background(cmd.Process.Pid)
	idx, parseErr := parseKeyframePackets(out)
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	return idx, parseErr
}

// cuesMatchWindow: en el trozo leído, cada keyframe está en los Cues y
// cada Cue es un keyframe, y los keyframes completos (todos menos el
// último, cortado por el final del trozo) tienen Lead == PTS. Devuelve el
// motivo si no cuadra ("" si sí) y si hubo algún keyframe completo con el
// que comprobarlo.
func cuesMatchWindow(cues []float64, w *KeyframeIndex) (why string, complete bool) {
	const tol = 0.0015
	pts := w.Points
	if len(pts) == 0 {
		return "la muestra no tiene keyframes", false
	}
	first, last := pts[0].PTS, pts[len(pts)-1].PTS
	inCues := func(t float64) bool {
		i := sort.SearchFloat64s(cues, t-tol)
		return i < len(cues) && math.Abs(cues[i]-t) <= tol
	}
	// Que falten keyframes en los Cues vale (algunos muxers apuntan uno
	// de cada varios): solo hay menos sitios donde cortar. Un Cue que no
	// es keyframe, no.
	isKey := func(t float64) bool {
		for _, p := range pts {
			if math.Abs(p.PTS-t) <= tol {
				return true
			}
		}
		return false
	}
	matched := 0
	for _, c := range cues {
		if c >= first-tol && c <= last+tol {
			if !isKey(c) {
				return "hay Cues que no son keyframes", false
			}
			matched++
		}
	}
	if matched == 0 || !inCues(first) {
		return "la muestra no cae en un Cue", false
	}
	for _, p := range pts[:len(pts)-1] {
		if math.Abs(p.Lead-p.PTS) > tol {
			return "GOP abierto (los Cues no dan el adelanto)", false
		}
	}
	return "", len(pts) > 1
}
