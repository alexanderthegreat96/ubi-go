package stats

import (
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexanderthegreat96/envparser/v3"
)

type requestFunc func(url string) (map[string]any, error)

func (f requestFunc) MakeRequest(_ context.Context, _, url string, _ any, _ map[string]string) (map[string]any, error) {
	return f(url)
}

func failing(err error) requestFunc {
	return func(string) (map[string]any, error) { return nil, err }
}

var (
	errOutage   = fmt.Errorf("wrapped: %w", &upstream.UnavailableError{Reason: upstream.ReasonChallenged})
	errNotFound = &upstream.StatusError{StatusCode: 404}
)

// Entries are fresh for a minute and kept for another hour.
func newTestService(ubi requester) (*StatsService, *fakeCache) {
	store := &fakeCache{data: map[string]string{}}
	return &StatsService{
		logger: log.New(io.Discard, "", 0),
		cache:  store,
		global: ubi,
		config: config.AppConfig(&envparser.EnvData{EnvContents: map[string]any{
			"CACHE_STATS_DURATION": "60", "CACHE_STATS_CARD_DURATION": "60", "CACHE_STALE_DURATION": "3600",
		}}),
	}, store
}

func aged(age time.Duration, data string) string {
	return fmt.Sprintf(`{"fetchedAt":%q,"data":%s}`, time.Now().Add(-age).UTC().Format(time.RFC3339Nano), data)
}

func TestGetStats_StaleDuringOutage(t *testing.T) {
	s, store := newTestService(failing(errOutage))
	store.data["v2:ubi-stats:old:space"] = aged(10*time.Minute, `{"kills":1}`)
	store.data["v2:ubi-stats:new:space"] = aged(time.Second, `{"kills":2}`)

	items, err := s.GetStats("space", []string{"old", "new"})
	if err != nil || len(items) != 2 {
		t.Fatalf("got %v, %v", items, err)
	}
	cachedAt, err := time.Parse(time.RFC3339, items[0]["cachedAt"].(string))
	if err != nil || time.Since(cachedAt) < 9*time.Minute || time.Since(cachedAt) > 11*time.Minute {
		t.Errorf("cachedAt: %v, %v", items[0]["cachedAt"], err)
	}
	if items[0]["stale"] != true || items[0]["cached"] != true {
		t.Errorf("stale item: %v", items[0])
	}
	want := map[string]any{"profileId": "new", "cached": true, "stats": map[string]any{"kills": 2.0}}
	if !reflect.DeepEqual(items[1], want) {
		t.Errorf("fresh item: %v", items[1])
	}
}

func TestGetStats_PartialDuringOutage(t *testing.T) {
	s, store := newTestService(failing(errOutage))
	store.data["v2:ubi-stats:old:space"] = aged(10*time.Minute, `{"kills":1}`)
	store.data["v2:ubi-stats:ancient:space"] = aged(2*time.Hour, `{"kills":1}`)

	items, err := s.GetStats("space", []string{"none", "old", "ancient", "NONE"})
	var partial *PartialError
	if !errors.As(err, &partial) || !reflect.DeepEqual(partial.Missing, []string{"none", "ancient"}) {
		t.Fatalf("got error %v", err)
	}
	if u, ok := upstream.AsUnavailable(err); !ok || u.Reason != upstream.ReasonChallenged {
		t.Errorf("the cause is lost: %v", err)
	}
	if len(items) != 1 || items[0]["profileId"] != "old" {
		t.Errorf("got %v", items)
	}

	items, err = s.GetStats("space", []string{"none"})
	if items != nil || !errors.Is(err, errOutage) || errors.As(err, &partial) {
		t.Errorf("nothing cached: got %v, %v", items, err)
	}
}

func TestGetStats_DefinitiveAnswerIsNotHidden(t *testing.T) {
	s, store := newTestService(failing(errNotFound))
	store.data["v2:ubi-stats:old:space"] = aged(10*time.Minute, `{"kills":1}`)
	store.data["v2:ubi-stats:new:space"] = aged(time.Second, `{"kills":1}`)
	if items, err := s.GetStats("space", []string{"old", "new"}); items != nil || !errors.Is(err, errNotFound) {
		t.Errorf("got %v, %v", items, err)
	}

	// Ubisoft answered without this profile, so it has no stats any more.
	s.global = requestFunc(func(string) (map[string]any, error) { return map[string]any{"profiles": []any{}}, nil })
	if items, err := s.GetStats("space", []string{"old"}); len(items) != 0 || err != nil {
		t.Errorf("got %v, %v", items, err)
	}
}

func TestGetStats_IgnoresOldCacheFormat(t *testing.T) {
	s, store := newTestService(&fakeUbisoft{})
	store.data["ubi-stats:a:space"] = `{"kills":9}`
	if got := summary(t, s, "a"); got != "a:fresh" {
		t.Errorf("got %q", got)
	}
	if store.data["ubi-stats:a:space"] != `{"kills":9}` {
		t.Error("the old entry was overwritten")
	}
}

func TestGetStats_ConcurrentLookupsShareOneRequest(t *testing.T) {
	var requests atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	s, _ := newTestService(requestFunc(func(string) (map[string]any, error) {
		requests.Add(1)
		close(started)
		<-release
		return map[string]any{"profiles": []any{
			map[string]any{"profileId": "a", "stats": map[string]any{}},
			map[string]any{"profileId": "b", "stats": map[string]any{}},
		}}, nil
	}))
	s.cache = nil // the fake is not safe for concurrent use

	var wg sync.WaitGroup
	lookup := func(ids ...string) {
		if items, err := s.GetStats("space", ids); err != nil || len(items) != 2 || items[0]["profileId"] != ids[0] {
			t.Errorf("%v: got %v, %v", ids, items, err)
		}
	}
	wg.Go(func() { lookup("a", "b") })
	<-started
	for range 10 {
		wg.Go(func() { lookup("b", "a") })
	}
	time.Sleep(50 * time.Millisecond) // lets the others reach the shared request
	close(release)
	wg.Wait()
	if requests.Load() != 1 {
		t.Errorf("%d requests to Ubisoft", requests.Load())
	}
}

func TestGetStatsCard(t *testing.T) {
	const key = "v2:ubi-stats-card:uid:space"
	s, store := newTestService(requestFunc(func(string) (map[string]any, error) {
		return map[string]any{"Statscards": []any{map[string]any{"statName": "kills", "value": 1.0}}}, nil
	}))
	card, freshness, err := s.GetStatsCardWithMeta("space", "uid")
	if err != nil || freshness.Cached || card["kills"] != 1.0 {
		t.Fatalf("fetched: %v, %+v, %v", card, freshness, err)
	}
	s.global = failing(errOutage)
	if _, freshness, err = s.GetStatsCardWithMeta("space", "uid"); err != nil || !freshness.Cached || freshness.Stale {
		t.Errorf("cached: %+v, %v", freshness, err)
	}

	store.data[key] = aged(10*time.Minute, `{"kills":2}`)
	card, freshness, err = s.GetStatsCardWithMeta("space", "uid")
	if err != nil || !freshness.Stale || freshness.CachedAt.IsZero() || card["kills"] != 2.0 {
		t.Errorf("stale: %v, %+v, %v", card, freshness, err)
	}
	if card, err := s.GetStatsCard("space", "uid"); err != nil || card["kills"] != 2.0 {
		t.Errorf("without meta: %v, %v", card, err)
	}

	s.global = failing(errNotFound)
	card, err = s.GetStatsCard("space", "uid")
	if card != nil || !errors.Is(err, ErrNotFound) || !errors.Is(err, errNotFound) {
		t.Errorf("404: %v, %v", card, err)
	}
	s.global = requestFunc(func(string) (map[string]any, error) { return map[string]any{}, nil })
	if _, err = s.GetStatsCard("space", "uid"); !errors.Is(err, ErrNotFound) || err.Error() != "No statscard data found for this UID" {
		t.Errorf("no cards: %v", err)
	}
	s.global = failing(&upstream.StatusError{StatusCode: 400})
	if _, err = s.GetStatsCard("space", "uid"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("400: %v", err)
	}
}
