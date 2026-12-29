// Package upstream describes failures of the services Ubi-Go depends on, so
// every layer can tell "Ubisoft can't be reached right now" from "Ubisoft
// answered, and the answer is no".
package upstream

import (
	"errors"
	"fmt"
	"time"
)

// Reasons for an UnavailableError. They are safe to show to API clients.
const (
	ReasonNoSession   = "no_session"   // no usable Ubisoft session
	ReasonChallenged  = "challenged"   // blocked by bot protection
	ReasonRateLimited = "rate_limited" // 429
	ReasonServerError = "server_error" // 5xx
	ReasonNetwork     = "network"      // timeout, DNS, connection failure
)

// UnavailableError means Ubisoft could not answer. Cached data may be served
// instead, and the request can be retried after RetryAfter.
type UnavailableError struct {
	Reason     string
	RetryAfter time.Duration // 0 when unknown
	Err        error         // may be nil; for logs, not for API clients
}

func (e *UnavailableError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("ubisoft unavailable (%s)", e.Reason)
	}
	return fmt.Sprintf("ubisoft unavailable (%s): %v", e.Reason, e.Err)
}

func (e *UnavailableError) Unwrap() error { return e.Err }

// AsUnavailable returns the UnavailableError in err's chain, if there is one.
func AsUnavailable(err error) (*UnavailableError, bool) {
	var u *UnavailableError
	ok := errors.As(err, &u)
	return u, ok
}

// StatusError is a definitive non-2xx answer from Ubisoft, such as a 404. It
// must not be hidden behind cached data.
type StatusError struct {
	StatusCode int
	Body       string // for logs, not for API clients
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("ubisoft returned HTTP %d", e.StatusCode)
}
