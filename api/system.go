package api

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func (h *Handlers) RootAPIInfo(w http.ResponseWriter, r *http.Request) {
	// "/" is a catch-all pattern in net/http; only serve docs on the exact root.
	if r.URL.Path != "/" {
		WriteError(w, http.StatusNotFound, fmt.Sprintf("Endpoint not found: %s. See / for the list of endpoints", r.URL.Path))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		WriteError(w, http.StatusMethodNotAllowed, "Method not allowed; use GET")
		return
	}
	// Pretty-printed and without HTML escaping so "<placeholder>" values and
	// curl examples stay readable in a browser.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(buildAPIDocs(requestBaseURL(r)))
}

func (h *Handlers) HealthCheck(w http.ResponseWriter, r *http.Request) {
	WriteSuccess(w, http.StatusOK, map[string]string{"status": "healthy"}, "Server is running")
}

// Readiness is the payload of /ready. LastError is one of the upstream.Reason
// values, never an error text.
type Readiness struct {
	SessionValid bool       `json:"sessionValid"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	LastError    string     `json:"lastError,omitempty"`
	NextAttempt  *time.Time `json:"nextAttempt,omitempty"`
}

const notReadyMessage = "No valid Ubisoft session; only cached data can be served"

func (h *Handlers) ReadyCheck(w http.ResponseWriter, r *http.Request) {
	status := h.authService.Status()
	readiness := Readiness{
		SessionValid: status.SessionValid,
		ExpiresAt:    optionalTime(status.ExpiresAt),
		LastError:    status.LastError,
		NextAttempt:  optionalTime(status.NextAttempt),
	}
	if status.SessionValid {
		WriteSuccess(w, http.StatusOK, readiness, "Ubisoft session is valid")
		return
	}
	// A past or unknown attempt time falls back to the default.
	setRetryAfter(w, time.Until(status.NextAttempt))
	WriteJSON(w, http.StatusServiceUnavailable, Response{Error: notReadyMessage, Data: readiness})
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC().Truncate(time.Second)
	return &t
}

func (h *Handlers) GetGames(w http.ResponseWriter, r *http.Request) {
	WriteError(w, http.StatusNotImplemented, "Games endpoint not yet implemented")
}

func (h *Handlers) CheckUsernameAvailability(w http.ResponseWriter, r *http.Request) {
	WriteError(w, http.StatusNotImplemented, "Username availability check not yet implemented")
}

func systemDocs(baseURL string) []EndpointDoc {
	exampleTime := time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)
	return []EndpointDoc{
		{
			Path:    "/",
			Method:  http.MethodGet,
			Status:  statusStable,
			Summary: "API documentation (this document)",
			Notes:   []string{"Returned raw, without the response envelope.", "Any unknown path returns 404 with the standard error envelope."},
			Example: &ExampleDoc{Request: "GET /", Curl: fmt.Sprintf("curl %s/", baseURL)},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "This documentation"},
				{Status: http.StatusNotFound, Description: "Unknown path", Example: errExample("Endpoint not found: /does-not-exist. See / for the list of endpoints")},
				{Status: http.StatusMethodNotAllowed, Description: "Method other than GET/HEAD", Example: errExample("Method not allowed; use GET")},
			},
		},
		{
			Path:        "/health",
			Method:      "ANY",
			Status:      statusStable,
			Summary:     "Liveness check",
			Description: "Returns 200 while the HTTP server is up. Does not check Ubisoft connectivity or cache health; see /ready for the Ubisoft session.",
			Example:     &ExampleDoc{Request: "GET /health", Curl: fmt.Sprintf("curl %s/health", baseURL)},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "Server is running", Example: okExample(map[string]string{"status": "healthy"}, "Server is running")},
			},
		},
		{
			Path:        "/ready",
			Method:      "ANY",
			Status:      statusStable,
			Summary:     "Ubisoft session check",
			Description: "Returns 200 while the server has a valid Ubisoft session and 503 while it does not. Meant for alerts and dashboards.",
			Notes: []string{
				"A server that is not ready still serves cached data. Do not use this endpoint to restart the container or to take the server out of rotation; use /health for that.",
				"lastError is one of no_session, challenged, rate_limited, server_error, network. nextAttempt is when the server may try to log in again. Both are left out when there is nothing to report.",
			},
			Example: &ExampleDoc{Request: "GET /ready", Curl: fmt.Sprintf("curl %s/ready", baseURL)},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "Session is valid", Example: okExample(Readiness{SessionValid: true, ExpiresAt: &exampleTime}, "Ubisoft session is valid")},
				{Status: http.StatusServiceUnavailable, Description: "No valid session; data says why", Example: Response{Error: notReadyMessage, Data: Readiness{LastError: upstream.ReasonChallenged, NextAttempt: &exampleTime}}},
			},
		},
		{
			Path:      "/games",
			Method:    http.MethodGet,
			Status:    statusNotImplemented,
			Summary:   "List supported games (planned)",
			Responses: notImplementedResponses("Games endpoint not yet implemented"),
		},
		{
			Path:      "/username/check",
			Method:    http.MethodGet,
			Status:    statusNotImplemented,
			Summary:   "Check username availability (planned)",
			Responses: notImplementedResponses("Username availability check not yet implemented"),
		},
	}
}
