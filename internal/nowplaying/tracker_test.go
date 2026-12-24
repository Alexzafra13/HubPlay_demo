package nowplaying

import (
	"testing"
	"time"

	"hubplay/internal/clock"
)

func setup() (*Tracker, *clock.Mock) {
	clk := &clock.Mock{CurrentTime: time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)}
	return New(clk), clk
}

func film(user string) Key { return Key{UserID: user, Kind: KindItem, ID: "film"} }

func TestTracker_SeVaSinAvisos(t *testing.T) {
	tr, clk := setup()
	tr.Seen(Playing{Key: film("ana")})
	for range 3 {
		clk.Advance(30 * time.Second)
		tr.Seen(Playing{Key: film("ana")})
	}
	got := tr.List()
	if len(got) != 1 || clk.Now().Sub(got[0].StartedAt) != 90*time.Second {
		t.Fatalf("con avisos debe seguir, y desde que empezó: %+v", got)
	}
	clk.Advance(ttl + time.Second)
	if got := tr.List(); len(got) != 0 {
		t.Fatalf("sin avisos debe irse: %+v", got)
	}
}

// Una película entera puede ir en una sola respuesta, sin más peticiones.
func TestTracker_RespuestaAbiertaNoCaduca(t *testing.T) {
	tr, clk := setup()
	done := tr.Serve(film("ana"))
	clk.Advance(2 * time.Hour)
	if got := tr.List(); len(got) != 1 || !got[0].Served {
		t.Fatalf("con la respuesta abierta debe seguir: %+v", got)
	}
	done()
	if len(tr.List()) != 1 {
		t.Fatal("al cerrar la respuesta queda el margen de siempre")
	}
	clk.Advance(ttl + time.Second)
	if len(tr.List()) != 0 {
		t.Fatal("debía caducar")
	}
}

func TestTracker_PosicionSolaNoEsServir(t *testing.T) {
	tr, _ := setup()
	tr.Position(film("ana"), 42)
	if got := tr.List(); len(got) != 1 || got[0].Served || got[0].PositionTicks != 42 {
		t.Fatalf("got %+v", got)
	}
	tr.Serve(film("ana"))()
	if got := tr.List(); !got[0].Served || got[0].PositionTicks != 42 {
		t.Fatalf("servir no debe perder la posición: %+v", got)
	}
}

func TestTracker_AlCerrarSeVaAunqueQuedeLaRespuesta(t *testing.T) {
	tr, _ := setup()
	done := tr.Serve(film("ana"))
	tr.Serve(film("luis"))()
	tr.Left(film("ana"))
	done()
	if got := tr.List(); len(got) != 1 || got[0].UserID != "luis" {
		t.Fatalf("got %+v", got)
	}
}
