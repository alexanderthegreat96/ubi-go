package global

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMakeRequest_401RetriesWithDifferentTicket(t *testing.T) {
	t.Chdir(t.TempDir())
	expiration := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)

	// A newer session is already stored, so renewing needs no network.
	stored, _ := json.Marshal(auth.UserData{Ticket: "fresh", SessionId: "s2", Expiration: expiration})
	if err := os.Mkdir("caching", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("caching/ubisoft-user.json", stored, 0600); err != nil {
		t.Fatal(err)
	}

	logger := log.New(io.Discard, "", 0)
	authService := auth.NewAuth(logger, nil, &config.Config{})
	authService.UserData = auth.UserData{Ticket: "revoked", SessionId: "s1", Expiration: expiration}

	var sent []string
	s := NewService(logger, authService, nil, nil)
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		ticket := r.Header.Get("Authorization")
		sent = append(sent, ticket+" "+r.Header.Get("Ubi-SessionId"))
		status := http.StatusOK
		if ticket == "Ubi_v1 t=revoked" {
			status = http.StatusUnauthorized
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}

	if _, err := s.MakeRequest(context.Background(), "GET", "https://example.invalid", nil, nil); err != nil {
		t.Fatalf("MakeRequest failed: %v", err)
	}
	if got := strings.Join(sent, ", "); got != "Ubi_v1 t=revoked s1, Ubi_v1 t=fresh s2" {
		t.Errorf("unexpected requests: %s", got)
	}
}
