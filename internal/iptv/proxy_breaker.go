package iptv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

// ErrCircuitOpen is returned by the proxy when the per-channel
// circuit breaker is open and refusing further upstream attempts.
// Wrapped by a CircuitOpenError that carries the remaining cooldown.
var ErrCircuitOpen = errors.New("iptv: circuit open")

// CircuitOpenError carries the channel and remaining cooldown so the
// HTTP layer can render a Retry-After header.
type CircuitOpenError struct {
	ChannelID  string
	RetryAfter time.Duration
}

func (e *CircuitOpenError) Error() string {
	return fmt.Sprintf("circuit open for channel %s, retry in %s",
		e.ChannelID, e.RetryAfter.Round(time.Second))
}

func (e *CircuitOpenError) Unwrap() error { return ErrCircuitOpen }

// writeCircuitOpenResponse renders a 503 with Retry-After. Only safe
// to call before any other body has been written to w.
func writeCircuitOpenResponse(w http.ResponseWriter, retryAfter time.Duration) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, "upstream unavailable, retry later\n")
}

// BreakerState exposes the per-channel breaker state for observability
// (admin dashboard). Returns ("closed", 0) for unknown channels.
func (p *StreamProxy) BreakerState(channelID string) (string, time.Duration) {
	if p.breaker == nil {
		return "closed", 0
	}
	return p.breaker.State(channelID)
}

// Breaker returns the per-channel circuit breaker as a ChannelGate so
// callers in the same wiring (notably the TransmuxManager) can punch
// the same gate this proxy uses. Returning the interface (not the
// unexported *channelBreaker) keeps the cross-package contract clean
// and lets main.go wire one breaker instance into both planes:
// failures recorded by the transmux session manager visibly close the
// breaker for subsequent proxy attempts on the same channel, and vice
// versa, so a dead upstream stops getting hammered from either entry
// point.
func (p *StreamProxy) Breaker() ChannelGate {
	if p.breaker == nil {
		return nil
	}
	return p.breaker
}

// reportOutcome records a proxy attempt against the channel's health.
// Client-initiated cancellations are filtered out: if the user hit
// stop / closed the tab, the upstream wasn't necessarily broken, and
// counting that as a failure would pile bogus counts on every channel
// every time a viewer clicks away. The fetchCtx is the context passed
// to the fetch; ctx.Err() distinguishes "cancelled" (don't record)
// from other failures.
func (p *StreamProxy) reportOutcome(ctx, fetchCtx context.Context, channelID string, err error) {
	if channelID == "" {
		return
	}
	if err == nil {
		// Tick the circuit breaker before the DB-backed reporter so a
		// freshly recovered channel closes its breaker even if the
		// reporter is nil (tests) or slow.
		p.breaker.RecordSuccess(channelID)
		if p.reporter != nil {
			p.reporter.RecordProbeSuccess(ctx, channelID)
		}
		return
	}
	// Client disconnect / explicit cancellation should not pollute the
	// health counter NOR the breaker. If the fetch context was cancelled
	// because the REQUEST context was cancelled (the viewer navigated
	// away) we swallow the outcome — counting it would punish zapping.
	if errors.Is(err, context.Canceled) || errors.Is(fetchCtx.Err(), context.Canceled) {
		return
	}
	// A DeadlineExceeded we DO count — it means upstream took longer
	// than our transport timeout, which is a real operational issue.
	p.breaker.RecordFailure(channelID)
	if p.reporter != nil {
		p.reporter.RecordProbeFailure(ctx, channelID, err)
	}
}
