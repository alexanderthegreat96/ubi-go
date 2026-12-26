package stats

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"errors"
	"io"
	"log"
	"net/url"
	"strings"
	"testing"
)

type fakeCache struct {
	data map[string]string
	err  error
	gets int
}

func (c *fakeCache) Get(_ context.Context, key string) (cache.CacheResult, error) {
	c.gets++
	if c.err != nil {
		return cache.CacheResult{}, c.err
	}
	if data, ok := c.data[key]; ok {
		return cache.CacheResult{Data: data}, nil
	}
	return cache.CacheResult{}, cache.ErrCacheMiss
}

func (c *fakeCache) Put(_ context.Context, key, value string, _ int) (cache.CacheResult, error) {
	c.data[key] = value
	return cache.CacheResult{}, nil
}

// fakeUbisoft returns stats for every requested profile except "nostats".
type fakeUbisoft struct{ requested []string }

func (f *fakeUbisoft) MakeRequest(_ context.Context, _, rawURL string, _ any, _ map[string]string) (map[string]any, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	ids := u.Query().Get("profileIds")
	f.requested = append(f.requested, ids)
	profiles := []any{}
	for _, id := range strings.Split(ids, ",") {
		if id != "nostats" {
			profiles = append(profiles, map[string]any{"profileId": id, "stats": map[string]any{"kills": 1.0}})
		}
	}
	return map[string]any{"profiles": profiles}, nil
}

func summary(t *testing.T, s *StatsService, ids ...string) string {
	t.Helper()
	results, err := s.GetStats("space", ids)
	if err != nil {
		t.Fatalf("GetStats failed: %v", err)
	}
	var out []string
	for _, r := range results {
		state := "fresh"
		if r["cached"] == true {
			state = "cached"
		}
		out = append(out, r["profileId"].(string)+":"+state)
	}
	return strings.Join(out, " ")
}

func TestGetStats_RequestsOnlyMissingProfiles(t *testing.T) {
	ubi := &fakeUbisoft{}
	s := &StatsService{logger: log.New(io.Discard, "", 0), cache: &fakeCache{data: map[string]string{}}, global: ubi, config: &config.Config{}}

	if got := summary(t, s, "a", "nostats"); got != "a:fresh" {
		t.Errorf("first call: %q", got)
	}
	if got := summary(t, s, "b", "A"); got != "b:fresh a:cached" {
		t.Errorf("partly cached call: %q", got)
	}
	if got := summary(t, s, "a", "b"); got != "a:cached b:cached" {
		t.Errorf("fully cached call: %q", got)
	}
	if got := strings.Join(ubi.requested, " | "); got != "a,nostats | b" {
		t.Errorf("requests to Ubisoft: %q", got)
	}
}

func TestGetStats_WorksWithoutCache(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	broken := &fakeCache{err: errors.New("redis down")}
	s := &StatsService{logger: logger, cache: broken, global: &fakeUbisoft{}, config: &config.Config{}}
	if got := summary(t, s, "a", "b"); got != "a:fresh b:fresh" {
		t.Errorf("broken cache: %q", got)
	}
	if broken.gets != 1 {
		t.Errorf("expected to give up after one failed read, got %d", broken.gets)
	}

	s = NewService(logger, nil, nil, &config.Config{})
	s.global = &fakeUbisoft{}
	if got := summary(t, s, "a"); got != "a:fresh" {
		t.Errorf("nil cache: %q", got)
	}
}
