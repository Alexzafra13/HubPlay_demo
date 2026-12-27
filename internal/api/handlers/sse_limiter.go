package handlers

import (
	"errors"
	"sync"
)

// Defaults dimensionados para un servidor self-hosted: un hogar de ~10
// usuarios con 2-3 pestañas cada uno cabe bajo 100 global, y un solo
// usuario abriendo más de 5 /me/events concurrentes es casi con seguridad
// un bucle de reconexión descontrolado y no uso legítimo.
const (
	DefaultSSEGlobalMax  = 100
	DefaultSSEPerUserMax = 5
)

// ErrSSEGlobalCap y ErrSSEPerUserCap permiten a los callers distinguir "el
// servidor está saturado" de "este usuario nos está martilleando"; hoy
// ambos se exponen como el mismo 503 al cliente, pero la distinción importa
// para logs / futura telemetría por-usuario.
var (
	ErrSSEGlobalCap  = errors.New("sse: global connection cap reached")
	ErrSSEPerUserCap = errors.New("sse: per-user connection cap reached")
)

// SSELimiter acota las conexiones concurrentes de Server-Sent Events. Una
// instancia es compartida por cada handler SSE (events,
// admin_logs, auth_device) para que el cap global sea de verdad global — contado a
// través de superficies, no por-handler.
//
// Cada conexión SSE además suscribe 1-20 callbacks al event bus y retiene
// una goroutine + canal con buffer; sin un cap, un cliente malicioso o con
// bug puede abrir miles y agotar tanto la memoria como la latencia de
// dispatch del bus.
type SSELimiter struct {
	globalMax  int
	perUserMax int

	mu      sync.Mutex
	global  int
	perUser map[string]int
}

func NewSSELimiter(globalMax, perUserMax int) *SSELimiter {
	if globalMax <= 0 {
		globalMax = DefaultSSEGlobalMax
	}
	if perUserMax <= 0 {
		perUserMax = DefaultSSEPerUserMax
	}
	return &SSELimiter{
		globalMax:  globalMax,
		perUserMax: perUserMax,
		perUser:    make(map[string]int),
	}
}

// Acquire reserva un slot de conexión para userID. La función release
// devuelta es idempotente — los callers pueden hacerle defer sin
// preocuparse de un doble decremento. Un userID vacío cuenta sólo hacia el
// cap global (sin tracking por-usuario); los callers actuales siempre
// aportan claims.UserID, pero la excepción mantiene la API usable para
// cualquier futura superficie SSE no autenticada.
func (l *SSELimiter) Acquire(userID string) (release func(), err error) {
	l.mu.Lock()
	if l.global >= l.globalMax {
		l.mu.Unlock()
		return nil, ErrSSEGlobalCap
	}
	if userID != "" && l.perUser[userID] >= l.perUserMax {
		l.mu.Unlock()
		return nil, ErrSSEPerUserCap
	}
	l.global++
	if userID != "" {
		l.perUser[userID]++
	}
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.global--
			if userID != "" {
				l.perUser[userID]--
				if l.perUser[userID] <= 0 {
					delete(l.perUser, userID)
				}
			}
			l.mu.Unlock()
		})
	}, nil
}
