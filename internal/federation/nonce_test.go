package federation

import (
	"strconv"
	"testing"
	"time"

	"hubplay/internal/clock"
)

func TestNonceCache_RejectsReplayAndEmpty(t *testing.T) {
	c := newNonceCache(&clock.Mock{CurrentTime: time.Now()})
	if !c.checkAndStore("a") || !c.checkAndStore("b") {
		t.Fatal("un nonce nuevo tiene que pasar")
	}
	if c.checkAndStore("a") {
		t.Error("el mismo nonce no puede valer dos veces")
	}
	if c.checkAndStore("") {
		t.Error("un nonce vacío no puede pasar")
	}
}

// Un token se acepta hasta un minuto después de caducar (margen de reloj):
// antes el nonce se olvidaba justo al caducar y en ese minuto se podía
// repetir.
func TestNonceCache_RemembersWhileTokenIsValid(t *testing.T) {
	clk := &clock.Mock{CurrentTime: time.Now()}
	c := newNonceCache(clk)
	clk.Advance(nonceWindow - time.Second) // justo antes de cambiar de ventana
	if !c.checkAndStore("a") {
		t.Fatal("nonce nuevo rechazado")
	}
	for range 6 {
		clk.Advance(peerTokenTTL / 5)
		if c.checkAndStore("a") {
			t.Fatal("se repitió un token que todavía vale")
		}
	}
	clk.Advance(2 * nonceWindow)
	c.checkAndStore("b")
	clk.Advance(nonceWindow)
	c.checkAndStore("c")
	if c.size() != 2 {
		t.Errorf("quedan %d nonces, want 2: los viejos no se han olvidado", c.size())
	}
}

func TestNonceCache_BoundedMemory(t *testing.T) {
	c := newNonceCache(&clock.Mock{CurrentTime: time.Now()})
	for i := range 3*nonceMaxPerWindow + 1 {
		c.checkAndStore(strconv.Itoa(i))
	}
	if c.size() > 2*nonceMaxPerWindow {
		t.Errorf("%d nonces en memoria, want <= %d", c.size(), 2*nonceMaxPerWindow)
	}
	if c.checkAndStore(strconv.Itoa(3 * nonceMaxPerWindow)) {
		t.Error("el último nonce se ha olvidado")
	}
}
