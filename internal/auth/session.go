package auth

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"
)

// backoff spaces out attempts after failures. Guarded by Auth.stateMu.
type backoff struct {
	failures int
	until    time.Time
	reason   string // upstream.Reason* of the last failure, "" after a success
}

func (b *backoff) reset() { *b = backoff{} }

func (b *backoff) remaining() time.Duration { return max(time.Until(b.until), 0) }

// fail doubles the wait up to backoffMax. The jitter keeps several instances
// from retrying together. A Retry-After from Ubisoft is always honoured.
func (b *backoff) fail(reason string, retryAfter time.Duration) {
	delay := backoffMax
	if b.failures < 10 { // avoids overflow; the cap is reached long before
		delay = min(backoffBase<<b.failures, backoffMax)
	}
	b.failures++
	delay = time.Duration(float64(delay) * (0.8 + 0.2*rand.Float64()))
	b.until = time.Now().Add(max(delay, retryAfter))
	b.reason = reason
}

// loginRun is one attempt to get a session. It is shared by every caller that
// needs one, and isn't tied to the request that started it.
type loginRun struct {
	started time.Time
	done    chan struct{} // closed once err is set
	err     error
}

// EnsureSession gets a session if there is none, waiting for as long as ctx and
// loginRunTimeout allow. Request handlers use EnsureValidSession.
func (a *Auth) EnsureSession(ctx context.Context) error {
	return a.obtain(ctx, "", 0)
}

// EnsureValidSession returns nil if there is a usable session. Otherwise it
// waits briefly for a login, or fails at once while logins are backing off.
// Failures are *upstream.UnavailableError.
func (a *Auth) EnsureValidSession(ctx context.Context) error {
	if a.usable("") {
		return nil
	}
	return a.obtain(ctx, "", callerWait)
}

// RenewSession replaces a session Ubisoft rejected (401) before its expiry time.
// rejectedAuthorization is the Authorization value of the rejected request; a
// session that still uses it is never reused. If that fails the session stays
// loaded, because a 401 can also mean that one endpoint refuses this account.
func (a *Auth) RenewSession(ctx context.Context, rejectedAuthorization string) error {
	return a.obtain(ctx, strings.TrimPrefix(rejectedAuthorization, ticketPrefix), callerWait)
}

// Maintain keeps a session available until ctx is cancelled: it renews the
// session before it expires, retries failed logins once their backoff is over,
// and picks up imported sessions.
func (a *Auth) Maintain(ctx context.Context) {
	ticker := time.NewTicker(maintainInterval)
	defer ticker.Stop()
	for {
		a.maintain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// maintain is one round of Maintain. Failed attempts log themselves.
func (a *Auth) maintain(ctx context.Context) {
	a.adoptImported(ctx, "")
	if !a.usable("") {
		_ = a.EnsureSession(ctx)
		return
	}
	if run := a.startRenewal(); run != nil {
		_ = a.await(ctx, run, 0)
	}
}

// usable reports whether the loaded session can be used by a caller whose
// request with rejectedTicket was refused.
func (a *Auth) usable(rejectedTicket string) bool {
	current := a.session()
	return !a.isExpired(&current) && current.Ticket != rejectedTicket
}

// obtain gets a session that doesn't use rejectedTicket. wait limits how long
// after the start of a login callers wait for it; 0 means until it ends.
func (a *Auth) obtain(ctx context.Context, rejectedTicket string, wait time.Duration) error {
	a.adoptImported(ctx, rejectedTicket)

	run, err := a.joinLogin(rejectedTicket)
	if err != nil {
		return err
	}
	if run != nil {
		if err := a.await(ctx, run, wait); err != nil {
			return err
		}
	}
	if !a.usable(rejectedTicket) {
		return &upstream.UnavailableError{
			Reason:     upstream.ReasonNoSession,
			RetryAfter: renewCooldown,
			Err:        errors.New("the available session was already rejected"),
		}
	}
	return nil
}

// joinLogin returns the running login or starts one. It returns nil when a
// usable session turned up in the meantime, and an error while backing off.
func (a *Auth) joinLogin(rejectedTicket string) (*loginRun, error) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()

	if a.usable(rejectedTicket) {
		return nil, nil
	}
	if a.run != nil {
		return a.run, nil
	}
	if wait := a.login.remaining(); wait > 0 {
		return nil, &upstream.UnavailableError{
			Reason:     a.login.reason,
			RetryAfter: wait,
			Err:        errors.New("no Ubisoft session, waiting before the next login attempt"),
		}
	}
	if rejectedTicket != "" {
		// A 401 can also mean the endpoint refuses this account. Don't launch a
		// login for every such request.
		if since := time.Since(a.lastRenewal); since < renewCooldown {
			return nil, &upstream.UnavailableError{
				Reason:     upstream.ReasonNoSession,
				RetryAfter: renewCooldown - since,
				Err:        fmt.Errorf("session rejected again %v after the last renewal attempt", since.Round(time.Second)),
			}
		}
		a.lastRenewal = time.Now()
	}

	return a.startRun(&a.login, rejectedTicket, func(ctx context.Context) error {
		return a.establishSession(ctx, rejectedTicket)
	}), nil
}

// startRenewal exchanges the rememberMeTicket for a new session if the current
// one expires soon. It never launches a browser: the session still works.
func (a *Auth) startRenewal() *loginRun {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()

	current := a.session()
	if a.run != nil || a.renew.remaining() > 0 || !a.renewalDue(&current) ||
		current.RememberMeTicket == "" || a.refused[current.RememberMeTicket] {
		return nil
	}
	a.logger.Printf("Session expires %s, renewing it early...", current.Expiration)
	return a.startRun(&a.renew, "", func(ctx context.Context) error {
		return a.refreshSession(ctx, current)
	})
}

// renewalDue leaves room for several attempts before the session expires. A
// short-lived ticket gets a third of its lifetime, or it would always be due.
func (a *Auth) renewalDue(current *UserData) bool {
	a.dataMu.RLock()
	since := a.sessionSince
	a.dataMu.RUnlock()

	expiry := expiryOf(current).Add(-expiryMargin)
	margin := min(renewMargin, expiry.Sub(since)/3)
	return time.Until(expiry) < margin
}

// startRun runs work in the background and records the outcome in b. The caller
// must hold stateMu and have checked that no other run is active.
func (a *Auth) startRun(b *backoff, rejectedTicket string, work func(context.Context) error) *loginRun {
	run := &loginRun{started: time.Now(), done: make(chan struct{})}
	a.run = run

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), loginRunTimeout)
		defer cancel()

		result := make(chan error, 1)
		go func() {
			// A crash in browser automation must not take the API down.
			defer func() {
				if r := recover(); r != nil {
					result <- fmt.Errorf("login panicked: %v", r)
				}
			}()
			result <- work(ctx)
		}()

		var err error
		select {
		case err = <-result:
		case <-time.After(loginRunTimeout + chromeCleanupTimeout):
			// Something ignored ctx. Give up on it, or no login could ever start again.
			err = networkError(fmt.Errorf("login did not finish within %v", loginRunTimeout))
		}
		a.finishRun(run, b, rejectedTicket, err)
	}()
	return run
}

func (a *Auth) finishRun(run *loginRun, b *backoff, rejectedTicket string, err error) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	defer close(run.done)
	a.run = nil

	switch {
	case err == nil && !a.usable(rejectedTicket):
		// Without this, a wrong system clock would cause a login per request.
		err = errors.New("the new session is already expired; check the system clock")
	case err != nil && b == &a.login && a.usable(rejectedTicket):
		err = nil // a session was imported in the meantime
	}
	if err == nil {
		a.login.reset()
		a.renew.reset()
		return
	}

	failure := toUnavailable(err)
	b.fail(failure.Reason, failure.RetryAfter)
	if b == &a.renew && failure.RetryAfter > a.login.remaining() {
		// Ubisoft asked us to wait, which goes for a full login as well.
		a.login.until, a.login.reason = b.until, b.reason
	}
	run.err = &upstream.UnavailableError{Reason: failure.Reason, RetryAfter: b.remaining(), Err: failure.Err}

	kind := "Login"
	if b == &a.renew {
		kind = "Early renewal (the current session stays in use)"
	}
	a.logger.Printf("%s failed: %v. Next attempt in %v. To supply a session by hand, run: ubi-go session import",
		kind, run.err, b.remaining().Round(time.Second))
}

// await waits for a run to end. Once the run is older than limit (0 = no limit)
// it fails at once, so requests don't pile up behind a slow browser login.
func (a *Auth) await(ctx context.Context, run *loginRun, limit time.Duration) error {
	var expired <-chan time.Time
	if limit > 0 {
		timer := time.NewTimer(time.Until(run.started.Add(limit)))
		defer timer.Stop()
		expired = timer.C
	}

	cause := errors.New("a login is still running")
	select {
	case <-run.done:
		return run.err
	case <-ctx.Done():
		cause = ctx.Err()
	case <-expired:
	}
	return &upstream.UnavailableError{Reason: upstream.ReasonNoSession, RetryAfter: callerWait, Err: cause}
}

// establishSession loads, refreshes or creates a session, ignoring a stored one
// that uses rejectedTicket. It only runs inside a loginRun.
func (a *Auth) establishSession(ctx context.Context, rejectedTicket string) error {
	stored := a.storedSessions(ctx)
	for i := range stored {
		if !a.isExpired(&stored[i]) && stored[i].Ticket != rejectedTicket {
			a.setSession(stored[i])
			a.logger.Println("Using cached Ubisoft session")
			if file, err := readSessionFile(); err != nil || file.Ticket != stored[i].Ticket {
				a.persist(ctx, &stored[i]) // it came from the cache, which may not last
			}
			return nil
		}
	}

	a.logger.Println("Cached session missing, expired or rejected, logging in...")

	// After a restart only the stored sessions have a rememberMeTicket.
	var failure error = errors.New("no usable session or rememberMeTicket")
	for _, previous := range append([]UserData{a.session()}, stored...) {
		ticket := previous.RememberMeTicket
		if ticket == "" || a.isRefused(ticket) {
			continue
		}
		a.logger.Println("Attempting session refresh via rememberMeTicket...")
		if failure = a.refreshSession(ctx, previous); failure == nil {
			return nil
		}
		a.logger.Printf("Session refresh failed: %v", failure)

		if !errors.Is(failure, errTicketRefused) {
			break // the problem isn't this ticket
		}
	}

	// A browser login uses the same endpoint, so it can't help here.
	if toUnavailable(failure).Reason == upstream.ReasonRateLimited {
		return failure
	}

	browserLogins := a.browserLogins
	if browserLogins == nil {
		browserLogins = a.loginWithBrowser
	}
	if err := browserLogins(ctx); !errors.Is(err, errNoBrowserLogin) {
		return err
	}
	return failure
}

var errNoBrowserLogin = errors.New("browser login is not configured")

// loginWithBrowser tries each configured account once.
func (a *Auth) loginWithBrowser(ctx context.Context) error {
	accounts := a.config.GetUbisoftAccounts()
	if a.config.GetChromiumCommand() == "" || len(accounts) == 0 {
		return errNoBrowserLogin
	}

	var failure error
	for i, account := range accounts {
		a.logger.Printf("Browser login attempt %d/%d (account: %s)", i+1, len(accounts), account["email"])
		if failure = a.browserLogin(ctx, account["email"], account["password"]); failure == nil {
			return nil
		}
		a.logger.Printf("Browser login failed: %v", failure)

		if ctx.Err() != nil || toUnavailable(failure).Reason == upstream.ReasonRateLimited {
			break
		}
	}
	return failure
}

func (a *Auth) isRefused(rememberMeTicket string) bool {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	return a.refused[rememberMeTicket]
}

func (a *Auth) markRefused(rememberMeTicket string) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.refused == nil {
		a.refused = map[string]bool{}
	}
	a.refused[rememberMeTicket] = true
}
