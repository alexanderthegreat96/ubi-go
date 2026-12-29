package api

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"encoding/json"
	"net/http"
	"time"
)

type Response struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`

	// Stale marks cached data past its normal lifetime, served because Ubisoft
	// is unavailable. CachedAt (RFC 3339) is set for any cached result.
	Stale    bool   `json:"stale,omitempty"`
	CachedAt string `json:"cachedAt,omitempty"`

	// Missing lists the profiles /stats could not get because of an outage.
	Missing []string `json:"missing,omitempty"`
}

func WriteJSON(w http.ResponseWriter, statusCode int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(data)
}

func WriteSuccess(w http.ResponseWriter, statusCode int, data interface{}, message string) {
	resp := Response{
		Success: true,
		Message: message,
		Data:    data,
	}
	WriteJSON(w, statusCode, resp)
}

// writeCacheable is WriteSuccess for a result that may come from the cache.
func writeCacheable(w http.ResponseWriter, data any, freshness cache.Freshness, message string) {
	resp := Response{Success: true, Message: message, Data: data, Stale: freshness.Stale}
	if freshness.Cached && !freshness.CachedAt.IsZero() {
		resp.CachedAt = freshness.CachedAt.UTC().Format(time.RFC3339)
	}
	WriteJSON(w, http.StatusOK, resp)
}

func WriteError(w http.ResponseWriter, statusCode int, err string) {
	resp := Response{
		Success: false,
		Error:   err,
	}
	WriteJSON(w, statusCode, resp)
}
