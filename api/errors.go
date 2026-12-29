package api

import (
	"alexanderthegreat96/ubi-go/internal/profile"
	"alexanderthegreat96/ubi-go/internal/report"
	"alexanderthegreat96/ubi-go/internal/stats"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// defaultRetryAfter is sent with a 503 when nobody knows how long it will last.
const defaultRetryAfter = 30 * time.Second

const (
	badGatewayMessage = "Ubisoft rejected the request or sent an unexpected response"
	noProfileMessage  = "No matching profile found"
	noCardMessage     = "No statscard data found for this UID"
)

func unavailableMessage(reason string) string {
	return fmt.Sprintf("Ubisoft is temporarily unavailable (%s) and there is no cached data for this request; retry later", reason)
}

// writeServiceError answers a request whose service call failed. The error is
// only logged: it can hold upstream bodies and internal details.
func (h *Handlers) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	// StatusError leaves the body out of its message, as it is meant for logs.
	var status *upstream.StatusError
	if errors.As(err, &status) && status.Body != "" {
		h.logger.Printf("%s %s: %v: %q", r.Method, r.URL.Path, err, status.Body)
	} else {
		h.logger.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	}

	unavailable, isUnavailable := upstream.AsUnavailable(err)
	var invalid *report.InvalidPayloadError
	switch {
	case isUnavailable:
		setRetryAfter(w, unavailable.RetryAfter)
		message := unavailableMessage(unavailable.Reason)
		if r.Method == http.MethodPost {
			message = fmt.Sprintf("Ubisoft is temporarily unavailable (%s); the request may not have been processed", unavailable.Reason)
		}
		WriteError(w, http.StatusServiceUnavailable, message)
	case errors.As(err, &invalid):
		WriteError(w, http.StatusBadRequest, invalid.Error())
	case errors.Is(err, profile.ErrNotFound):
		WriteError(w, http.StatusNotFound, noProfileMessage)
	case errors.Is(err, stats.ErrNotFound):
		WriteError(w, http.StatusNotFound, noCardMessage)
	default:
		WriteError(w, http.StatusBadGateway, badGatewayMessage)
	}
}

// setRetryAfter rounds up, so clients don't come back just too early.
func setRetryAfter(w http.ResponseWriter, wait time.Duration) {
	if wait <= 0 {
		wait = defaultRetryAfter
	}
	w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
}

// upstreamResponses documents the failures of every endpoint that asks Ubisoft.
func upstreamResponses() []ResponseDoc {
	return []ResponseDoc{
		{Status: http.StatusBadGateway, Description: "Ubisoft answered with an error, for example because an id is malformed", Example: errExample(badGatewayMessage)},
		{Status: http.StatusServiceUnavailable, Description: "Ubisoft can't be reached or blocks the server, and no cached data is available. The Retry-After header says how many seconds to wait. The reason is one of no_session, challenged, rate_limited, server_error, network.", Example: errExample(unavailableMessage(upstream.ReasonNetwork))},
	}
}
