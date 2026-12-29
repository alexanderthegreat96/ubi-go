package stats

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/global"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

func NewService(logger *log.Logger, cache *cache.Cache, global *global.GlobalService, config *config.Config) *StatsService {
	s := &StatsService{
		logger: logger,
		global: global,
		config: config,
	}
	// A nil *cache.Cache stored in the interface would not compare equal to nil.
	if cache != nil {
		s.cache = cache
	}
	return s
}

// GetStats returns the stats of each profile, in the order requested. Only
// profiles without fresh stats in the cache are requested from Ubisoft. If it is
// unavailable, stale stats are used, and a *PartialError comes with the results
// when some profiles have none.
func (s *StatsService) GetStats(spaceId string, identifiers []string) ([]map[string]any, error) {
	if len(identifiers) > 20 {
		return nil, fmt.Errorf("Max of 20 identifiers per request are allowed.")
	}

	// Ids are UUIDs, which Ubisoft returns in lowercase. A repeated id is
	// returned once.
	var ids []string
	for _, id := range identifiers {
		if id = strings.ToLower(id); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}

	ctx := context.Background()
	found, cacheUp := s.cachedStats(ctx, spaceId, ids)

	var outdated []string
	for _, id := range ids {
		if result, ok := found[id]; !ok || result["stale"] == true {
			outdated = append(outdated, id)
		}
	}

	var missing []string
	var unavailable error
	if len(outdated) > 0 {
		fetched, err := s.fetchStats(ctx, spaceId, outdated, cacheUp)
		if _, ok := upstream.AsUnavailable(err); ok && len(found) > 0 {
			unavailable = err
		} else if err != nil {
			return nil, err
		}
		for _, id := range outdated {
			if stats, ok := fetched[id]; ok {
				found[id] = map[string]any{"profileId": id, "cached": false, "stats": stats}
			} else if unavailable == nil {
				delete(found, id) // Ubisoft answered, and has no stats
			} else if _, ok := found[id]; !ok {
				missing = append(missing, id)
			}
		}
	}

	output := []map[string]any{}
	for _, id := range ids {
		if result, ok := found[id]; ok {
			output = append(output, result)
		}
	}
	if len(missing) > 0 {
		return output, &PartialError{Missing: missing, Err: unavailable}
	}
	return output, nil
}

func statsKey(profileId, spaceId string) string {
	return fmt.Sprintf("%s:%s:%s", ubisoftStatsCacheKey, profileId, spaceId)
}

func (s *StatsService) statsLifetime() cache.Lifetime {
	return cache.Lifetime{Fresh: s.config.GetCacheStatsDuration(), Stale: s.config.GetCacheStaleDuration()}
}

// cachedStats returns the cached results by profile id, stale ones included, and
// whether the cache is usable. It gives up at the first failure, as the next
// reads would likely fail too.
func (s *StatsService) cachedStats(ctx context.Context, spaceId string, identifiers []string) (map[string]map[string]any, bool) {
	found := map[string]map[string]any{}
	if s.cache == nil {
		return found, false
	}
	for _, id := range identifiers {
		stats, freshness, err := cache.LoadEntry[map[string]any](ctx, s.cache, statsKey(id, spaceId), s.statsLifetime())
		if errors.Is(err, cache.ErrCacheMiss) {
			continue
		}
		if err != nil {
			s.logger.Printf("Stats cache unavailable: %v", err)
			return found, false
		}
		result := map[string]any{"profileId": id, "cached": true, "stats": stats}
		if freshness.Stale {
			result["stale"] = true
			result["cachedAt"] = freshness.CachedAt.UTC().Format(time.RFC3339)
		}
		found[id] = result
	}
	return found, true
}

// fetchStats requests stats from Ubisoft, by profile id, and caches them.
// Profiles without stats are left out. Concurrent requests for the same profiles
// share the result.
func (s *StatsService) fetchStats(ctx context.Context, spaceId string, identifiers []string, cacheUp bool) (map[string]map[string]any, error) {
	ids := slices.Sorted(slices.Values(identifiers))
	return s.batches.Do(spaceId+":"+strings.Join(ids, ","), func() (map[string]map[string]any, error) {
		fetched, err := s.requestStats(ctx, spaceId, identifiers)
		if err != nil {
			return nil, err
		}
		for id, stats := range fetched {
			if !cacheUp {
				break
			}
			if err := cache.SaveEntry(ctx, s.cache, statsKey(id, spaceId), stats, s.statsLifetime()); err != nil {
				s.logger.Printf("Failed to cache stats: %v", err)
				cacheUp = false
			}
		}
		return fetched, nil
	})
}

func (s *StatsService) requestStats(ctx context.Context, spaceId string, identifiers []string) (map[string]map[string]any, error) {
	url := fmt.Sprintf("%s/v1/profiles/stats?spaceId=%s&profileIds=%s",
		ubiServicesUrl, spaceId, strings.Join(identifiers, ","))

	res, err := s.global.MakeRequest(ctx, "GET", url, nil, nil)
	if err != nil {
		return nil, err
	}

	profilesRaw, ok := res["profiles"]
	if !ok {
		return nil, fmt.Errorf("no profile data found")
	}
	profiles, ok := profilesRaw.([]any)
	if !ok {
		return nil, fmt.Errorf("profiles is not a list")
	}

	fetched := map[string]map[string]any{}
	for _, itemRaw := range profiles {
		item, _ := itemRaw.(map[string]any)
		profileId, idOk := item["profileId"].(string)
		stats, statsOk := item["stats"].(map[string]any)
		if idOk && statsOk {
			fetched[strings.ToLower(profileId)] = stats
		}
	}
	return fetched, nil
}

func (s *StatsService) GetStatsCard(spaceId, identifier string) (map[string]any, error) {
	card, _, err := s.GetStatsCardWithMeta(spaceId, identifier)
	return card, err
}

// GetStatsCardWithMeta also tells whether the statscard is cached. A stale one is
// returned only while Ubisoft is unavailable.
func (s *StatsService) GetStatsCardWithMeta(spaceId, identifier string) (map[string]any, cache.Freshness, error) {
	ctx := context.Background()
	cacheKey := fmt.Sprintf("ubi-stats-card:%s:%s", identifier, spaceId)
	life := cache.Lifetime{Fresh: s.config.GetCacheStatsCardDuration(), Stale: s.config.GetCacheStaleDuration()}

	card, freshness, err := cache.FetchEntry(ctx, s.cache, &s.cards, cacheKey, life, func() (map[string]any, error) {
		return s.requestStatsCard(ctx, spaceId, identifier)
	})
	// Concurrent callers get the same map, and may want to add to it.
	return maps.Clone(card), freshness, err
}

func (s *StatsService) requestStatsCard(ctx context.Context, spaceId, identifier string) (map[string]any, error) {
	url := fmt.Sprintf("%s/v1/profiles/%s/statscard?spaceId=%s", ubiServicesUrl, identifier, spaceId)

	resp, err := s.global.MakeRequest(ctx, "GET", url, nil, nil)
	var status *upstream.StatusError
	if errors.As(err, &status) && status.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	if err != nil {
		return nil, err
	}
	cards, ok := resp["Statscards"].([]any)
	if !ok || len(cards) == 0 {
		return nil, ErrNotFound
	}
	result := make(map[string]any)
	for _, item := range cards {
		if m, ok := item.(map[string]any); ok {
			if stat, ok := m["statName"].(string); ok {
				result[stat] = m["value"]
			}
		}
	}
	return result, nil
}
