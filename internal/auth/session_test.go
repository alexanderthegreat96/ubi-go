package auth

import (
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// newSessionTestAuth works in a temp dir (sessions are saved to a relative path)
// and records the Authorization header of each login request.
func newSessionTestAuth(t *testing.T, status int, body string) (*Auth, *[]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	var sent []string
	a := newTestAuth()
	a.config = &config.Config{}
	a.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return a, &sent
}

func testSession(ticket string, validFor time.Duration) UserData {
	return UserData{
		Ticket:           ticket,
		SessionId:        "sid-" + ticket,
		RememberMeTicket: "remember",
		Expiration:       time.Now().UTC().Add(validFor).Format(time.RFC3339),
	}
}

func refreshBody() string {
	return `{"ticket":"new","sessionId":"sid-new","expiration":"` + time.Now().UTC().Add(3*time.Hour).Format(time.RFC3339) + `"}`
}

func TestEnsureSession_RefreshesStoredExpiredSession(t *testing.T) {
	a, sent := newSessionTestAuth(t, http.StatusOK, refreshBody())
	stored := testSession("old", -time.Hour)
	if err := a.saveUserData(context.Background(), &stored); err != nil {
		t.Fatal(err)
	}

	// a.UserData is empty, as after a restart.
	if err := a.EnsureSession(context.Background()); err != nil {
		t.Fatalf("EnsureSession failed: %v", err)
	}
	if len(*sent) != 1 || (*sent)[0] != "rm_v1 t=remember" {
		t.Errorf("expected one rememberMeTicket refresh, got %q", *sent)
	}
	got := a.session()
	if got.Ticket != "new" || got.RememberMeTicket != "remember" {
		t.Errorf("expected new ticket and kept rememberMeTicket, got %+v", got)
	}
}

func TestRenewSession_ReplacesRejectedTicket(t *testing.T) {
	a, sent := newSessionTestAuth(t, http.StatusOK, refreshBody())
	current := testSession("revoked", time.Hour)
	a.setSession(current)
	if err := a.saveUserData(context.Background(), &current); err != nil {
		t.Fatal(err)
	}

	if err := a.RenewSession(context.Background(), "Ubi_v1 t=revoked"); err != nil {
		t.Fatalf("RenewSession failed: %v", err)
	}
	if got, _ := a.GetTicket(); got != "Ubi_v1 t=new" {
		t.Errorf("expected the new ticket, got %q", got)
	}

	// A late 401 for the old ticket uses the session that is already renewed.
	if err := a.RenewSession(context.Background(), "Ubi_v1 t=revoked"); err != nil {
		t.Errorf("second RenewSession failed: %v", err)
	}
	// The new ticket is rejected straight away: no login storm.
	if err := a.RenewSession(context.Background(), "Ubi_v1 t=new"); err == nil {
		t.Error("expected an error during the cooldown")
	}
	if len(*sent) != 1 {
		t.Errorf("expected one login request, got %d", len(*sent))
	}
}

func TestRefreshSession_FailureKeepsSession(t *testing.T) {
	a, _ := newSessionTestAuth(t, http.StatusOK, `{"message":"no ticket here"}`)
	current := testSession("old", time.Hour)
	a.setSession(current)
	if err := a.refreshSession(context.Background(), current); err == nil {
		t.Error("expected an error when the response has no ticket")
	}
	if a.session() != current {
		t.Error("a failed refresh should not change the session")
	}
}

func TestStorageTTLSeconds(t *testing.T) {
	a := newTestAuth()
	session := testSession("t", time.Hour)
	if got := a.storageTTLSeconds(&session); got != rememberMeTTL {
		t.Errorf("refreshable session: expected %d, got %d", rememberMeTTL, got)
	}
	session.RememberMeTicket = ""
	if got := a.storageTTLSeconds(&session); got > 3600 {
		t.Errorf("session without rememberMeTicket should expire with its ticket, got %d", got)
	}
}

func TestCredentials_ConsistentDuringRefresh(t *testing.T) {
	a := newTestAuth()
	a.setSession(testSession("a", time.Hour))
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 1000 {
			a.setSession(testSession("b", time.Hour))
			a.setSession(testSession("a", time.Hour))
		}
	})
	for range 1000 {
		authorization, sessionId, err := a.Credentials()
		if err != nil || sessionId != "sid-"+strings.TrimPrefix(authorization, ticketPrefix) {
			t.Fatalf("mismatched credentials: %q %q %v", authorization, sessionId, err)
		}
	}
	wg.Wait()
}
