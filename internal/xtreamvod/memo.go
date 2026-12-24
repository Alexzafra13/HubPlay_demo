package xtreamvod

import (
	"context"
	"sync"
	"time"
)

// retryAfter: tras un fallo, lo que se espera para volver a pedir.
const retryAfter = time.Minute

// memo recuerda algo que tarda en bajar. Lo pide una sola vez aunque lo
// esperen varios y, si ya lo tenía, da lo viejo mientras lo renueva. La
// descarga no se corta si quien la pidió se va: le sirve al siguiente.
type memo[T any] struct {
	ttl  time.Duration
	load func(context.Context) (T, error)

	mu    sync.Mutex
	val   T
	ok    bool
	at    time.Time
	err   error
	errAt time.Time
	run   chan struct{} // cerrado al acabar la descarga en marcha
}

// loadTimeout: la lista entera de una cuenta grande son decenas de MB.
const loadTimeout = 3 * time.Minute

func newMemo[T any](ttl time.Duration, load func(context.Context) (T, error)) *memo[T] {
	return &memo[T]{ttl: ttl, load: load}
}

// warm la pide si hace falta, sin esperarla.
func (m *memo[T]) warm() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.start()
}

// start: con m.mu tomado.
func (m *memo[T]) start() {
	if m.run != nil || m.ok && time.Since(m.at) < m.ttl || m.err != nil && time.Since(m.errAt) < retryAfter {
		return
	}
	done := make(chan struct{})
	m.run = done
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
		defer cancel()
		v, err := m.load(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil {
			m.err, m.errAt = err, time.Now()
		} else {
			m.val, m.ok, m.at, m.err = v, true, time.Now(), nil
		}
		m.run = nil
		close(done)
	}()
}

func (m *memo[T]) get(ctx context.Context) (T, error) {
	m.mu.Lock()
	m.start()
	run := m.run
	if m.ok || run == nil {
		defer m.mu.Unlock()
		return m.result()
	}
	m.mu.Unlock()
	select {
	case <-run:
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.result()
}

func (m *memo[T]) result() (T, error) {
	if m.ok {
		return m.val, nil
	}
	return m.val, m.err
}

// peek: lo que haya, sin pedir nada.
func (m *memo[T]) peek() (T, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.val, m.ok
}
