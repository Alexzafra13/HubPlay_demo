package federation

import (
	"sync"
	"time"

	"hubplay/internal/clock"
)

// nonceWindow es lo máximo que puede valer un token desde que llega:
// ValidatePeerToken admite una caducidad de hasta TTL + margen, y la
// firma se sigue aceptando un margen más allá de ella.
const nonceWindow = peerTokenTTL + 2*peerTokenSkew

// nonceMaxPerWindow acota la memoria frente a un amigo hostil. Un uso
// normal no pasa de unos miles por ventana.
const nonceMaxPerWindow = 10_000

// nonceCache recuerda los nonces ya vistos para que un token capturado no
// sirva dos veces. Guarda dos ventanas y al cambiar tira la más vieja: un
// nonce se recuerda entre una y dos ventanas, siempre más de lo que vale
// su token, sin recorrer la lista en cada petición.
type nonceCache struct {
	clock clock.Clock

	mu            sync.Mutex
	current, last map[string]struct{}
	started       time.Time
}

func newNonceCache(clk clock.Clock) *nonceCache {
	return &nonceCache{clock: clk, current: map[string]struct{}{}, started: clk.Now()}
}

// checkAndStore apunta el nonce y dice si era nuevo. Uno vacío nunca lo es.
func (c *nonceCache) checkAndStore(nonce string) bool {
	if nonce == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.clock.Now()
	if now.Sub(c.started) >= nonceWindow || len(c.current) >= nonceMaxPerWindow {
		c.last, c.current, c.started = c.current, map[string]struct{}{}, now
	}
	_, inCurrent := c.current[nonce]
	_, inLast := c.last[nonce]
	if inCurrent || inLast {
		return false
	}
	c.current[nonce] = struct{}{}
	return true
}

func (c *nonceCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.current) + len(c.last)
}
