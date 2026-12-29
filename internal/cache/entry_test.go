package cache

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testLife = Lifetime{Fresh: 60, Stale: 600}

func putAged(t *testing.T, c *Cache, key, data string, age time.Duration) {
	t.Helper()
	fetchedAt := time.Now().Add(-age).UTC().Format(time.RFC3339Nano)
	mustPut(t, c, entryKeyPrefix+key, fmt.Sprintf(`{"fetchedAt":%q,"data":%s}`, fetchedAt, data), 0)
}

func TestFetchEntry(t *testing.T) {
	outage := fmt.Errorf("wrapped: %w", &upstream.UnavailableError{Reason: upstream.ReasonNetwork})
	notFound := &upstream.StatusError{StatusCode: 404}

	for name, tc := range map[string]struct {
		age       time.Duration
		life      Lifetime
		fetchErr  error
		want      string
		wantStale bool
		wantCalls int
	}{
		"fresh":                         {age: time.Second, life: testLife, fetchErr: outage, want: "cached"},
		"never expires":                 {age: time.Hour, life: Lifetime{Stale: 600}, fetchErr: outage, want: "cached"},
		"expired, fetched again":        {age: 2 * time.Minute, life: testLife, want: "fetched", wantCalls: 1},
		"expired, unavailable":          {age: 2 * time.Minute, life: testLife, fetchErr: outage, want: "cached", wantStale: true, wantCalls: 1},
		"expired, definitive answer":    {age: 2 * time.Minute, life: testLife, fetchErr: notFound, wantCalls: 1},
		"past retention, unavailable":   {age: time.Hour, life: testLife, fetchErr: outage, wantCalls: 1},
		"stale turned off, unavailable": {age: 2 * time.Minute, life: Lifetime{Fresh: 60}, fetchErr: outage, wantCalls: 1},
	} {
		t.Run(name, func(t *testing.T) {
			c := testCache(t, "", "", io.Discard)
			putAged(t, c, "k", `"cached"`, tc.age)
			calls := 0
			got, freshness, err := FetchEntry(context.Background(), c, &Group[string]{}, "k", tc.life, func() (string, error) {
				calls++
				if tc.fetchErr != nil {
					return "", tc.fetchErr
				}
				return "fetched", nil
			})
			if got != tc.want || calls != tc.wantCalls {
				t.Errorf("got %q after %d fetches", got, calls)
			}
			if tc.want == "" && !errors.Is(err, tc.fetchErr) || tc.want != "" && err != nil {
				t.Errorf("error: %v", err)
			}
			cached := tc.want == "cached"
			if freshness.Cached != cached || freshness.Stale != tc.wantStale || freshness.CachedAt.IsZero() == cached {
				t.Errorf("freshness: %+v", freshness)
			}
		})
	}
}

func TestLoadEntry_UnreadableIsAMiss(t *testing.T) {
	c := testCache(t, "", "", io.Discard)
	for _, data := range []string{"", "nonsense", `{"kills":1}`, `{"fetchedAt":"2026-01-01T00:00:00Z"}`,
		`{"fetchedAt":"2026-01-01T00:00:00Z","data":null}`, `{"fetchedAt":"2026-01-01T00:00:00Z","data":"text"}`} {
		mustPut(t, c, entryKeyPrefix+"k", data, 0)
		if _, _, err := LoadEntry[map[string]any](context.Background(), c, "k", Lifetime{}); err != ErrCacheMiss {
			t.Errorf("%q: got %v", data, err)
		}
	}
}

func TestSaveEntry_KeptPastFreshness(t *testing.T) {
	c := testCache(t, "", "", io.Discard)
	if err := SaveEntry(context.Background(), c, "k", "v", testLife); err != nil {
		t.Fatal(err)
	}
	stored := c.memory.entries["test:v2:k"].Value.(*memoryEntry)
	if left := time.Until(stored.expiresAt); left < 650*time.Second || left > 660*time.Second {
		t.Errorf("kept for %s", left)
	}
}

func TestFetchEntry_ConcurrentCallersShareOneFetch(t *testing.T) {
	const callers = 20
	var group Group[string]
	var fetches, results atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	lookup := func() {
		got, _, err := FetchEntry(context.Background(), nil, &group, "k", testLife, func() (string, error) {
			fetches.Add(1)
			close(started)
			<-release
			return "v", nil
		})
		if got == "v" && err == nil {
			results.Add(1)
		}
	}

	var wg sync.WaitGroup
	wg.Go(lookup)
	<-started
	for range callers - 1 {
		wg.Go(lookup)
	}
	time.Sleep(50 * time.Millisecond) // lets the others reach the shared call
	close(release)
	wg.Wait()
	if fetches.Load() != 1 || results.Load() != callers {
		t.Errorf("%d fetches, %d results", fetches.Load(), results.Load())
	}
}

func TestGroup_PanicReleasesWaiters(t *testing.T) {
	var group Group[string]
	started, release := make(chan struct{}), make(chan struct{})
	go func() {
		defer func() { recover() }()
		group.Do("k", func() (string, error) {
			close(started)
			<-release
			panic("boom")
		})
	}()
	<-started
	waiter := make(chan error)
	go func() {
		_, err := group.Do("k", func() (string, error) { return "own call", nil })
		waiter <- err
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case err := <-waiter:
		if err == nil {
			t.Error("expected an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting caller was never released")
	}
}
