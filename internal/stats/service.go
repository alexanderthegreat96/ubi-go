package stats

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/global"
	"alexanderthegreat96/ubi-go/internal/utils"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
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
// profiles missing from the cache are requested from Ubisoft.
func (s *StatsService) GetStats(spaceId string, identifiers []string) ([]map[string]any, error) {
	if len(identifiers) > 20 {
		return nil, fmt.Errorf("Max of 20 identifiers per request are allowed.")
	}

	// Ids are UUIDs, which Ubisoft returns in lowercase.
	ids := make([]string, len(identifiers))
	for i, id := range identifiers {
		ids[i] = strings.ToLower(id)
	}

	ctx := context.Background()
	found, cacheUp := s.cachedStats(ctx, spaceId, ids)

	var missing []string
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			missing = append(missing, id)
		}
	}

	if len(missing) > 0 {
		fetched, err := s.fetchStats(ctx, spaceId, missing)
		if err != nil {
			return nil, err
		}
		for id, stats := range fetched {
			found[id] = map[string]any{"profileId": id, "cached": false, "stats": stats}
			if !cacheUp {
				continue
			}
			if statsJson, err := utils.ToJson(stats); err == nil {
				if _, err := s.cache.Put(ctx, statsKey(id, spaceId), statsJson, s.config.GetCacheStatsDuration()); err != nil {
					s.logger.Printf("Failed to cache stats: %v", err)
					cacheUp = false
				}
			}
		}
	}

	output := []map[string]any{}
	for _, id := range ids {
		if result, ok := found[id]; ok {
			output = append(output, result)
			delete(found, id) // a repeated id is returned once
		}
	}
	return output, nil
}

func statsKey(profileId, spaceId string) string {
	return fmt.Sprintf("%s:%s:%s", ubisoftStatsCacheKey, profileId, spaceId)
}

// cachedStats returns the cached results by profile id, and whether the cache is
// usable. It gives up at the first failure, as each one waits for a reconnect.
func (s *StatsService) cachedStats(ctx context.Context, spaceId string, identifiers []string) (map[string]map[string]any, bool) {
	found := map[string]map[string]any{}
	if s.cache == nil {
		return found, false
	}
	for _, id := range identifiers {
		entry, err := s.cache.Get(ctx, statsKey(id, spaceId))
		if errors.Is(err, cache.ErrCacheMiss) {
			continue
		}
		if err != nil {
			s.logger.Printf("Stats cache unavailable: %v", err)
			return found, false
		}
		var stats map[string]any
		if json.Unmarshal([]byte(entry.Data), &stats) == nil && stats != nil {
			found[id] = map[string]any{"profileId": id, "cached": true, "stats": stats}
		}
	}
	return found, true
}

// fetchStats requests stats from Ubisoft, by profile id. Profiles without stats
// are left out.
func (s *StatsService) fetchStats(ctx context.Context, spaceId string, identifiers []string) (map[string]map[string]any, error) {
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
	ctx := context.Background()
	cacheKey := fmt.Sprintf("ubi-stats-card:%s:%s", identifier, spaceId)
	if s.cache != nil {
		cachedData, err := s.cache.Get(ctx, cacheKey)
		if err == nil && cachedData.Data != "" {
			var cachedResult map[string]any
			if err := json.Unmarshal([]byte(cachedData.Data), &cachedResult); err == nil {
				return cachedResult, nil
			}
		}
	}

	url := fmt.Sprintf("%s/v1/profiles/%s/statscard?spaceId=%s", ubiServicesUrl, identifier, spaceId)

	resp, err := s.global.MakeRequest(ctx, "GET", url, nil, nil)
	if err != nil {
		return nil, err
	}
	cards, ok := resp["Statscards"].([]any)
	if !ok || len(cards) == 0 {
		return nil, fmt.Errorf("No statscard data found for this UID")
	}
	result := make(map[string]any)
	for _, item := range cards {
		if m, ok := item.(map[string]any); ok {
			if stat, ok := m["statName"].(string); ok {
				result[stat] = m["value"]
			}
		}
	}
	if s.cache != nil {
		if resultJson, err := json.Marshal(result); err == nil {
			s.cache.Put(ctx, cacheKey, string(resultJson), s.config.GetCacheStatsCardDuration())
		}
	}
	return result, nil
}
