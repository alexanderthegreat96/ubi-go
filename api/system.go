package api

import (
	"encoding/json"
	"fmt"
	"net/http"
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

func (h *Handlers) GetGames(w http.ResponseWriter, r *http.Request) {
	WriteError(w, http.StatusNotImplemented, "Games endpoint not yet implemented")
}

func (h *Handlers) CheckUsernameAvailability(w http.ResponseWriter, r *http.Request) {
	WriteError(w, http.StatusNotImplemented, "Username availability check not yet implemented")
}

func systemDocs(baseURL string) []EndpointDoc {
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
			Description: "Returns 200 while the HTTP server is up. Does not check Ubisoft connectivity or cache health.",
			Example:     &ExampleDoc{Request: "GET /health", Curl: fmt.Sprintf("curl %s/health", baseURL)},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "Server is running", Example: okExample(map[string]string{"status": "healthy"}, "Server is running")},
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
