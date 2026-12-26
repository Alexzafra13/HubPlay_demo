package iptv

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
)

// UpstreamCause dice por qué falló el proveedor de un canal, para que la web
// y la app de TV expliquen qué pasa en vez de un "no disponible" para todo.
type UpstreamCause int

const (
	// CauseUnknown: 5xx, códec raro, dirección bloqueada… sin nada útil que decir.
	CauseUnknown UpstreamCause = iota
	// CauseRejected: el proveedor no acepta la cuenta (caducada, bloqueada o
	// con el máximo de conexiones en uso).
	CauseRejected
	// CauseNotFound: el proveedor ya no tiene ese canal.
	CauseNotFound
	// CauseNoAnswer: no contesta, o tarda demasiado.
	CauseNoAnswer
)

// causeOfStatus clasifica el código HTTP del proveedor. 456 y 458 no son
// estándar: los usan los paneles Xtream para cuenta bloqueada y máximo de
// conexiones.
func causeOfStatus(status int) UpstreamCause {
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden,
		http.StatusUnavailableForLegalReasons, 456, 458:
		return CauseRejected
	case http.StatusNotFound, http.StatusGone:
		return CauseNotFound
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return CauseNoAnswer
	}
	return CauseUnknown
}

// CauseOf saca la causa de un error del proxy o del transmux.
func CauseOf(err error) UpstreamCause {
	var failed *transmuxFailedError
	var status *upstreamStatusError
	var netErr net.Error
	var opErr *net.OpError
	switch {
	case err == nil, errors.Is(err, ErrUnsafeUpstream), errors.Is(err, context.Canceled):
		return CauseUnknown
	case errors.As(err, &failed):
		return failed.cause
	case errors.As(err, &status):
		return causeOfStatus(status.status)
	case errors.Is(err, errUpstreamStalled),
		errors.As(err, &netErr) && netErr.Timeout(),
		errors.As(err, &opErr):
		return CauseNoAnswer
	}
	return CauseUnknown
}

// transmuxFailedError es ErrTransmuxFailed con su causa.
type transmuxFailedError struct{ cause UpstreamCause }

func (e *transmuxFailedError) Error() string        { return ErrTransmuxFailed.Error() }
func (e *transmuxFailedError) Is(target error) bool { return target == ErrTransmuxFailed }

var (
	// "HTTP error 403 Forbidden": lo escribe ffmpeg con cualquier código.
	ffmpegHTTPError = regexp.MustCompile(`HTTP error (\d{3})`)
	ffmpegNoAnswer  = regexp.MustCompile(`(?i)connection refused|connection timed out|failed to resolve hostname|network is unreachable|no route to host`)
)

// causeOfStderr saca la causa de lo último que escribió ffmpeg.
func causeOfStderr(tail string) UpstreamCause {
	if all := ffmpegHTTPError.FindAllStringSubmatch(tail, -1); len(all) > 0 {
		status, _ := strconv.Atoi(all[len(all)-1][1])
		return causeOfStatus(status)
	}
	if ffmpegNoAnswer.MatchString(tail) {
		return CauseNoAnswer
	}
	return CauseUnknown
}
