package auth

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// errTicketRefused means Ubisoft rejected a rememberMeTicket for good.
var errTicketRefused = errors.New("rememberMeTicket refused (401)")

// statusError maps a non-200 answer of the session endpoint to an
// UnavailableError. The body is only inspected, never quoted: it may hold tickets.
func statusError(status int, retryAfter string, body []byte) error {
	u := &upstream.UnavailableError{
		Reason:     upstream.ReasonNoSession,
		RetryAfter: parseRetryAfter(retryAfter),
		Err:        fmt.Errorf("session endpoint returned %d", status),
	}
	switch {
	case status == http.StatusTooManyRequests:
		u.Reason = upstream.ReasonRateLimited
	case status >= 500:
		u.Reason = upstream.ReasonServerError
	case bytes.Contains(body, []byte("captcha-delivery.com")):
		u.Reason = upstream.ReasonChallenged
	case status == http.StatusForbidden && !isUbisoftError(body):
		u.Reason = upstream.ReasonChallenged
	}
	return u
}

// isUbisoftError tells a 403 from Ubisoft itself, such as a banned account, from
// one sent by the bot protection in front of it.
func isUbisoftError(body []byte) bool {
	var e struct {
		ErrorCode any `json:"errorCode"`
	}
	return json.Unmarshal(body, &e) == nil && e.ErrorCode != nil
}

// parseRetryAfter accepts both forms of the header and returns 0 when unknown.
func parseRetryAfter(value string) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(min(seconds, int(maxRetryAfter/time.Second))) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return min(max(time.Until(at), 0), maxRetryAfter)
	}
	return 0
}

func networkError(err error) error {
	return &upstream.UnavailableError{Reason: upstream.ReasonNetwork, Err: err}
}

// toUnavailable gives any login failure a reason.
func toUnavailable(err error) *upstream.UnavailableError {
	if u, ok := upstream.AsUnavailable(err); ok {
		return u
	}
	reason := upstream.ReasonNoSession
	if errors.Is(err, context.DeadlineExceeded) {
		reason = upstream.ReasonNetwork
	}
	return &upstream.UnavailableError{Reason: reason, Err: err}
}
