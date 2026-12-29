package global

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func respond(status int, body string, header ...string) *http.Response {
	h := http.Header{}
	for i := 0; i < len(header); i += 2 {
		h.Set(header[i], header[i+1])
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}

// newTestService has a valid session and counts the requests that reach Ubisoft.
func newTestService(t *testing.T, answer roundTripFunc) (*GlobalService, *int) {
	t.Helper()
	logger := log.New(io.Discard, "", 0)
	authService := auth.NewAuth(logger, nil, &config.Config{})
	authService.UserData = auth.UserData{
		Ticket: "t", SessionId: "s",
		Expiration: time.Now().UTC().Add(1000 * time.Hour).Format(time.RFC3339),
	}
	calls := 0
	s := NewService(logger, authService, nil, nil)
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return answer(r)
	})}
	return s, &calls
}

func get(ctx context.Context, s *GlobalService) error {
	_, err := s.MakeRequest(ctx, http.MethodGet, "https://example.invalid", nil, nil)
	return err
}

func TestMakeRequest_Classification(t *testing.T) {
	const challenge = `{"url":"https://geo.captcha-delivery.com/captcha/?x=1"}`
	// synctest's clock starts at this time.
	in90s := time.Date(2000, 1, 1, 0, 1, 30, 0, time.UTC).Format(http.TimeFormat)

	tests := []struct {
		name       string
		response   *http.Response // nil fails the connection
		reason     string         // "" expects a StatusError
		retryAfter time.Duration
		calls      int // GETs sent; a POST is always sent once
	}{
		{"network", nil, upstream.ReasonNetwork, 0, 3},
		{"429 without a hint", respond(429, ""), upstream.ReasonRateLimited, 0, 1},
		{"429 with seconds", respond(429, "", "Retry-After", "120"), upstream.ReasonRateLimited, 2 * time.Minute, 1},
		{"429 with a date", respond(429, "", "Retry-After", in90s), upstream.ReasonRateLimited, 90 * time.Second, 1},
		{"429 with nonsense", respond(429, "", "Retry-After", "soon"), upstream.ReasonRateLimited, 0, 1},
		{"500", respond(500, ""), upstream.ReasonServerError, 0, 1},
		{"502", respond(502, ""), upstream.ReasonServerError, 0, 3},
		{"503", respond(503, ""), upstream.ReasonServerError, 0, 3},
		{"503 with a hint", respond(503, "", "Retry-After", "60"), upstream.ReasonServerError, time.Minute, 1},
		{"504", respond(504, ""), upstream.ReasonServerError, 0, 3},
		{"challenge body", respond(403, challenge), upstream.ReasonChallenged, 0, 1},
		{"challenge header", respond(403, "", "X-DD-B", "1"), upstream.ReasonChallenged, 0, 1},
		{"challenge page", respond(403, "<script src=https://ct.captcha-delivery.com/c.js>"), upstream.ReasonChallenged, 0, 1},
		{"200 that is not JSON", respond(200, "<html>maintenance"), upstream.ReasonServerError, 0, 1},
		{"200 that is too large", respond(200, strings.Repeat(" ", maxResponseBytes+1)), upstream.ReasonServerError, 0, 1},
		{"403 by Ubisoft", respond(403, `{"message":"forbidden"}`), "", 0, 1},
		{"403 with a lookalike url", respond(403, `{"url":"https://captcha-delivery.com.example.org"}`), "", 0, 1},
		{"404", respond(404, `{}`), "", 0, 1},
	}
	for _, tt := range tests {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(tt.name+" "+method, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var body string
					if tt.response != nil {
						raw, _ := io.ReadAll(tt.response.Body)
						body = string(raw)
						tt.response.Body = io.NopCloser(strings.NewReader(body)) // for the next method
					}
					s, calls := newTestService(t, func(*http.Request) (*http.Response, error) {
						if tt.response == nil {
							return nil, errors.New("connection refused")
						}
						response := *tt.response
						response.Body = io.NopCloser(strings.NewReader(body))
						return &response, nil
					})
					_, err := s.MakeRequest(context.Background(), method, "https://example.invalid", nil, nil)

					want := tt.calls
					if method == http.MethodPost {
						want = 1
					}
					if *calls != want {
						t.Errorf("sent %d requests, want %d", *calls, want)
					}

					var status *upstream.StatusError
					unavailable, ok := upstream.AsUnavailable(err)
					if tt.reason == "" {
						if ok || !errors.As(err, &status) || status.StatusCode != tt.response.StatusCode {
							t.Fatalf("got %v, want a StatusError", err)
						}
						return
					}
					if !ok || errors.As(err, &status) {
						t.Fatalf("got %v, want only an UnavailableError", err)
					}
					if unavailable.Reason != tt.reason || unavailable.RetryAfter != tt.retryAfter {
						t.Errorf("got %s after %v, want %s after %v", unavailable.Reason, unavailable.RetryAfter, tt.reason, tt.retryAfter)
					}
				})
			})
		}
	}
}

func TestMakeRequest_RetryRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempt := 0
		s, _ := newTestService(t, func(*http.Request) (*http.Response, error) {
			if attempt++; attempt < 3 {
				return respond(503, ""), nil
			}
			return respond(200, `{"ok":true}`), nil
		})
		if err := get(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		if s.breaker.failures != 0 {
			t.Errorf("a request that succeeded counted as %d failures", s.breaker.failures)
		}
	})
}

// A server that never answers must not hold a request longer than the budget.
func TestMakeRequest_Timeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newTestService(t, func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		start := time.Now()
		err := get(context.Background(), s)
		if u, ok := upstream.AsUnavailable(err); !ok || u.Reason != upstream.ReasonNetwork {
			t.Errorf("got %v, want a network failure", err)
		}
		if took := time.Since(start); took > requestBudget {
			t.Errorf("took %v", took)
		}
	})
}

func TestBreaker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		healthy := false
		s, calls := newTestService(t, func(*http.Request) (*http.Response, error) {
			time.Sleep(time.Second)
			if healthy {
				return respond(404, `{}`), nil // any definitive answer will do
			}
			return respond(500, ""), nil
		})
		ctx := context.Background()

		for range breakerThreshold {
			get(ctx, s)
		}
		*calls = 0

		// Open: fails at once, for GET and POST, and says how long.
		start := time.Now()
		u, ok := upstream.AsUnavailable(get(ctx, s))
		if !ok || u.Reason != upstream.ReasonServerError || u.RetryAfter != breakerOpenFor {
			t.Fatalf("unexpected error while open: %+v", u)
		}
		if _, err := s.MakeRequest(ctx, http.MethodPost, "https://example.invalid", nil, nil); err == nil {
			t.Error("POST got through an open breaker")
		}
		if *calls != 0 || time.Since(start) != 0 {
			t.Errorf("open breaker sent %d requests and took %v", *calls, time.Since(start))
		}

		// Expired: of several concurrent callers one probes. Its failure reopens.
		time.Sleep(breakerOpenFor)
		for range 5 {
			go get(ctx, s)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait() // orders the goroutines before the reads below
		if *calls != 1 {
			t.Errorf("%d probes were sent, want 1", *calls)
		}
		get(ctx, s)
		if *calls != 1 {
			t.Error("a failed probe did not reopen the breaker")
		}

		// A probe that gets an answer closes it.
		healthy = true
		time.Sleep(breakerOpenFor)
		for range 2 {
			var status *upstream.StatusError
			if err := get(ctx, s); !errors.As(err, &status) {
				t.Errorf("got %v, want the answer from Ubisoft", err)
			}
		}
	})
}

func TestBreaker_RetryAfterExtendsOpenPeriod(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newTestService(t, func(*http.Request) (*http.Response, error) {
			return respond(429, "", "Retry-After", "86400"), nil
		})
		for range breakerThreshold {
			get(context.Background(), s)
		}
		u, ok := upstream.AsUnavailable(get(context.Background(), s))
		if !ok || u.RetryAfter != breakerMaxOpen {
			t.Errorf("got %+v, want to wait %v", u, breakerMaxOpen)
		}
	})
}

func TestBreaker_IgnoresUnrelatedFailures(t *testing.T) {
	t.Run("cancelled caller", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s, _ := newTestService(t, func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
			for range breakerThreshold {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				err := get(ctx, s)
				cancel()
				if _, ok := upstream.AsUnavailable(err); ok || !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("got %v, want the caller's own error", err)
				}
			}
			if s.breaker.failures != 0 {
				t.Errorf("counted %d failures", s.breaker.failures)
			}
		})
	})

	t.Run("cancelled probe", func(t *testing.T) {
		b := breaker{failures: breakerThreshold}
		probe, err := b.acquire()
		if err != nil || !probe {
			t.Fatalf("probe = %v, err = %v", probe, err)
		}
		b.release(probe, context.Canceled, true)
		if probe, err := b.acquire(); err != nil || !probe {
			t.Errorf("no new probe after a cancelled one: %v", err)
		}
	})

	t.Run("POST", func(t *testing.T) {
		s, _ := newTestService(t, func(*http.Request) (*http.Response, error) { return respond(500, ""), nil })
		for range breakerThreshold {
			s.MakeRequest(context.Background(), http.MethodPost, "https://example.invalid", nil, nil)
		}
		if s.breaker.failures != 0 {
			t.Errorf("counted %d failures", s.breaker.failures)
		}
	})

	t.Run("no session", func(t *testing.T) {
		t.Chdir(t.TempDir()) // no saved session either
		s, calls := newTestService(t, nil)
		s.auth.UserData = auth.UserData{}
		for range breakerThreshold {
			err := get(context.Background(), s)
			if _, ok := upstream.AsUnavailable(err); !ok {
				t.Errorf("got %v, want an UnavailableError", err)
			}
		}
		if s.breaker.failures != 0 || *calls != 0 {
			t.Errorf("counted %d failures, sent %d requests", s.breaker.failures, *calls)
		}
	})
}
