package hubtv

import (
	"fmt"
	"testing"
	"time"
)

var madrid = func() *time.Location {
	l, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		panic(err)
	}
	return l
}()

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, madrid) }

// catálogo: n películas de 1h30-2h y dos series de capítulos de 25 y 45 min.
func testCatalog(n int, added time.Time) Catalog {
	var c Catalog
	for i := range n {
		c.Movies = append(c.Movies, Movie{ID: fmt.Sprintf("m%02d", i), Duration: 90*time.Minute + time.Duration(i%4)*10*time.Minute, Rating: float64(5 + i%5), AddedAt: added})
	}
	for _, s := range []struct {
		id  string
		n   int
		dur time.Duration
	}{{"sA", 20, 25 * time.Minute}, {"sB", 12, 45 * time.Minute}} {
		var eps []Episode
		for i := range s.n {
			eps = append(eps, Episode{ID: fmt.Sprintf("%s-e%02d", s.id, i), Duration: s.dur})
		}
		c.Series = append(c.Series, Series{ID: s.id, Episodes: eps})
	}
	return c
}

// La parrilla cubre el día sin huecos ni solapes y el siguiente empieza
// donde acabó.
func checkContiguous(t *testing.T, d Day, from time.Time) {
	t.Helper()
	cur := from
	for i, s := range d.Slots {
		if !s.Start.Equal(cur) || !s.End.After(s.Start) {
			t.Fatalf("franja %d: %v-%v, esperaba empezar a %v", i, s.Start, s.End, cur)
		}
		cur = s.End
	}
	if !cur.After(from) {
		t.Fatalf("no avanza")
	}
}

func TestGenerate_MismoDiaMismaParrillaYCadaDiaDistinta(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateGeneral)
	cat := testCatalog(30, time.Time{})
	opts := Options{AdvanceEpisodes: true, NoRepeatDays: 7, OnTheHour: true}
	d1 := day(2027, 3, 10)
	a := Generate("ch1", d1, d1, blocks, opts, cat, State{})
	b := Generate("ch1", d1, d1, blocks, opts, cat, State{})
	if fmt.Sprint(a.Slots) != fmt.Sprint(b.Slots) {
		t.Fatal("el mismo día debe dar la misma parrilla")
	}
	c := Generate("ch1", d1.AddDate(0, 0, 1), d1.AddDate(0, 0, 1), blocks, opts, cat, State{})
	if fmt.Sprint(a.Slots) == fmt.Sprint(c.Slots) {
		t.Fatal("otro día debe dar otra parrilla")
	}
	other := Generate("ch2", d1, d1, blocks, opts, cat, State{})
	if fmt.Sprint(a.Slots) == fmt.Sprint(other.Slots) {
		t.Fatal("otro canal con lo mismo debe dar otra parrilla")
	}
}

func TestGenerate_EnPuntoYSinHuecosEntreDias(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateCinema)
	cat := testCatalog(30, time.Time{})
	opts := Options{NoRepeatDays: 7, OnTheHour: true}
	d1 := day(2027, 3, 10)
	first := Generate("cine", d1, d1, blocks, opts, cat, State{})
	checkContiguous(t, first, d1)
	second := Generate("cine", d1.AddDate(0, 0, 1), first.End(), blocks, opts, cat, first.State)
	checkContiguous(t, second, first.End())

	for _, want := range []time.Time{d1.Add(15 * time.Hour), d1.Add(22 * time.Hour)} {
		var found bool
		for i, s := range first.Slots {
			if s.Start.Equal(want) {
				found = s.Kind == KindMovie
				if i > 0 && first.Slots[i-1].End.After(want) {
					t.Errorf("algo cruza las %v", want)
				}
			}
			if s.Start.Before(want) && s.End.After(want) {
				t.Errorf("la franja %v-%v cruza las %v", s.Start, s.End, want)
			}
		}
		if !found {
			t.Errorf("no empieza una película a las %v: %+v", want.Format("15:04"), first.Slots)
		}
	}
}

func TestGenerate_SinEnPuntoNoHayRelleno(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateCinema)
	d1 := day(2027, 3, 10)
	d := Generate("cine", d1, d1, blocks, Options{}, testCatalog(30, time.Time{}), State{})
	for _, s := range d.Slots {
		if s.Kind == KindFiller {
			t.Fatalf("relleno sin 'empezar en punto': %+v", s)
		}
	}
}

func TestGenerate_AvanzaCapitulosEntreDias(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateSeries)
	cat := testCatalog(0, time.Time{})
	opts := Options{AdvanceEpisodes: true, OnTheHour: true}
	d1 := day(2027, 3, 10)
	last := map[string]int{}
	state, start := State{}, d1
	for i := range 3 {
		d := Generate("series", d1.AddDate(0, 0, i), start, blocks, opts, cat, state)
		for _, s := range d.Slots {
			if s.Kind != KindEpisode {
				continue
			}
			var n int
			_, _ = fmt.Sscanf(s.ItemID[len(s.SeriesID)+2:], "%d", &n)
			prev, seen := last[s.SeriesID]
			total := map[string]int{"sA": 20, "sB": 12}[s.SeriesID]
			if seen && n != (prev+1)%total {
				t.Fatalf("día %d: %s después de %s-e%02d", i, s.ItemID, s.SeriesID, prev)
			}
			last[s.SeriesID] = n
		}
		state, start = d.State, d.End()
	}
	if len(last) != 2 {
		t.Errorf("deberían salir las dos series: %v", last)
	}
}

func TestGenerate_NoRepitePeliculas(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateCinema)
	// Caben unas 13 al día: con 60 hay de sobra para 3 días sin repetir.
	cat := testCatalog(60, time.Time{})
	opts := Options{NoRepeatDays: 3}
	d1 := day(2027, 3, 10)
	shown := map[string]int{}
	state, start := State{}, d1
	for i := range 6 {
		d := Generate("cine", d1.AddDate(0, 0, i), start, blocks, opts, cat, state)
		for _, s := range d.Slots {
			if s.Kind != KindMovie {
				continue
			}
			if prev, ok := shown[s.ItemID]; ok && i-prev < 3 {
				t.Fatalf("%s el día %d y otra vez el %d", s.ItemID, prev, i)
			}
			shown[s.ItemID] = i
		}
		state, start = d.State, d.End()
	}
}

func TestGenerate_EstrenoDeLasDiez(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateCinema)
	d1 := day(2027, 3, 10)
	cat := testCatalog(30, d1.AddDate(-1, 0, 0))
	// Una recién añadida y con buena nota entre 30 viejas.
	cat.Movies = append(cat.Movies, Movie{ID: "nueva", Duration: 2 * time.Hour, Rating: 8, AddedAt: d1.AddDate(0, 0, -5)})
	d := Generate("cine", d1, d1, blocks, Options{OnTheHour: true}, cat, State{})
	for _, s := range d.Slots {
		if s.Start.Equal(d1.Add(22*time.Hour)) && s.ItemID != "nueva" {
			// El estreno elige entre las 5 mejores: la nueva tiene 11 y la
			// mejor vieja 9, así que siempre está; si no salió, que sea de
			// las de nota 9.
			for _, m := range cat.Movies {
				if m.ID == s.ItemID && m.Rating < 9 {
					t.Errorf("estreno %s con nota %.0f", m.ID, m.Rating)
				}
			}
		}
	}
}

func TestGenerate_PeliculaDeFinDeSemanaEnSeries(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateSeries)
	cat := testCatalog(10, time.Time{})
	opts := Options{AdvanceEpisodes: true, OnTheHour: true}
	movieAt22 := func(d time.Time) bool {
		g := Generate("series", d, d, blocks, opts, cat, State{})
		for _, s := range g.Slots {
			if s.Start.Equal(d.Add(22*time.Hour)) && s.Kind == KindMovie {
				return true
			}
		}
		return false
	}
	if !movieAt22(day(2027, 3, 12)) { // viernes
		t.Error("el viernes a las 22:00 toca película")
	}
	if movieAt22(day(2027, 3, 10)) { // miércoles
		t.Error("entre semana no hay película a las 22:00")
	}
}

func TestGenerate_CatalogoVacioEsRelleno(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateGeneral)
	d1 := day(2027, 3, 10)
	d := Generate("x", d1, d1, blocks, Options{OnTheHour: true}, Catalog{Movies: []Movie{{ID: "sin-duracion"}}}, State{})
	for _, s := range d.Slots {
		if s.Kind != KindFiller {
			t.Fatalf("sin nada programable solo hay relleno: %+v", s)
		}
	}
	checkContiguous(t, d, d1)
	if !d.End().Equal(d1.AddDate(0, 0, 1)) {
		t.Errorf("acaba a %v", d.End())
	}
}

func TestLocate(t *testing.T) {
	d1 := day(2027, 3, 10)
	days := []Day{{Slots: []Slot{
		{Start: d1, End: d1.Add(time.Hour), Kind: KindMovie, ItemID: "a"},
		{Start: d1.Add(time.Hour), End: d1.Add(2 * time.Hour), Kind: KindMovie, ItemID: "b"},
	}}}
	now, off, next, ok := Locate(days, d1.Add(30*time.Minute))
	if !ok || now.ItemID != "a" || off != 30*time.Minute || next.ItemID != "b" {
		t.Errorf("got %v %v %v %v", now, off, next, ok)
	}
	if _, _, _, ok := Locate(days, d1.Add(3*time.Hour)); ok {
		t.Error("fuera de la parrilla no hay nada")
	}
}

// Si todas salieron hace poco, repite la que lleva más tiempo sin salir.
func TestGenerate_SinPeliculasNuevasRepiteLaMasAntigua(t *testing.T) {
	d1 := day(2027, 3, 10)
	cat := Catalog{Movies: []Movie{{ID: "a", Duration: time.Hour}, {ID: "b", Duration: time.Hour}}}
	prev := State{LastShown: map[string]string{"a": "2027-03-09", "b": "2027-03-08"}}
	d := Generate("x", d1, d1, []Block{{Kind: BlockMovies}}, Options{NoRepeatDays: 7}, cat, prev)
	if d.Slots[0].ItemID != "b" {
		t.Errorf("primera: %s, want b", d.Slots[0].ItemID)
	}
}

// Con pocas películas (una saga) se repiten, pero nunca la misma dos
// veces seguidas, salen todas y no en el mismo orden cada día. Lo que se
// guardó antes (solo la fecha) vale.
func TestGenerate_PocasPeliculasNoSeRepitenSeguidas(t *testing.T) {
	d1 := day(2027, 3, 10)
	blocks, _ := TemplateBlocks(TemplateCinema)
	for _, n := range []int{2, 3, 6} {
		for _, noRepeat := range []int{0, 14} {
			cat := Catalog{Movies: testCatalog(n, time.Time{}).Movies}
			state, start, last := State{LastShown: map[string]string{"m00": "2027-03-09"}}, d1, ""
			orders := map[string]bool{}
			for i := range 6 {
				d := Generate("saga", d1.AddDate(0, 0, i), start, blocks, Options{NoRepeatDays: noRepeat}, cat, state)
				order, seen := "", map[string]bool{}
				for _, s := range d.Slots {
					if s.ItemID == last {
						t.Fatalf("%d películas, %d días: %s dos veces seguidas a las %v", n, noRepeat, last, s.Start)
					}
					last = s.ItemID
					order += last
					seen[last] = true
				}
				if noRepeat > 0 && len(seen) != n {
					t.Errorf("%d películas: el día %d solo salen %d", n, i, len(seen))
				}
				orders[order] = true
				state, start = d.State, d.End()
			}
			if n == 6 && len(orders) < 5 {
				t.Errorf("mismo orden varios días: %d distintos de 6", len(orders))
			}
		}
	}
}

// El día del cambio de hora (28-3-2027 en España, a las 2 son las 3) el
// estreno sigue a las 22:00 de reloj y el día acaba a medianoche.
func TestGenerate_CambioDeHora(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateCinema)
	d := day(2027, 3, 28)
	g := Generate("cine", d, d, blocks, Options{OnTheHour: true}, testCatalog(30, time.Time{}), State{})
	want := time.Date(2027, 3, 28, 22, 0, 0, 0, madrid)
	var found bool
	for _, s := range g.Slots {
		if s.Start.Equal(want) {
			found = true
		}
	}
	if !found {
		t.Errorf("no hay programa a las 22:00 de reloj")
	}
}

// Un canal de solo películas no deja huecos de una hora antes de los
// programas en punto: elige las que encajan.
func TestGenerate_HuecosCortosEnUnCanalDePeliculas(t *testing.T) {
	blocks, _ := TemplateBlocks(TemplateCinema)
	var cat Catalog
	for i := range 200 {
		cat.Movies = append(cat.Movies, Movie{ID: fmt.Sprintf("m%03d", i), Duration: time.Duration(85+i*37%75) * time.Minute})
	}
	d1 := day(2027, 3, 1)
	state, start := State{}, d1
	var total time.Duration
	gaps := 0
	for i := range 30 {
		d := Generate("cine", d1.AddDate(0, 0, i), start, blocks, Options{OnTheHour: true, NoRepeatDays: 14}, cat, state)
		for _, s := range d.Slots {
			if s.Kind == KindFiller {
				gap := s.End.Sub(s.Start)
				total += gap
				gaps++
				if gap > 30*time.Minute {
					t.Errorf("%s: hueco de %v a las %v", d.Date, gap, s.Start.Format("15:04"))
				}
			}
		}
		state, start = d.State, d.End()
	}
	if gaps > 0 && total/time.Duration(gaps) > goodGap {
		t.Errorf("hueco medio %v", total/time.Duration(gaps))
	}
}

// Con tráileres hay una pausa entre película y película, nunca dos huecos
// seguidos, y lo que se anuncia es la película, no la pausa.
func TestGenerate_PausaDeTraileresEntrePeliculas(t *testing.T) {
	for want, long := range map[time.Duration]bool{breakLen: false, longBreakLen: true} {
		t.Run(want.String(), func(t *testing.T) { checkBreaks(t, want, long) })
	}
}

func checkBreaks(t *testing.T, want time.Duration, long bool) {
	t.Helper()
	blocks, _ := TemplateBlocks(TemplateCinema)
	cat := Catalog{Movies: testCatalog(60, time.Time{}).Movies}
	d1 := day(2027, 3, 10)
	d := Generate("cine", d1, d1, blocks, Options{OnTheHour: true, Trailers: true, LongBreak: long}, cat, State{})
	checkContiguous(t, d, d1)
	pauses, short := 0, 0 // short: también los huecos menores antes de la hora
	for i := 1; i < len(d.Slots); i++ {
		prev, s := d.Slots[i-1], d.Slots[i]
		if s.Kind == KindFiller && s.End.Sub(s.Start) <= guideBreak {
			short++
		}
		if prev.Kind == s.Kind {
			t.Errorf("dos seguidas de %s a las %v", s.Kind, s.Start.Format("15:04"))
		}
		if s.Kind == KindFiller && s.End.Sub(s.Start) == want {
			pauses++
		}
		if s.Kind == KindFiller && s.End.Sub(s.Start) > 20*time.Minute {
			t.Errorf("hueco de %v", s.End.Sub(s.Start))
		}
	}
	if pauses < 5 {
		t.Errorf("pausas: %d", pauses)
	}
	// En la guía la pausa va dentro de la película de antes.
	guide := WithoutBreaks(d.Slots)
	checkContiguous(t, Day{Date: d.Date, Slots: guide}, d1)
	if len(guide) != len(d.Slots)-short {
		t.Errorf("guía: %d de %d con %d pausas", len(guide), len(d.Slots), short)
	}
	first := d.Slots[0]
	_, _, next, _ := Locate([]Day{d}, first.Start.Add(time.Minute))
	if next.Kind != KindMovie || next.ItemID != d.Slots[2].ItemID {
		t.Errorf("lo siguiente: %+v", next)
	}
}

// El historial de un canal viejo no crece sin fin.
func TestGenerate_OlvidaLoDeHaceMeses(t *testing.T) {
	date := time.Date(2027, 3, 10, 0, 0, 0, 0, madrid)
	prev := State{LastShown: map[string]string{"vieja": "2026-12-01T22:00:00", "reciente": "2027-01-10T22:00:00"}}
	day := Generate("c", date, date, nil, Options{NoRepeatDays: historyDays}, testCatalog(3, time.Time{}), prev)
	if _, ok := day.State.LastShown["vieja"]; ok {
		t.Error("guarda lo de hace más de 90 días")
	}
	if _, ok := day.State.LastShown["reciente"]; !ok {
		t.Error("olvidó lo que aún cuenta para no repetir")
	}
}
