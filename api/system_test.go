package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthCheck(t *testing.T) {
	h := newTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	h.HealthCheck(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	var resp Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	if !resp.Success {
		t.Error("expected success=true")
	}
}

func TestCheckUsernameAvailability_NotImplemented(t *testing.T) {
	h := newTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/username-check", nil)
	w := httptest.NewRecorder()
	h.CheckUsernameAvailability(w, req)

	if w.Code != http.StatusNotImplemented {
		t.Errorf("expected 501, got %d", w.Code)
	}
}

func TestGetGames_NotImplemented(t *testing.T) {
	h := newTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/games", nil)
	w := httptest.NewRecorder()
	h.GetGames(w, req)

	if w.Code != http.StatusNotImplemented {
		t.Errorf("expected 501, got %d", w.Code)
	}
}

func TestRootAPIInfo(t *testing.T) {
	h := newTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.RootAPIInfo(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if _, ok := result["endpoints"]; !ok {
		t.Error("expected endpoints key in response")
	}
}

func TestRootAPIInfo_DocumentsAllRoutes(t *testing.T) {
	h := newTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.RootAPIInfo(w, req)

	var docs APIDocs
	if err := json.Unmarshal(w.Body.Bytes(), &docs); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	documented := map[string]bool{}
	for _, e := range docs.Endpoints {
		documented[e.Path] = true
		if len(e.Responses) == 0 {
			t.Errorf("endpoint %s has no documented responses", e.Path)
		}
	}
	for _, p := range []string{"/", "/health", "/ready", "/profile", "/stats", "/statscard", "/report", "/games", "/username/check"} {
		if !documented[p] {
			t.Errorf("route %s is not documented", p)
		}
	}
}

func TestRootAPIInfo_UnknownPath(t *testing.T) {
	h := newTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/nope", nil)
	w := httptest.NewRecorder()
	h.RootAPIInfo(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}
