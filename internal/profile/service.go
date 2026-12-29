package profile

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/global"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
)

func NewService(logger *log.Logger, cache *cache.Cache, cfg *config.Config, global *global.GlobalService) *ProfileService {
	s := &ProfileService{
		logger: logger,
		config: cfg,
		global: global,
	}
	// A nil *cache.Cache stored in the interface would not compare equal to nil.
	if cache != nil {
		s.cache = cache
	}
	return s
}

func (s *ProfileService) GetProfileByUid(identifier string) (UserProfile, error) {
	profile, _, err := s.GetProfileByUidWithMeta(identifier)
	return profile, err
}

// GetProfileByUidWithMeta also tells whether the profile is cached. A stale one
// is returned only while Ubisoft is unavailable.
func (s *ProfileService) GetProfileByUidWithMeta(identifier string) (UserProfile, cache.Freshness, error) {
	s.logger.Printf("Attempting to retrieve username by UUID for: %s", identifier)
	ctx := context.Background()
	cacheKey := fmt.Sprintf("profile:uid:%s", identifier)

	return cache.FetchEntry(ctx, s.cache, &s.lookups, cacheKey, s.lifetime(), func() (UserProfile, error) {
		response, err := s.global.MakeRequest(ctx, "GET", fmt.Sprintf("%s/%s/%s", ubiServicesUrl, ubiServicesProfileUrlV1, identifier), nil, nil)
		if isNotFound(err) {
			return UserProfile{}, fmt.Errorf("%w for uid: %s: %w", ErrNotFound, identifier, err)
		}
		if err != nil {
			return UserProfile{}, fmt.Errorf("failed to retrieve profile: %w", err)
		}
		if len(response) == 0 {
			return UserProfile{}, fmt.Errorf("%w for uid: %s", ErrNotFound, identifier)
		}
		return toUserProfile(response), nil
	})
}

func (s *ProfileService) GetProfileByUsername(username, platform string) (UserProfile, error) {
	profile, _, err := s.GetProfileByUsernameWithMeta(username, platform)
	return profile, err
}

// GetProfileByUsernameWithMeta also tells whether the profile is cached. A stale
// one is returned only while Ubisoft is unavailable.
func (s *ProfileService) GetProfileByUsernameWithMeta(username, platform string) (UserProfile, cache.Freshness, error) {
	s.logger.Printf("Searching for Profile Data: %s (%s)", username, platform)
	ctx := context.Background()
	cacheKey := fmt.Sprintf("%s:username:%s:platform:%s", ubisoftProfilesCacheKey, username, platform)

	return cache.FetchEntry(ctx, s.cache, &s.lookups, cacheKey, s.lifetime(), func() (UserProfile, error) {
		params := url.Values{}
		params.Set("nameOnPlatform", username)
		params.Set("platformType", platform)
		url := fmt.Sprintf("https://public-ubiservices.ubi.com/v2/profiles/?%s", params.Encode())
		response, err := s.global.MakeRequest(ctx, "GET", url, nil, nil)
		if isNotFound(err) {
			return UserProfile{}, fmt.Errorf("%w, retry with a different name: %w", ErrNotFound, err)
		}
		if err != nil {
			return UserProfile{}, fmt.Errorf("failed to retrieve profile: %w", err)
		}
		profiles, ok := response["profiles"].([]any)
		if !ok || len(profiles) == 0 {
			return UserProfile{}, fmt.Errorf("%w, retry with a different name", ErrNotFound)
		}
		profile, ok := profiles[0].(map[string]any)
		if !ok {
			return UserProfile{}, fmt.Errorf("unexpected profile format")
		}
		return toUserProfile(profile), nil
	})
}

func (s *ProfileService) lifetime() cache.Lifetime {
	return cache.Lifetime{Fresh: s.config.GetCacheProfileDuration(), Stale: s.config.GetCacheStaleDuration()}
}

func isNotFound(err error) bool {
	var status *upstream.StatusError
	return errors.As(err, &status) && status.StatusCode == http.StatusNotFound
}

func toUserProfile(data map[string]any) UserProfile {
	return UserProfile{
		IdOnPlatform:   fmt.Sprint(data["idOnPlatform"]),
		NameOnPlatform: fmt.Sprint(data["nameOnPlatform"]),
		PlatformType:   fmt.Sprint(data["platformType"]),
		ProfileId:      fmt.Sprint(data["profileId"]),
		UserId:         fmt.Sprint(data["userId"]),
	}
}
