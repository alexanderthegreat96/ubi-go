package config

import (
	"testing"

	"github.com/alexanderthegreat96/envparser/v3"
)

func TestAppConfig_StaleDuration(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]any
		want int
	}{
		"default":  {map[string]any{}, 7 * 24 * 3600},
		"set":      {map[string]any{"CACHE_STALE_DURATION": "60"}, 60},
		"disabled": {map[string]any{"CACHE_STALE_DURATION": "0"}, 0},
	} {
		if got := AppConfig(&envparser.EnvData{EnvContents: tc.env}).GetCacheStaleDuration(); got != tc.want {
			t.Errorf("%s: expected %d, got %d", name, tc.want, got)
		}
	}
}

// An empty REDIS_HOST means "run without Redis", so it must not turn into the
// default host.
func TestAppConfig_EmptyRedisHostStaysEmpty(t *testing.T) {
	if got := AppConfig(&envparser.EnvData{EnvContents: map[string]any{"REDIS_HOST": ""}}).GetRedisHost(); got != "" {
		t.Errorf("empty: got %q", got)
	}
	if got := AppConfig(&envparser.EnvData{EnvContents: map[string]any{}}).GetRedisHost(); got != "localhost" {
		t.Errorf("not set: got %q", got)
	}
}
