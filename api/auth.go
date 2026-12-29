package api

import (
	"log"
	"net/http"
	"strings"
)

const apiKeyHeader = "X-Api-Key"

// publicPaths need no API key: the docs explain how to authenticate, and
// health checks usually cannot send headers. Paths must match exactly.
var publicPaths = map[string]bool{
	"/":       true,
	"/health": true,
	"/ready":  true,
}

// KeyValidator reports whether an API key is known.
type KeyValidator interface {
	Valid(key string) (bool, error)
}

// APIKeyMiddleware rejects requests to non-public paths unless they carry a
// known key in the X-Api-Key header.
func APIKeyMiddleware(keys KeyValidator, logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if publicPaths[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}

			valid, err := keys.Valid(r.Header.Get(apiKeyHeader))
			if err != nil {
				logger.Printf("API key check failed: %v", err)
				WriteError(w, http.StatusInternalServerError, "Unable to verify API key")
				return
			}
			if !valid {
				WriteError(w, http.StatusUnauthorized, invalidKeyMessage)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

const invalidKeyMessage = "Missing or invalid API key; send it in the " + apiKeyHeader + " header"

// documentAuth adds the API key to the curl example and the 401 response to
// the docs of every endpoint that needs a key.
func documentAuth(endpoints []EndpointDoc) []EndpointDoc {
	for i := range endpoints {
		e := &endpoints[i]
		if publicPaths[e.Path] {
			continue
		}
		e.RequiresAPIKey = true
		if e.Example != nil {
			e.Example.Curl = strings.Replace(e.Example.Curl, "curl ", "curl -H \""+apiKeyHeader+": <key>\" ", 1)
		}
		e.Responses = append(e.Responses, ResponseDoc{
			Status:      http.StatusUnauthorized,
			Description: "API key missing or unknown",
			Example:     errExample(invalidKeyMessage),
		})
	}
	return endpoints
}
