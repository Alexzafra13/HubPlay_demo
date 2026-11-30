package authhandler

import (
	"errors"
	"fmt"
	"testing"

	"hubplay/internal/domain"
)

// Clasificaba por texto ("invalid credentials", "inactive"…) que el
// servicio de login no usa: todos los fallos salían como "other".
func TestClassifyAuthError(t *testing.T) {
	cases := map[error]string{
		fmt.Errorf("login: %w", domain.ErrInvalidPassword):                               "wrong_password",
		fmt.Errorf("login: %w", domain.ErrAccountDisabled):                               "user_disabled",
		fmt.Errorf("login: %w", domain.ErrAccessExpired):                                 "access_expired",
		fmt.Errorf("too many failed attempts, try again later: %w", domain.ErrForbidden): "rate_limited",
		errors.New("db down"): "other",
		nil:                   "",
	}
	for err, want := range cases {
		if got := classifyAuthError(err); got != want {
			t.Errorf("classifyAuthError(%v) = %q, want %q", err, got, want)
		}
	}
}
