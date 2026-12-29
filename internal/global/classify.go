package global

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const challengeDomain = "captcha-delivery.com"

// classifyStatus turns a non-2xx response into the matching upstream error.
func classifyStatus(resp *http.Response, body []byte) error {
	status := &upstream.StatusError{StatusCode: resp.StatusCode, Body: string(body[:min(len(body), maxLoggedBody)])}

	var reason string
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		reason = upstream.ReasonRateLimited
	case resp.StatusCode >= 500:
		reason = upstream.ReasonServerError
	case resp.StatusCode == http.StatusForbidden && isChallenge(resp.Header, body):
		reason = upstream.ReasonChallenged
	default:
		return status
	}
	return &upstream.UnavailableError{
		Reason:     reason,
		RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
		// Not wrapped: an outage must not also look like a definitive answer.
		Err: fmt.Errorf("%v: %s", status, status.Body),
	}
}

// isChallenge tells a bot-protection block from a 403 by Ubisoft itself.
func isChallenge(header http.Header, body []byte) bool {
	if header.Get("X-DD-B") != "" {
		return true
	}
	var challenge struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(body, &challenge) == nil {
		u, err := url.Parse(challenge.URL)
		if err != nil {
			return false
		}
		host := strings.ToLower(u.Hostname())
		return host == challengeDomain || strings.HasSuffix(host, "."+challengeDomain)
	}
	// Browsers get the challenge as a page. Ubisoft's own errors are JSON.
	return bytes.Contains(body, []byte(challengeDomain)) ||
		header.Get("X-DataDome") != "" && strings.HasPrefix(header.Get("Content-Type"), "text/html")
}

// parseRetryAfter accepts seconds or an HTTP date. It returns 0 when unknown.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.Atoi(value); err == nil {
		// The upper bound keeps the conversion from overflowing.
		return time.Duration(min(max(seconds, 0), 7*24*3600)) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(date.Sub(now), 0)
	}
	return 0
}
