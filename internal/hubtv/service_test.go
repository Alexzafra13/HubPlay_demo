package hubtv

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/event"
	"hubplay/internal/testutil"
)

type countingCatalog struct {
	cat   Catalog
	calls int
	gone  map[string]bool
}

func (c *countingCatalog) Catalog(context.Context, Content) (Catalog, error) {
	c.calls++
	return c.cat, nil
}

func (c *countingCatalog) Available(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if !c.gone[id] {
			out[id] = "lib-" + id[:1] // "lib-m" las películas, "lib-s" las series
		}
	}
	return out, nil
}

func newTestService(t *testing.T, now time.Time) (*Service, *countingCatalog, *clock.Mock, *db.HubTVRepository) {
	t.Helper()
	repo := db.NewHubTVRepository(testutil.Driver(), testutil.NewTestDB(t))
	cat := &countingCatalog{cat: testCatalog(40, time.Time{})}
	clk := &clock.Mock{CurrentTime: now}
	return NewService(repo, cat, clk, madrid, slog.New(slog.NewTextHandler(io.Discard, nil))), cat, clk, repo
}

func TestService_NowGeneraElDiaUnaVezYLoGuarda(t *testing.T) {
	now := time.Date(2027, 3, 10, 21, 30, 0, 0, madrid)
	s, cat, _, repo := newTestService(t, now)
	ctx := context.Background()
	ch, err := s.Create(ctx, Channel{Name: "HubPlay Cine", Template: TemplateCinema, Options: Options{OnTheHour: true, NoRepeatDays: 7}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	cur, off, next, err := s.Now(ctx, ch.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Start.After(now) || !cur.End.After(now) || off != now.Sub(cur.Start) || next.Start.Before(cur.End) || next.Kind == KindFiller {
		t.Errorf("now %+v off %v next %+v", cur, off, next)
	}
	// Las 22:00 es el estreno: lo siguiente (un programa, no el hueco) empieza ahí o antes.
	if next.Start.After(time.Date(2027, 3, 10, 22, 0, 0, 0, madrid)) {
		t.Errorf("después de las 21:30 viene %v", next.Start)
	}
	calls := cat.calls
	again, _, _, _ := s.Now(ctx, ch.ID, nil)
	if cat.calls != calls || again.ItemID != cur.ItemID {
		t.Errorf("la segunda vez no se genera: %d→%d", calls, cat.calls)
	}
	days, _ := repo.Days(ctx, ch.ID, "2027-03-09", "2027-03-11")
	if len(days) != 3 {
		t.Errorf("ayer, hoy y mañana guardados: %d", len(days))
	}
}

func TestService_GuiaDeMananaSigueAHoy(t *testing.T) {
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, madrid)
	s, _, clk, _ := newTestService(t, now)
	ctx := context.Background()
	ch, _ := s.Create(ctx, Channel{Name: "Series", Template: TemplateSeries, Options: Options{AdvanceEpisodes: true}})
	today, err := s.Guide(ctx, ch.ID, time.Date(2027, 3, 10, 0, 0, 0, 0, madrid), time.Date(2027, 3, 11, 0, 0, 0, 0, madrid), nil)
	if err != nil || len(today) == 0 {
		t.Fatal(err)
	}
	// Al día siguiente se pide mañana: empieza donde acabó hoy.
	clk.CurrentTime = now.AddDate(0, 0, 1)
	tomorrow, err := s.Guide(ctx, ch.ID, time.Date(2027, 3, 11, 0, 0, 0, 0, madrid), time.Date(2027, 3, 12, 0, 0, 0, 0, madrid), nil)
	if err != nil || len(tomorrow) == 0 {
		t.Fatal(err)
	}
	if !tomorrow[0].Start.Equal(today[len(today)-1].End) {
		t.Errorf("mañana empieza a %v y hoy acaba a %v", tomorrow[0].Start, today[len(today)-1].End)
	}
}

func TestService_EditarRehaceLosDiasSiguientesNoElDeHoy(t *testing.T) {
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, madrid)
	s, _, _, repo := newTestService(t, now)
	ctx := context.Background()
	ch, _ := s.Create(ctx, Channel{Name: "Cine", Template: TemplateCinema})
	if _, _, _, err := s.Now(ctx, ch.ID, nil); err != nil {
		t.Fatal(err)
	}
	ch.Template = TemplateGeneral
	if _, err := s.Update(ctx, ch); err != nil {
		t.Fatal(err)
	}
	days, _ := repo.Days(ctx, ch.ID, "2027-03-01", "2027-03-31")
	for _, d := range days {
		if d.Day > "2027-03-10" {
			t.Errorf("quedó %s", d.Day)
		}
	}
	if len(days) == 0 || days[len(days)-1].Day != "2027-03-10" {
		t.Errorf("el de hoy se queda: %+v", days)
	}
}

func TestService_Validacion(t *testing.T) {
	s, _, _, _ := newTestService(t, time.Now())
	_, err := s.Create(context.Background(), Channel{Name: " ", Template: "nope"})
	var app *domain.AppError
	if !errors.As(err, &app) || app.HTTPStatus != 400 {
		t.Errorf("err = %v", err)
	}
	if _, _, _, err := s.Now(context.Background(), "nope", nil); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("no existe: %v", err)
	}
}

func TestService_PreviewNoGuarda(t *testing.T) {
	s, _, _, repo := newTestService(t, time.Date(2027, 3, 10, 12, 0, 0, 0, madrid))
	week, err := s.Preview(context.Background(), Channel{Name: "Prueba", Template: TemplateGeneral, Options: Options{OnTheHour: true}}, time.Date(2027, 3, 10, 0, 0, 0, 0, madrid), 7)
	if err != nil || len(week) != 7 {
		t.Fatalf("%d %v", len(week), err)
	}
	if list, _ := repo.ListChannels(context.Background()); len(list) != 0 {
		t.Errorf("preview creó un canal")
	}
}

// Un canal de cine creado antes del ajuste de tráileres lo tiene puesto;
// si el admin lo quita, se queda quitado.
func TestService_CineAntiguoConTraileres(t *testing.T) {
	s, _, _, repo := newTestService(t, time.Now())
	ctx := context.Background()
	for id, tpl := range map[string]string{"cine": TemplateCinema, "series": TemplateSeries} {
		if err := repo.CreateChannel(ctx, db.HubTVChannelRow{ID: id, Name: id, Template: tpl, ContentJSON: `{}`, OptionsJSON: `{"on_the_hour":true}`}); err != nil {
			t.Fatal(err)
		}
	}
	cine, _ := s.Get(ctx, "cine")
	series, _ := s.Get(ctx, "series")
	if !cine.Options.Trailers || !cine.Options.LongBreak || !cine.Options.OnTheHour || series.Options.Trailers {
		t.Errorf("cine %+v series %+v", cine.Options, series.Options)
	}
	cine.Options.Trailers = false
	if _, err := s.Update(ctx, cine); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Get(ctx, "cine"); again.Options.Trailers {
		t.Error("lo quitó el admin")
	}
}

// La película de las 22:00 abre "cine de noche", también en los días ya
// guardados; las demás no, ni en un canal sin horas en punto.
func TestService_CitasDelCanal(t *testing.T) {
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, madrid)
	s, _, _, _ := newTestService(t, now)
	ctx := context.Background()
	for _, onTheHour := range []bool{true, false} {
		ch, _ := s.Create(ctx, Channel{Name: "Cine", Template: TemplateCinema, Options: Options{OnTheHour: onTheHour}})
		for range 2 { // la segunda vez sale de la base de datos
			slots, err := s.Guide(ctx, ch.ID, now, now.Add(24*time.Hour), nil)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]Session{}
			for _, sl := range slots {
				if sl.Session != "" {
					got[sl.Start.In(madrid).Format("15:04")] = sl.Session
				}
			}
			if onTheHour && (len(got) != 2 || got["15:00"] != SessionAfternoon || got["22:00"] != SessionPrime) || !onTheHour && len(got) != 0 {
				t.Errorf("en punto %v: %v", onTheHour, got)
			}
		}
	}
}

// Se borra la película que se está emitiendo: en su rato va otra cosa, a
// las mismas horas, y lo demás del día no se mueve. Queda guardado.
func TestService_ReponeLoBorrado(t *testing.T) {
	now := time.Date(2027, 3, 10, 22, 30, 0, 0, madrid)
	s, cat, _, _ := newTestService(t, now)
	ctx := context.Background()
	ch, _ := s.Create(ctx, Channel{Name: "Cine", Template: TemplateCinema, Options: Options{OnTheHour: true, NoRepeatDays: 7}})
	from, to := time.Date(2027, 3, 10, 0, 0, 0, 0, madrid), time.Date(2027, 3, 11, 0, 0, 0, 0, madrid)
	before, _ := s.Guide(ctx, ch.ID, from, to, nil)
	lost, _, _, _ := s.Now(ctx, ch.ID, nil)

	cat.gone = map[string]bool{lost.ItemID: true}
	cat.cat.Movies = slices.DeleteFunc(cat.cat.Movies, func(m Movie) bool { return m.ID == lost.ItemID })
	cur, off, _, err := s.Now(ctx, ch.ID, nil)
	if err != nil || cur.Kind == KindFiller || cur.ItemID == lost.ItemID || off < 0 {
		t.Fatalf("ahora %+v (%v) %v", cur, off, err)
	}
	after, _ := s.Guide(ctx, ch.ID, from, to, nil)
	kept := map[string]time.Time{}
	for i, sl := range after {
		kept[sl.ItemID] = sl.Start
		if i > 0 && !sl.Start.Equal(after[i-1].End) {
			t.Errorf("salto en %v", sl.Start)
		}
	}
	for _, sl := range before {
		if sl.Kind != KindFiller && sl.ItemID != lost.ItemID && !kept[sl.ItemID].Equal(sl.Start) {
			t.Errorf("%s se movió de %v a %v", sl.ItemID, sl.Start, kept[sl.ItemID])
		}
	}
	calls := cat.calls
	if again, _, _, _ := s.Now(ctx, ch.ID, nil); again.ItemID != cur.ItemID || cat.calls != calls {
		t.Errorf("se guarda: %+v, %d consultas más", again, cat.calls-calls)
	}
}

// Con el disco sin montar no hay nada que poner: hueco, pero la parrilla
// sigue ahí cuando vuelve.
func TestService_DiscoSinMontarNoBorraElDia(t *testing.T) {
	s, cat, _, _ := newTestService(t, time.Date(2027, 3, 10, 22, 30, 0, 0, madrid))
	ctx := context.Background()
	ch, _ := s.Create(ctx, Channel{Name: "Cine", Template: TemplateThematic})
	was, _, _, _ := s.Now(ctx, ch.ID, nil)
	full := cat.cat

	cat.cat, cat.gone = Catalog{}, map[string]bool{}
	for _, m := range full.Movies {
		cat.gone[m.ID] = true
	}
	for _, sr := range full.Series {
		for _, e := range sr.Episodes {
			cat.gone[e.ID] = true
		}
	}
	if cur, _, _, err := s.Now(ctx, ch.ID, nil); err != nil || cur.Kind != KindFiller {
		t.Errorf("sin disco: %+v %v", cur, err)
	}
	cat.cat, cat.gone = full, nil
	if cur, _, _, _ := s.Now(ctx, ch.ID, nil); cur.ItemID != was.ItemID {
		t.Errorf("al volver: %+v, antes %+v", cur, was)
	}
}

// A quien no tiene la biblioteca de películas le salen como hueco, y lo
// siguiente es lo primero que sí puede ver.
func TestService_LoQueNoPuedeVerEsHueco(t *testing.T) {
	now := time.Date(2027, 3, 10, 22, 5, 0, 0, madrid)
	s, _, _, _ := newTestService(t, now)
	ctx := context.Background()
	ch, _ := s.Create(ctx, Channel{Name: "General", Template: TemplateGeneral, Options: Options{OnTheHour: true}})
	can := func(lib string) bool { return lib == "lib-s" }
	cur, off, next, err := s.Now(ctx, ch.ID, can)
	if err != nil || cur.Kind != KindFiller || cur.ItemID != "" || off != now.Sub(cur.Start) || next.Kind != KindEpisode {
		t.Errorf("ahora %+v (%v), luego %+v %v", cur, off, next, err)
	}
	slots, _ := s.Guide(ctx, ch.ID, now.Add(-22*time.Hour), now, can)
	for i, sl := range slots {
		if sl.Kind == KindMovie || i > 0 && sl.Kind == KindFiller && slots[i-1].Kind == KindFiller {
			t.Errorf("%+v", sl)
		}
	}
	if own, _, _, _ := s.Now(ctx, ch.ID, nil); own.Kind != KindMovie {
		t.Errorf("para los demás sigue: %+v", own)
	}
}

// Un canal creado antes que el contenido (o con el disco sin montar) arranca
// en cuanto hay algo; antes se quedaba en blanco hasta dos días.
func TestService_CanalCreadoSinContenidoArrancaAlHaberlo(t *testing.T) {
	s, cat, _, _ := newTestService(t, time.Date(2027, 3, 10, 21, 30, 0, 0, madrid))
	ctx := context.Background()
	full := cat.cat
	cat.cat = Catalog{}
	ch, _ := s.Create(ctx, Channel{Name: "Cine", Template: TemplateThematic})
	if cur, _, _, err := s.Now(ctx, ch.ID, nil); err != nil || cur.Kind != KindFiller {
		t.Fatalf("sin contenido: %+v %v", cur, err)
	}
	cat.cat = full
	if cur, _, next, err := s.Now(ctx, ch.ID, nil); err != nil || cur.ItemID == "" && next.ItemID == "" {
		t.Errorf("con contenido: %+v, luego %+v, %v", cur, next, err)
	}
}

// Al conocerse los créditos de más películas, hoy se queda como está y lo
// de después se rehace con la duración nueva.
func TestService_CreditosNuevosRehacenLoQueNoHaEmpezado(t *testing.T) {
	s, _, _, repo := newTestService(t, time.Date(2027, 3, 10, 12, 0, 0, 0, madrid))
	ctx := context.Background()
	ch, err := s.Create(ctx, Channel{Name: "Cine", Template: TemplateCinema, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Now(ctx, ch.ID, nil); err != nil {
		t.Fatal(err)
	}
	bus := event.NewBus(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer s.Listen(ctx, bus)()

	bus.Publish(event.Event{Type: event.MovieCreditsFound})

	deadline := time.Now().Add(5 * time.Second)
	for {
		days, err := repo.Days(ctx, ch.ID, "2027-03-09", "2027-03-11")
		if err != nil {
			t.Fatal(err)
		}
		if len(days) == 2 && days[1].Day == "2027-03-10" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("días guardados: %d, quería ayer y hoy", len(days))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
