package api

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/profile"
	"alexanderthegreat96/ubi-go/internal/report"
	"alexanderthegreat96/ubi-go/internal/stats"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// fakeServices answers every service call with err, or with a cached result.
type fakeServices struct {
	err       error
	freshness cache.Freshness
	status    auth.Status
	getStats  func(ids []string) ([]map[string]any, error)
}

func (f fakeServices) GetStats(_ string, ids []string) ([]map[string]any, error) {
	return f.getStats(ids)
}
func (f fakeServices) GetStatsCardWithMeta(string, string) (map[string]any, cache.Freshness, error) {
	return map[string]any{"kills": 1}, f.freshness, f.err
}
func (f fakeServices) GetProfileByUidWithMeta(string) (profile.UserProfile, cache.Freshness, error) {
	return profile.UserProfile{ProfileId: "p"}, f.freshness, f.err
}
func (f fakeServices) GetProfileByUsernameWithMeta(string, string) (profile.UserProfile, cache.Freshness, error) {
	return profile.UserProfile{ProfileId: "p"}, f.freshness, f.err
}
func (f fakeServices) HandleReport(context.Context, report.ReportPayload) (map[string]any, error) {
	return map[string]any{}, f.err
}
func (f fakeServices) Status() auth.Status { return f.status }

func fakeHandlers(f fakeServices) *Handlers {
	if f.getStats == nil {
		f.getStats = func([]string) ([]map[string]any, error) { return nil, f.err }
	}
	return &Handlers{logger: log.New(io.Discard, "", 0), statsService: f, profileService: f, reportService: f, authService: f}
}

func call(t *testing.T, handler http.HandlerFunc, method, target string) (*httptest.ResponseRecorder, Response) {
	t.Helper()
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest(method, target, strings.NewReader("{}")))
	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON %q: %v", w.Body, err)
	}
	return w, resp
}

func TestServiceErrors(t *testing.T) {
	_, invalid := (&report.ReportService{}).HandleReport(context.Background(), report.ReportPayload{})
	secret := errors.New("SECRET")

	tests := []struct {
		name       string
		err        error
		status     int
		retryAfter string
	}{
		{"unavailable", fmt.Errorf("wrapped: %w", &upstream.UnavailableError{Reason: upstream.ReasonChallenged, Err: secret}), 503, "30"},
		{"unavailable, known wait", &upstream.UnavailableError{Reason: upstream.ReasonRateLimited, RetryAfter: 1500 * time.Millisecond, Err: secret}, 503, "2"},
		{"profile not found", fmt.Errorf("%w SECRET: %w", profile.ErrNotFound, &upstream.StatusError{StatusCode: 404, Body: "SECRET"}), 404, ""},
		{"statscard not found", stats.ErrNotFound, 404, ""},
		{"rejected", &upstream.StatusError{StatusCode: 400, Body: "SECRET"}, 502, ""},
		{"unexpected", secret, 502, ""},
		{"invalid report", invalid, 400, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := fakeHandlers(fakeServices{err: tt.err})
			for _, c := range []struct {
				handler        http.HandlerFunc
				method, target string
			}{
				{h.GetProfile, http.MethodGet, "/profile?uid=a"},
				{h.GetProfile, http.MethodGet, "/profile?username=a&platform=uplay"},
				{h.GetStatsCard, http.MethodGet, "/statscard?uid=a&spaceId=b"},
				{h.GetStats, http.MethodGet, "/stats?gameId=a&platform=uplay&uids=b"},
				{h.ReportHandler, http.MethodPost, "/report"},
			} {
				w, resp := call(t, c.handler, c.method, c.target)
				if w.Code != tt.status || resp.Success || resp.Error == "" {
					t.Errorf("%s: got %d %s, want %d", c.target, w.Code, w.Body, tt.status)
				}
				if got := w.Header().Get("Retry-After"); got != tt.retryAfter {
					t.Errorf("%s: Retry-After = %q, want %q", c.target, got, tt.retryAfter)
				}
				if strings.Contains(w.Body.String(), "SECRET") {
					t.Errorf("%s: internal error text sent to the client: %s", c.target, w.Body)
				}
			}
		})
	}
}

func TestFreshness(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	for _, tt := range []struct {
		freshness cache.Freshness
		want      string
	}{
		{cache.Freshness{}, ""},
		{cache.Freshness{Cached: true, CachedAt: at}, `"cachedAt":"2026-01-02T03:04:05Z"`},
		{cache.Freshness{Cached: true, Stale: true, CachedAt: at}, `"stale":true,"cachedAt":"2026-01-02T03:04:05Z"`},
	} {
		h := fakeHandlers(fakeServices{freshness: tt.freshness})
		for target, handler := range map[string]http.HandlerFunc{
			"/profile?uid=a":             h.GetProfile,
			"/statscard?uid=a&spaceId=b": h.GetStatsCard,
		} {
			w, _ := call(t, handler, http.MethodGet, target)
			body := w.Body.String()
			if w.Code != 200 || !strings.Contains(body, tt.want) ||
				strings.Contains(body, "stale") != tt.freshness.Stale || strings.Contains(body, "cachedAt") != tt.freshness.Cached {
				t.Errorf("%s with %+v: %d %s", target, tt.freshness, w.Code, body)
			}
		}
	}
}

func manyUids(n int) []string {
	uids := make([]string, n)
	for i := range uids {
		uids[i] = fmt.Sprintf("u%d", i)
	}
	return uids
}

func statsFor(ids []string) []map[string]any {
	items := []map[string]any{}
	for _, id := range ids {
		items = append(items, map[string]any{"profileId": id})
	}
	return items
}

func TestGetStats_Partial(t *testing.T) {
	outage := &upstream.UnavailableError{Reason: upstream.ReasonNetwork, RetryAfter: time.Minute}
	uids := manyUids(45)
	isBatch := func(ids []string, n int) bool { return ids[0] == uids[n*statsBatchSize] }

	tests := []struct {
		name     string
		getStats func(ids []string) ([]map[string]any, error)
		status   int
		items    int
		missing  []string
	}{
		{"all succeed", func(ids []string) ([]map[string]any, error) { return statsFor(ids), nil }, 200, 45, nil},
		{"one batch fails", func(ids []string) ([]map[string]any, error) {
			if isBatch(ids, 1) {
				return nil, outage
			}
			return statsFor(ids), nil
		}, 200, 25, uids[20:40]},
		{"one batch is partial", func(ids []string) ([]map[string]any, error) {
			if isBatch(ids, 2) {
				return statsFor(ids[1:]), &stats.PartialError{Missing: ids[:1], Err: outage}
			}
			return statsFor(ids), nil
		}, 200, 44, uids[40:41]},
		{"one batch succeeds without stats", func(ids []string) ([]map[string]any, error) {
			if isBatch(ids, 0) {
				return []map[string]any{}, nil
			}
			return nil, outage
		}, 200, 0, uids[20:]},
		{"all fail, one because of an outage", func(ids []string) ([]map[string]any, error) {
			if isBatch(ids, 1) {
				return nil, outage
			}
			return nil, &upstream.StatusError{StatusCode: 400}
		}, 503, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := fakeHandlers(fakeServices{getStats: tt.getStats})
			w, resp := call(t, h.GetStats, http.MethodGet, "/stats?gameId=a&platform=uplay&uids="+strings.Join(uids, ","))
			if w.Code != tt.status || resp.Success != (tt.status == 200) {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
			if !slices.Equal(resp.Missing, tt.missing) {
				t.Errorf("missing = %v, want %v", resp.Missing, tt.missing)
			}
			items, isList := resp.Data.([]any)
			if len(items) != tt.items || isList != resp.Success {
				t.Errorf("got %d items, want %d: %s", len(items), tt.items, w.Body)
			}
		})
	}
}

// The response must be finished well before the server's write timeout.
func TestGetStats_TimeBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := fakeHandlers(fakeServices{getStats: func(ids []string) ([]map[string]any, error) {
			time.Sleep(time.Minute)
			return statsFor(ids), nil
		}})
		start := time.Now()
		_, resp := call(t, h.GetStats, http.MethodGet, "/stats?gameId=a&platform=uplay&uids="+strings.Join(manyUids(200), ","))
		if took := time.Since(start); took >= writeTimeout {
			t.Errorf("took %v", took)
		}
		if items := resp.Data.([]any); len(items) == 0 || len(resp.Missing) == 0 || len(items)+len(resp.Missing) != 200 {
			t.Errorf("%d items and %d missing do not add up", len(items), len(resp.Missing))
		}
	})
}

func TestReadyCheck(t *testing.T) {
	expires := time.Now().Add(time.Hour)

	w, resp := call(t, fakeHandlers(fakeServices{status: auth.Status{SessionValid: true, ExpiresAt: expires}}).ReadyCheck, http.MethodGet, "/ready")
	data := resp.Data.(map[string]any)
	if w.Code != 200 || !resp.Success || data["sessionValid"] != true || data["expiresAt"] != expires.UTC().Format(time.RFC3339) {
		t.Errorf("valid session: %d %s", w.Code, w.Body)
	}

	w, resp = call(t, fakeHandlers(fakeServices{status: auth.Status{LastError: upstream.ReasonChallenged, NextAttempt: time.Now().Add(time.Hour)}}).ReadyCheck, http.MethodGet, "/ready")
	data = resp.Data.(map[string]any)
	if w.Code != 503 || resp.Success || data["sessionValid"] != false || data["expiresAt"] != nil ||
		data["lastError"] != upstream.ReasonChallenged || data["nextAttempt"] == nil || w.Header().Get("Retry-After") != "3600" {
		t.Errorf("no session: %d %v %s", w.Code, w.Header(), w.Body)
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	h := LoggingMiddleware(logger)(RecoveryMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("SECRET")
	})))
	w := serve(h, http.MethodGet, "/x", "")
	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != 500 || resp.Success || strings.Contains(resp.Error, "SECRET") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if !strings.Contains(logs.String(), "SECRET") || !strings.Contains(logs.String(), " 500 ") {
		t.Errorf("panic not logged: %s", &logs)
	}

	// Once a response has started, the connection is dropped instead.
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Error("expected http.ErrAbortHandler")
		}
	}()
	serve(RecoveryMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("{"))
		panic("late")
	})), http.MethodGet, "/x", "")
}

func TestServe_GracefulShutdown(t *testing.T) {
	s := NewServer(log.New(io.Discard, "", 0), nil, nil, nil, nil, nil, 0)
	started, finish := make(chan struct{}), make(chan struct{})
	s.mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-finish
		WriteSuccess(w, http.StatusOK, nil, "done")
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.serve(ctx, listener) }()

	answered := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + listener.Addr().String() + "/slow")
		if err == nil {
			_, err = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
		answered <- err
	}()
	<-started
	cancel()

	select {
	case err := <-served:
		t.Fatalf("stopped during a request: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(finish)
	if err := <-answered; err != nil {
		t.Errorf("running request was cut off: %v", err)
	}
	if err := <-served; err != nil {
		t.Errorf("clean shutdown returned %v", err)
	}
}

func TestRun_PortInUse(t *testing.T) {
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	s := NewServer(log.New(io.Discard, "", 0), nil, nil, nil, nil, nil, listener.Addr().(*net.TCPAddr).Port)
	if err := s.Run(context.Background()); err == nil {
		t.Error("expected an error")
	}
}
