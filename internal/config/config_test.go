package config

import (
	"testing"

	"github.com/alexanderthegreat96/envparser/v3"
)

func TestAppConfig_CacheDurationsUseTheirOwnKeys(t *testing.T) {
	cfg := AppConfig(&envparser.EnvData{EnvContents: map[string]any{
		"CACHE_PROFILE_DURATION":    "11",
		"CACHE_STATS_DURATION":      "22",
		"CACHE_STATS_CARD_DURATION": "33",
	}})

	if got := cfg.GetCacheProfileDuration(); got != 11 {
		t.Errorf("profile: expected 11, got %d", got)
	}
	if got := cfg.GetCacheStatsDuration(); got != 22 {
		t.Errorf("stats: expected 22, got %d", got)
	}
	if got := cfg.GetCacheStatsCardDuration(); got != 33 {
		t.Errorf("stats card: expected 33, got %d", got)
	}
}
