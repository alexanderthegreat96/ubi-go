package api

import (
	"alexanderthegreat96/ubi-go/internal/apikeys"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serve(h http.Handler, method, path, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if key != "" {
		req.Header.Set("X-Api-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestServer_APIKeyAuth(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	path := filepath.Join(t.TempDir(), "keys.json")
	store := apikeys.NewStore(path)
	h := NewServer(logger, nil, nil, nil, nil, store, 0).Handler()

	if w := serve(h, http.MethodGet, "/games", "anything"); w.Code != http.StatusUnauthorized {
		t.Errorf("no keys stored: got %d, want 401", w.Code)
	}

	// Added while the server is running.
	created, err := store.Add("bot")
	if err != nil {
		t.Fatal(err)
	}

	// /games answers 501 once a request gets past authentication.
	tests := []struct {
		method, path, key string
		want              int
	}{
		{http.MethodGet, "/games", "", http.StatusUnauthorized},
		{http.MethodGet, "/games", "wrong", http.StatusUnauthorized},
		{http.MethodGet, "/games", created.Key, http.StatusNotImplemented},
		{http.MethodGet, "/profile", "", http.StatusUnauthorized},
		{http.MethodGet, "/stats", "", http.StatusUnauthorized},
		{http.MethodGet, "/statscard", "", http.StatusUnauthorized},
		{http.MethodPost, "/report", "", http.StatusUnauthorized},
		{http.MethodGet, "/username/check", "", http.StatusUnauthorized},
		{http.MethodGet, "/nope", "", http.StatusUnauthorized},
		{http.MethodGet, "/", "", http.StatusOK},
		{http.MethodGet, "/health", "", http.StatusOK},
		{http.MethodOptions, "/games", "", http.StatusOK},
	}
	for _, tt := range tests {
		if w := serve(h, tt.method, tt.path, tt.key); w.Code != tt.want {
			t.Errorf("%s %s with key %q: got %d, want %d", tt.method, tt.path, tt.key, w.Code, tt.want)
		}
	}

	if allowed := serve(h, http.MethodOptions, "/games", "").Header().Get("Access-Control-Allow-Headers"); !strings.Contains(allowed, "X-Api-Key") {
		t.Errorf("CORS does not allow X-Api-Key: %q", allowed)
	}

	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := serve(h, http.MethodGet, "/games", created.Key); w.Code != http.StatusInternalServerError {
		t.Errorf("corrupt key file: got %d, want 500", w.Code)
	}
}

func TestServer_AuthDisabled(t *testing.T) {
	h := NewServer(log.New(io.Discard, "", 0), nil, nil, nil, nil, nil, 0).Handler()
	if w := serve(h, http.MethodGet, "/games", ""); w.Code != http.StatusNotImplemented {
		t.Errorf("got %d, want 501", w.Code)
	}
}

func TestBuildAPIDocs_DocumentsAPIKey(t *testing.T) {
	for _, e := range buildAPIDocs("http://localhost").Endpoints {
		if e.RequiresAPIKey == publicPaths[e.Path] {
			t.Errorf("%s: requiresApiKey = %v", e.Path, e.RequiresAPIKey)
		}
		if e.Example != nil && strings.Contains(e.Example.Curl, "X-Api-Key") != e.RequiresAPIKey {
			t.Errorf("%s: wrong curl example %q", e.Path, e.Example.Curl)
		}
	}
}
