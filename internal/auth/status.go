package auth

import (
	"time"
)

// Status is a snapshot of the session for health reporting. It holds no secrets.
type Status struct {
	SessionValid bool      // a usable session is loaded
	ExpiresAt    time.Time // zero when there is no session
	LastError    string    // reason of the last failed renewal (upstream.Reason*), "" when healthy
	NextAttempt  time.Time // when a login may be tried again; zero when not backing off
}

// Status reports the current session state without blocking on a running login.
func (a *Auth) Status() Status {
	current := a.session()
	status := Status{
		SessionValid: !a.isExpired(&current),
		ExpiresAt:    expiryOf(&current),
	}

	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	// A failed early renewal matters too: the session still works, but not for long.
	for _, b := range []*backoff{&a.login, &a.renew} {
		if b.reason == "" {
			continue
		}
		status.LastError = b.reason
		if b.remaining() > 0 {
			status.NextAttempt = b.until
		}
		break
	}
	return status
}
