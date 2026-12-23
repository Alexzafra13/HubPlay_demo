package addons

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"hubplay/internal/imaging"
)

// Un add-on puede no responder por causas ajenas: en España, en horario de
// fútbol, las operadoras cortan IPs de Cloudflare y devuelven un
// certificado falso (Torrentio dejó de responder un domingo a las 16:13).
// Se distingue "no lo tiene" de "no se pudo hablar con él", se dice por
// qué, y no se le pregunta cada segundo. El certificado falso se rechaza:
// eso no se toca.

// Por qué no responde un add-on.
const (
	FailTLS         = "tls"          // certificado no válido: posible bloqueo de la operadora
	FailTimeout     = "timeout"      // no contesta a tiempo
	FailRateLimited = "rate_limited" // 429
	FailServer      = "server"       // 5xx
	FailNetwork     = "network"      // conexión rechazada, DNS…
	FailOther       = "other"        // otro estado HTTP o respuesta rara
)

// failReason: el motivo de un error de un add-on.
func failReason(err error) string {
	var cv *tls.CertificateVerificationError
	var hn x509.HostnameError
	var ua x509.UnknownAuthorityError
	var ci x509.CertificateInvalidError
	var se *imaging.StatusError
	var ne net.Error
	switch {
	case errors.As(err, &cv), errors.As(err, &hn), errors.As(err, &ua), errors.As(err, &ci):
		return FailTLS
	case errors.Is(err, ErrRateLimited):
		return FailRateLimited
	case errors.As(err, &se) && se.Code == http.StatusTooManyRequests:
		return FailRateLimited
	case errors.As(err, &se) && se.Code >= 500:
		return FailServer
	case errors.As(err, &se):
		return FailOther
	case errors.As(err, &ne) && ne.Timeout():
		return FailTimeout
	case errors.As(err, &ne):
		return FailNetwork
	}
	return FailOther
}

// manifestBackoff: tras fallos seguidos, cuánto esperar para volver a
// pedir el manifest (antes, cada segundo: 192 avisos en 3 min).
var manifestBackoff = []time.Duration{30 * time.Second, time.Minute, 5 * time.Minute}

func backoff(fails int) time.Duration {
	return manifestBackoff[min(max(fails, 1), len(manifestBackoff))-1]
}

// errAddonDown: no se le pregunta, falló hace poco.
var errAddonDown = errors.New("addon caído hace poco: se espera antes de volver a preguntar")

// downNow: falló hace menos de su espera. Sin s.mu.
func (s *Service) downNow(manifestURL string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.health[manifestURL]
	return h != nil && h.fails > 0 && s.now().Sub(h.lastErrAt) < backoff(h.fails)
}

// addonHealth: cómo le va a un add-on (Admin → Fuentes).
type addonHealth struct {
	lastOK    time.Time
	lastErrAt time.Time
	lastErr   string
	reason    string
	fails     int // seguidos
}

// Health: lo que se ve en Admin → Fuentes.
type Health struct {
	LastOK    *time.Time `json:"last_ok,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	LastErrAt *time.Time `json:"last_error_at,omitempty"`
	// Reason: Fail*; el texto para el admin lo pone la web.
	Reason string `json:"reason,omitempty"`
	// Failing: el último intento falló.
	Failing bool `json:"failing"`
}

// noteOK / noteFail: con s.mu tomado.
func (s *Service) noteOK(manifestURL string) {
	h := s.healthOf(manifestURL)
	h.lastOK, h.fails = s.now(), 0
}

func (s *Service) noteFail(manifestURL string, err error) int {
	h := s.healthOf(manifestURL)
	h.lastErrAt, h.lastErr, h.reason = s.now(), err.Error(), failReason(err)
	h.fails++
	return h.fails
}

// noteStreamFail: falló al pedir fuentes. Lo marca caído, pero la espera
// del manifest no avanza dos pasos por el mismo corte.
func (s *Service) noteStreamFail(manifestURL string, err error) {
	h := s.healthOf(manifestURL)
	h.lastErrAt, h.lastErr, h.reason = s.now(), err.Error(), failReason(err)
	h.fails = max(h.fails, 1)
}

func (s *Service) healthOf(manifestURL string) *addonHealth {
	h := s.health[manifestURL]
	if h == nil {
		h = &addonHealth{}
		s.health[manifestURL] = h
	}
	return h
}

// HealthOf: con s.mu tomado.
func (s *Service) healthSnapshot(manifestURL string) Health {
	h := s.health[manifestURL]
	if h == nil {
		return Health{}
	}
	out := Health{LastError: h.lastErr, Reason: h.reason, Failing: h.fails > 0}
	if !h.lastOK.IsZero() {
		t := h.lastOK
		out.LastOK = &t
	}
	if !h.lastErrAt.IsZero() {
		t := h.lastErrAt
		out.LastErrAt = &t
	}
	return out
}

// FailedAddon: uno que no respondió al pedir fuentes, y por qué.
type FailedAddon struct {
	Addon  string `json:"addon"`
	Reason string `json:"reason"`
}

// addonLabel: su nombre, o el host si nunca dio el manifest.
func addonLabel(manifestURL string, m Manifest) string {
	if m.Name != "" {
		return m.Name
	}
	if u, err := url.Parse(manifestURL); err == nil {
		return u.Host
	}
	return ""
}
