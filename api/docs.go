package api

import (
	"fmt"
	"net/http"
	"slices"
)

// APIDocs is the self-describing documentation served at the root route.
// Each endpoint's documentation lives next to its handler (profileDocs in
// profile.go, statsDocs in stats.go, ...); buildAPIDocs combines them.
type APIDocs struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	BaseURL     string            `json:"baseUrl"`
	Auth        string            `json:"authentication"`
	Envelope    EnvelopeDoc       `json:"responseEnvelope"`
	Platforms   map[string]string `json:"platforms"`
	Endpoints   []EndpointDoc     `json:"endpoints"`
}

// EnvelopeDoc describes the wrapper every endpoint (except "/") responds with.
type EnvelopeDoc struct {
	Description string            `json:"description"`
	Success     any               `json:"success"`
	Error       any               `json:"error"`
	Fields      map[string]string `json:"optionalFields"`
}

type EndpointDoc struct {
	Path           string        `json:"path"`
	Method         string        `json:"method"`
	Status         string        `json:"status"`
	Summary        string        `json:"summary"`
	RequiresAPIKey bool          `json:"requiresApiKey"`
	Description    string        `json:"description,omitempty"`
	QueryParams    []ParamDoc    `json:"queryParams,omitempty"`
	Body           *BodyDoc      `json:"body,omitempty"`
	Caching        string        `json:"caching,omitempty"`
	Notes          []string      `json:"notes,omitempty"`
	Example        *ExampleDoc   `json:"example,omitempty"`
	Responses      []ResponseDoc `json:"responses"`
}

type ParamDoc struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    string   `json:"required"`
	Description string   `json:"description"`
	Allowed     []string `json:"allowed,omitempty"`
	Example     string   `json:"example,omitempty"`
}

type BodyDoc struct {
	ContentType string     `json:"contentType"`
	Fields      []ParamDoc `json:"fields"`
	Example     any        `json:"example"`
}

type ExampleDoc struct {
	Request string `json:"request"`
	Curl    string `json:"curl"`
}

type ResponseDoc struct {
	Status      int    `json:"status"`
	Description string `json:"description"`
	Example     any    `json:"example,omitempty"`
}

const (
	statusStable         = "stable"
	statusPartial        = "partial"
	statusNotImplemented = "not_implemented"
)

// platforms lists the platform slugs accepted across the API.
var platforms = map[string]string{
	"uplay": "Ubisoft Connect (PC)",
	"psn":   "PlayStation Network",
	"xbl":   "Xbox Live",
}

var platformSlugs = []string{"uplay", "psn", "xbl"}

func errExample(msg string) Response { return Response{Success: false, Error: msg} }

func okExample(data any, msg string) Response {
	return Response{Success: true, Message: msg, Data: data}
}

func notImplementedResponses(msg string) []ResponseDoc {
	return []ResponseDoc{{Status: http.StatusNotImplemented, Description: "Endpoint is registered but not implemented yet", Example: errExample(msg)}}
}

// buildAPIDocs returns the API documentation. baseURL is derived from the
// incoming request so example URLs work wherever the server is reachable.
func buildAPIDocs(baseURL string) APIDocs {
	return APIDocs{
		Name:        "ubi-go",
		Description: "HTTP API in front of Ubisoft Services: profile lookup, player stats, statscards and player reports. Authentication against Ubisoft is handled by the server; clients authenticate with an API key in the X-Api-Key header.",
		BaseURL:     baseURL,
		Auth:        "Send your API key in the X-Api-Key header on every endpoint marked requiresApiKey. The server skips this check when IS_DEV_MODE is true.",
		Envelope: EnvelopeDoc{
			Description: "All endpoints except \"/\" respond with this JSON envelope. On success \"data\" holds the payload; on failure \"error\" holds a message.",
			Success:     okExample("<payload>", "<human readable message>"),
			Error:       errExample("<error message>"),
			Fields: map[string]string{
				"stale":    "true when the data is past its normal cache lifetime and served because Ubisoft is unavailable",
				"cachedAt": "when the data was fetched from Ubisoft (RFC 3339); only on cached results",
				"missing":  "/stats only: requested uids that could not be fetched because Ubisoft is unavailable",
			},
		},
		Platforms: platforms,
		Endpoints: documentAuth(slices.Concat(
			systemDocs(baseURL),
			profileDocs(baseURL),
			statsDocs(baseURL),
			reportDocs(baseURL),
		)),
	}
}

// requestBaseURL reconstructs scheme://host for the incoming request,
// honouring X-Forwarded-Proto when running behind a reverse proxy.
func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto == "http" || proto == "https" {
		scheme = proto
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}
