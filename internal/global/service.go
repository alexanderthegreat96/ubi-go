package global

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"alexanderthegreat96/ubi-go/internal/utils"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math/rand/v2"
	"net/http"
	"time"
)

func NewService(logger *log.Logger, authService *auth.Auth, cache *cache.Cache, cfg *config.Config) *GlobalService {
	client, err := utils.NewBrowserClient("")
	if err != nil {
		logger.Printf("Warning: failed to create browser client: %v", err)
		client = &http.Client{}
	}
	return &GlobalService{
		auth:   authService,
		logger: logger,
		cache:  cache,
		client: client,
		config: cfg,
	}
}

// MakeRequest sends an authenticated request to the Ubisoft API. It returns an
// *upstream.UnavailableError when Ubisoft could not answer, and an
// *upstream.StatusError when it answered with anything but a 2xx.
func (s *GlobalService) MakeRequest(ctx context.Context, method, url string, body any, customHeaders map[string]string) (map[string]any, error) {
	var jsonBody []byte
	if body != nil {
		var err error
		if jsonBody, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %w", err)
		}
	}

	for renewed := false; ; renewed = true {
		// Don't log in for a request that would not be sent.
		if err := s.breaker.check(); err != nil {
			return nil, err
		}
		if err := s.auth.EnsureValidSession(ctx); err != nil {
			return nil, sessionError(ctx, "failed to ensure valid session", err)
		}
		ticket, sessionId, err := s.auth.Credentials()
		if err != nil {
			return nil, sessionError(ctx, "failed to get session credentials", err)
		}

		headers := map[string]string{
			"Authorization":  ticket,
			"Ubi-AppId":      ubisoftAppId,
			"Ubi-SessionId":  sessionId,
			"Ubi-LocaleCode": "en-US",
			"Content-Type":   "application/json; charset=utf-8",
			"User-Agent":     utils.GetRandomUserAgent(),
			"Origin":         "https://connect.ubisoft.com",
			"Referer":        "https://connect.ubisoft.com",
		}
		maps.Copy(headers, customHeaders)

		data, err := s.send(ctx, method, url, jsonBody, headers)

		// A 401 was not processed, so sending it again is safe even for a POST.
		var status *upstream.StatusError
		if errors.As(err, &status) && status.StatusCode == http.StatusUnauthorized && !renewed {
			s.logger.Println("Got 401 from Ubisoft API, re-authenticating and retrying...")
			if err := s.auth.RenewSession(ctx, ticket); err != nil {
				return nil, sessionError(ctx, "re-authentication failed", err)
			}
			continue
		}
		return data, err
	}
}

// sessionError reports a failure of the auth layer. Without a session Ubisoft
// can't be asked, so it counts as unavailable unless the caller gave up.
func sessionError(ctx context.Context, message string, err error) error {
	err = fmt.Errorf("%s: %w", message, err)
	if _, ok := upstream.AsUnavailable(err); ok || ctx.Err() != nil {
		return err
	}
	return &upstream.UnavailableError{Reason: upstream.ReasonNoSession, Err: err}
}

// send performs one request. Only GETs are retried, and only they decide the
// state of the breaker: /report goes to a separate part of Ubisoft that may
// refuse requests while everything else works.
func (s *GlobalService) send(ctx context.Context, method, url string, body []byte, headers map[string]string) (data map[string]any, err error) {
	if method != http.MethodGet {
		return s.sendAttempts(ctx, method, url, body, headers, 1)
	}

	probe, err := s.breaker.acquire()
	if err != nil {
		return nil, err
	}
	finished := false
	// Deferred so that a panic can't leave the probe reserved forever.
	defer func() { s.breaker.release(probe, err, !finished || ctx.Err() != nil) }()
	data, err = s.sendAttempts(ctx, method, url, body, headers, maxAttempts)
	finished = true
	return data, err
}

func (s *GlobalService) sendAttempts(ctx context.Context, method, url string, body []byte, headers map[string]string, attempts int) (map[string]any, error) {
	budget, cancel := context.WithTimeout(ctx, requestBudget)
	defer cancel()

	for attempt := 1; ; attempt++ {
		data, retryable, err := s.sendOnce(budget, method, url, body, headers)
		if err != nil && ctx.Err() != nil {
			return nil, fmt.Errorf("request cancelled by caller: %w", ctx.Err())
		}
		if !retryable || attempt >= attempts {
			return data, err
		}

		// Jitter keeps concurrent requests from retrying in lockstep.
		delay := retryBaseDelay << (attempt - 1)
		delay = delay/2 + rand.N(delay)
		s.logger.Printf("Ubisoft request failed (attempt %d/%d), retrying in %v: %v", attempt, attempts, delay.Round(time.Millisecond), err)
		select {
		case <-time.After(delay):
		case <-budget.Done():
			if ctx.Err() != nil {
				return nil, fmt.Errorf("request cancelled by caller: %w", ctx.Err())
			}
			return nil, err
		}
	}
}

func (s *GlobalService) sendOnce(ctx context.Context, method, url string, body []byte, headers map[string]string) (data map[string]any, retryable bool, err error) {
	var reqBody io.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return nil, false, fmt.Errorf("failed to create request: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, true, &upstream.UnavailableError{Reason: upstream.ReasonNetwork, Err: fmt.Errorf("request failed: %w", err)}
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))

	// The status is known even if the body was cut off.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := classifyStatus(resp, respBody)
		return nil, isRetryable(resp.StatusCode, err), err
	}
	if readErr != nil {
		return nil, true, &upstream.UnavailableError{Reason: upstream.ReasonNetwork, Err: fmt.Errorf("failed to read response body: %w", readErr)}
	}

	// A 2xx without the JSON we asked for usually comes from something in
	// between, such as a maintenance page, so it is no answer either.
	if len(respBody) > maxResponseBytes {
		return nil, false, &upstream.UnavailableError{Reason: upstream.ReasonServerError, Err: fmt.Errorf("response is larger than %d bytes", maxResponseBytes)}
	}
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &data); err != nil {
			return nil, false, &upstream.UnavailableError{Reason: upstream.ReasonServerError, Err: fmt.Errorf("failed to parse response JSON: %w", err)}
		}
	}
	return data, false, nil
}

// isRetryable allows a quick retry of gateway errors, unless Ubisoft said how
// long to wait.
func isRetryable(statusCode int, err error) bool {
	switch statusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		unavailable, ok := upstream.AsUnavailable(err)
		return ok && unavailable.RetryAfter == 0
	}
	return false
}
