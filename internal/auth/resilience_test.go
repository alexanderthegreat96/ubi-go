package auth

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexanderthegreat96/envparser/v3"
)

// newResilienceAuth answers refreshes with handler and counts browser logins,
// which fail unless browser is set.
func newResilienceAuth(t *testing.T, handler roundTripFunc, browser func(context.Context) error) (*Auth, *atomic.Int32) {
	t.Helper()
	a, _ := newSessionTestAuth(t, http.StatusOK, "")
	a.client = &http.Client{Transport: handler}
	var logins atomic.Int32
	a.browserLogins = func(ctx context.Context) error {
		logins.Add(1)
		if browser == nil {
			return statusError(http.StatusForbidden, "", nil)
		}
		return browser(ctx)
	}
	return a, &logins
}

func respond(status int, header http.Header, body string) roundTripFunc {
	return func(*http.Request) (*http.Response, error) {
		if header == nil {
			header = http.Header{}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func wantUnavailable(t *testing.T, err error, reason string) *upstream.UnavailableError {
	t.Helper()
	u, ok := upstream.AsUnavailable(err)
	if !ok {
		t.Fatalf("expected an UnavailableError, got %v", err)
	}
	if u.Reason != reason {
		t.Errorf("expected reason %q, got %q (%v)", reason, u.Reason, err)
	}
	return u
}

func runImport(t *testing.T, input string) (code int, output string) {
	t.Helper()
	var out bytes.Buffer
	code = RunCLI([]string{"import"}, strings.NewReader(input), &out, &out)
	return code, out.String()
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestBackoff_FailsFastWithoutLogin(t *testing.T) {
	a, logins := newResilienceAuth(t, nil, nil)

	wantUnavailable(t, a.EnsureValidSession(context.Background()), upstream.ReasonChallenged)
	for range 5 {
		u := wantUnavailable(t, a.EnsureValidSession(context.Background()), upstream.ReasonChallenged)
		if u.RetryAfter <= 0 || u.RetryAfter > backoffBase {
			t.Errorf("unexpected RetryAfter %v", u.RetryAfter)
		}
	}
	wantUnavailable(t, a.RenewSession(context.Background(), "Ubi_v1 t=x"), upstream.ReasonChallenged)
	if n := logins.Load(); n != 1 {
		t.Errorf("expected one login, got %d", n)
	}

	status := a.Status()
	if status.SessionValid || status.LastError != upstream.ReasonChallenged || status.NextAttempt.IsZero() {
		t.Errorf("unexpected status %+v", status)
	}

	// Once the backoff is over a login is tried again, and success resets it.
	a.browserLogins = func(ctx context.Context) error { return a.parseSessionBody(ctx, []byte(refreshBody())) }
	a.stateMu.Lock()
	a.login.until = time.Time{}
	a.stateMu.Unlock()
	if err := a.EnsureValidSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status := a.Status(); !status.SessionValid || status.LastError != "" || !status.NextAttempt.IsZero() {
		t.Errorf("expected a healthy status, got %+v", status)
	}
}

func TestBackoff_GrowsToCapAndHonoursRetryAfter(t *testing.T) {
	var b backoff
	for i := range 40 {
		b.fail(upstream.ReasonNetwork, 0)
		full := backoffMax
		if i < 5 {
			full = min(backoffBase<<i, backoffMax)
		}
		if got := b.remaining(); got > full || got < full*7/10 {
			t.Fatalf("failure %d: wait %v, expected about %v", i+1, got, full)
		}
	}
	b.reset()
	b.fail(upstream.ReasonRateLimited, 2*time.Hour)
	if got := b.remaining(); got < 119*time.Minute {
		t.Errorf("Retry-After not honoured: %v", got)
	}
}

func TestConcurrentCallers_ShareOneLogin(t *testing.T) {
	release := make(chan struct{})
	var a *Auth
	a, logins := newResilienceAuth(t, nil, func(ctx context.Context) error {
		<-release
		return a.parseSessionBody(ctx, []byte(refreshBody()))
	})

	// The caller that starts the login goes away; the login carries on.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	err := a.EnsureValidSession(gone)
	wantUnavailable(t, err, upstream.ReasonNoSession)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected the context error to be wrapped, got %v", err)
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := a.EnsureValidSession(context.Background()); err != nil {
				t.Errorf("EnsureValidSession failed: %v", err)
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := logins.Load(); n != 1 {
		t.Errorf("expected one login, got %d", n)
	}
}

func TestSlowLogin_LateCallersFailAtOnce(t *testing.T) {
	a := newTestAuth()
	run := &loginRun{started: time.Now().Add(-callerWait), done: make(chan struct{})}
	a.run = run
	started := time.Now()
	wantUnavailable(t, a.EnsureValidSession(context.Background()), upstream.ReasonNoSession)
	if waited := time.Since(started); waited > time.Second {
		t.Errorf("waited %v for a login that was already slow", waited)
	}
}

func TestLoginPanic_IsAFailedLogin(t *testing.T) {
	a, _ := newResilienceAuth(t, nil, func(context.Context) error { panic("boom") })
	wantUnavailable(t, a.EnsureSession(context.Background()), upstream.ReasonNoSession)
}

func TestMaintain_FailedRenewalKeepsTicket(t *testing.T) {
	var refreshes atomic.Int32
	a, logins := newResilienceAuth(t, func(r *http.Request) (*http.Response, error) {
		refreshes.Add(1)
		return respond(http.StatusServiceUnavailable, nil, "")(r)
	}, nil)
	current := testSession("current", 10*time.Minute)
	a.UserData = current // sessionSince is unset, as if loaded long ago

	a.maintain(context.Background())
	a.maintain(context.Background()) // within the backoff
	if a.session() != current {
		t.Error("the valid session was replaced")
	}
	if refreshes.Load() != 1 || logins.Load() != 0 {
		t.Errorf("expected 1 refresh and 0 browser logins, got %d and %d", refreshes.Load(), logins.Load())
	}
	if err := a.EnsureValidSession(context.Background()); err != nil {
		t.Errorf("the session should still be usable: %v", err)
	}
	if status := a.Status(); !status.SessionValid || status.LastError != upstream.ReasonServerError {
		t.Errorf("unexpected status %+v", status)
	}
}

func TestMaintain_RenewsEarly(t *testing.T) {
	a, logins := newResilienceAuth(t, respond(http.StatusOK, nil, refreshBody()), nil)
	a.UserData = testSession("current", 10*time.Minute)
	a.maintain(context.Background())
	if got := a.session().Ticket; got != "new" || logins.Load() != 0 {
		t.Errorf("expected a renewed ticket without a browser, got %q and %d logins", got, logins.Load())
	}
}

func TestRenewalDue(t *testing.T) {
	tests := []struct {
		name           string
		age, remaining time.Duration
		want           bool
	}{
		{"long ticket, fresh", 0, 3 * time.Hour, false},
		{"long ticket, before margin", 2 * time.Hour, 40 * time.Minute, false},
		{"long ticket, in margin", 150 * time.Minute, 25 * time.Minute, true},
		{"short ticket, fresh", 0, 15 * time.Minute, false},
		{"short ticket, last third", 11 * time.Minute, 4 * time.Minute, true},
	}
	for _, tt := range tests {
		a := newTestAuth()
		current := testSession("t", tt.remaining)
		a.sessionSince = time.Now().Add(-tt.age)
		if got := a.renewalDue(&current); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRefusedRememberMeTicket_IsNotRetried(t *testing.T) {
	var refreshes atomic.Int32
	a, _ := newResilienceAuth(t, func(r *http.Request) (*http.Response, error) {
		refreshes.Add(1)
		return respond(http.StatusUnauthorized, nil, "")(r)
	}, nil)
	a.UserData = testSession("current", 10*time.Minute)
	a.maintain(context.Background())
	a.renew.reset()
	a.maintain(context.Background())
	a.UserData.Expiration = "2020-01-01T00:00:00Z"
	a.maintain(context.Background())
	if n := refreshes.Load(); n != 1 {
		t.Errorf("expected one refresh with the refused ticket, got %d", n)
	}
}

func TestImport_PickedUpDuringBackoff(t *testing.T) {
	a, logins := newResilienceAuth(t, nil, nil)
	wantUnavailable(t, a.EnsureValidSession(context.Background()), upstream.ReasonChallenged)

	if code, out := runImport(t, toJSON(t, testSession("imported", time.Hour))); code != 0 {
		t.Fatalf("import failed: %s", out)
	}
	if err := a.EnsureValidSession(context.Background()); err != nil {
		t.Fatalf("imported session not picked up: %v", err)
	}
	if got := a.session().Ticket; got != "imported" || logins.Load() != 1 {
		t.Errorf("got ticket %q after %d logins", got, logins.Load())
	}
	if status := a.Status(); status.LastError != "" {
		t.Errorf("the backoff should be over: %+v", status)
	}

	// An import also replaces a session that Ubisoft has revoked, even though
	// that one claims to be valid for longer.
	if code, out := runImport(t, toJSON(t, testSession("second", 30*time.Minute))); code != 0 {
		t.Fatalf("import failed: %s", out)
	}
	if err := a.RenewSession(context.Background(), "Ubi_v1 t=imported"); err != nil || a.session().Ticket != "second" {
		t.Errorf("got ticket %q, error %v", a.session().Ticket, err)
	}
}

func TestImport_ExpiredButRenewableSkipsBackoff(t *testing.T) {
	a, logins := newResilienceAuth(t, respond(http.StatusOK, nil, refreshBody()), nil)
	wantUnavailable(t, a.EnsureValidSession(context.Background()), upstream.ReasonChallenged)
	if code, out := runImport(t, toJSON(t, testSession("expired", -time.Hour))); code != 0 {
		t.Fatalf("import failed: %s", out)
	}
	if err := a.EnsureValidSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := a.session().Ticket; got != "new" || logins.Load() != 1 {
		t.Errorf("got ticket %q after %d browser logins", got, logins.Load())
	}
}

func TestReasonMapping(t *testing.T) {
	retry := http.Header{"Retry-After": {"7200"}}
	tests := []struct {
		name    string
		handler roundTripFunc
		reason  string
		minWait time.Duration
	}{
		{"bot protection", respond(403, nil, `{"url":"https://geo.captcha-delivery.com/x"}`), upstream.ReasonChallenged, 0},
		{"403 from Ubisoft", respond(403, nil, `{"errorCode":1}`), upstream.ReasonNoSession, 0},
		{"rate limit", respond(429, retry, ""), upstream.ReasonRateLimited, 119 * time.Minute},
		{"server error", respond(502, nil, ""), upstream.ReasonServerError, 0},
		{"network", func(*http.Request) (*http.Response, error) { return nil, errors.New("no route") }, upstream.ReasonNetwork, 0},
		{"refused", respond(401, nil, ""), upstream.ReasonNoSession, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := newResilienceAuth(t, tt.handler, func(context.Context) error { return errNoBrowserLogin })
			a.UserData = testSession("old", -time.Hour)
			u := wantUnavailable(t, a.EnsureValidSession(context.Background()), tt.reason)
			if u.RetryAfter < tt.minWait || u.RetryAfter == 0 {
				t.Errorf("unexpected RetryAfter %v", u.RetryAfter)
			}
		})
	}
}

func TestRateLimit_StartsNoBrowser(t *testing.T) {
	a, logins := newResilienceAuth(t, respond(http.StatusTooManyRequests, nil, ""), nil)
	a.UserData = testSession("old", -time.Hour)
	wantUnavailable(t, a.EnsureValidSession(context.Background()), upstream.ReasonRateLimited)
	if n := logins.Load(); n != 0 {
		t.Errorf("expected no browser login, got %d", n)
	}
}

func TestErrors_DoNotLeakBodies(t *testing.T) {
	const secret = "s3cret-ticket"
	a := newTestAuth()
	for _, body := range []string{
		`{"rememberMeTicket":"` + secret + `"}`,
		`{"ticket":"` + secret + `"`,
	} {
		err := a.parseSessionBody(context.Background(), []byte(body))
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("unexpected error for %s: %v", body, err)
		}
	}
	if err := statusError(400, "", []byte(secret)); strings.Contains(err.Error(), secret) {
		t.Errorf("body leaked: %v", err)
	}
}

func TestSessionCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	expiredOnly := testSession("t", -time.Hour)
	expiredOnly.RememberMeTicket = ""
	noId := testSession("t", time.Hour)
	noId.SessionId = ""
	badExpiry := testSession("t", time.Hour)
	badExpiry.Expiration = "soon"
	for name, input := range map[string]string{
		"not JSON":             "secret",
		"captcha":              `{"url":"https://geo.captcha-delivery.com/x"}`,
		"no ticket":            `{"sessionId":"x"}`,
		"no session id":        toJSON(t, noId),
		"bad expiration":       toJSON(t, badExpiry),
		"expired, no remember": toJSON(t, expiredOnly),
	} {
		if code, out := runImport(t, input); code != 1 {
			t.Errorf("%s: expected exit code 1, got %d: %s", name, code, out)
		}
	}
	if _, err := os.Stat(userCachePath); !os.IsNotExist(err) {
		t.Fatal("a rejected import must not write a session")
	}

	var out bytes.Buffer
	if code := RunCLI([]string{"status"}, nil, &out, &out); code != 0 || !strings.Contains(out.String(), "No saved session") {
		t.Errorf("status without a session: %d %s", code, out.String())
	}
	if code := RunCLI(nil, nil, &out, &out); code != 2 {
		t.Errorf("expected exit code 2 for missing arguments, got %d", code)
	}

	// From a file, with the byte order mark Windows tools add.
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf"+toJSON(t, testSession("topsecret", time.Hour))), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := RunCLI([]string{"import", path}, nil, &out, &out); code != 0 {
		t.Fatalf("import failed: %s", out.String())
	}
	RunCLI([]string{"status"}, nil, &out, &out)
	if s := out.String(); !strings.Contains(s, "valid") || strings.Contains(s, "topsecret") || strings.Contains(s, "remember\n") {
		t.Errorf("unexpected output: %s", s)
	}
	if user, err := readSessionFile(); err != nil || user.Ticket != "topsecret" {
		t.Errorf("session not stored: %v", err)
	}
	if left, _ := filepath.Glob("caching/.*.tmp"); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestStoredSessions_LaterExpiryWins(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct{ cached, file time.Duration }{
		{time.Hour, 2 * time.Hour},
		{2 * time.Hour, time.Hour},
		{-2 * time.Hour, -time.Hour}, // the rememberMeTicket of the newer one counts
	} {
		a, _ := newSessionTestAuth(t, http.StatusOK, refreshBody())
		// Memory only: no Redis host.
		env := &envparser.EnvData{EnvContents: map[string]any{"REDIS_HOST": ""}}
		store, err := cache.NewCache(env, a.logger)
		if err != nil {
			t.Fatal(err)
		}
		a.cache = store

		// Both copies are written, the file even though the cache accepted it.
		inFile, inCache := testSession("file", tt.file), testSession("cached", tt.cached)
		if err := a.saveUserData(ctx, &inFile); err != nil {
			t.Fatal(err)
		}
		if saved, err := readSessionFile(); err != nil || *saved != inFile {
			t.Fatalf("session file not written: %v", err)
		}
		a.cacheUserData(ctx, &inCache)

		want := "file"
		if tt.cached > tt.file {
			want = "cached"
		}
		got, err := a.loadUserData(ctx)
		if err != nil || got.Ticket != want {
			t.Errorf("cached %v, file %v: got %+v, %v", tt.cached, tt.file, got, err)
		}

		// A session only the cache had is copied to the file.
		if want == "cached" {
			if err := a.EnsureSession(ctx); err != nil {
				t.Fatal(err)
			}
			if saved, err := readSessionFile(); err != nil || saved.Ticket != want {
				t.Errorf("file not brought up to date: %v", err)
			}
		}
	}
}
