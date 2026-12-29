package profile

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"testing"
	"time"

	"github.com/alexanderthegreat96/envparser/v3"
)

type fakeUbisoft struct {
	response map[string]any
	err      error
}

func (f *fakeUbisoft) MakeRequest(context.Context, string, string, any, map[string]string) (map[string]any, error) {
	return f.response, f.err
}

func TestProfiles_FreshStaleAndNotFound(t *testing.T) {
	player := map[string]any{"nameOnPlatform": "new", "profileId": "uid"}
	outage := &upstream.UnavailableError{Reason: upstream.ReasonNetwork}
	notFound := &upstream.StatusError{StatusCode: 404}

	for name, tc := range map[string]struct {
		key        string
		found      map[string]any
		empty      map[string]any
		notFoundIs string
		get        func(*ProfileService) (UserProfile, cache.Freshness, error)
	}{
		"uid": {
			key: "v2:profile:uid:uid", found: player, empty: nil,
			notFoundIs: "no profile found for uid: uid",
			get: func(s *ProfileService) (UserProfile, cache.Freshness, error) {
				return s.GetProfileByUidWithMeta("uid")
			},
		},
		"username": {
			key: "v2:ubi-profile:username:name:platform:uplay", found: map[string]any{"profiles": []any{player}},
			empty:      map[string]any{"profiles": []any{}},
			notFoundIs: "no profile found, retry with a different name",
			get: func(s *ProfileService) (UserProfile, cache.Freshness, error) {
				return s.GetProfileByUsernameWithMeta("name", "uplay")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := &envparser.EnvData{EnvContents: map[string]any{
				"REDIS_HOST": "", "CACHE_PROFILE_DURATION": "60", "CACHE_STALE_DURATION": "3600",
			}}
			logger := log.New(io.Discard, "", 0)
			store, _ := cache.NewCache(env, logger)
			s := NewService(logger, store, config.AppConfig(env), nil)
			age := func(age time.Duration) {
				data := fmt.Sprintf(`{"fetchedAt":%q,"data":{"NameOnPlatform":"old"}}`, time.Now().Add(-age).UTC().Format(time.RFC3339))
				if _, err := store.Put(context.Background(), tc.key, data, 0); err != nil {
					t.Fatal(err)
				}
			}

			s.global = &fakeUbisoft{response: tc.found}
			if got, freshness, err := tc.get(s); err != nil || freshness.Cached || got.NameOnPlatform != "new" {
				t.Errorf("fetched: %+v, %+v, %v", got, freshness, err)
			}
			s.global = &fakeUbisoft{err: outage}
			if got, freshness, err := tc.get(s); err != nil || !freshness.Cached || freshness.Stale || got.NameOnPlatform != "new" {
				t.Errorf("cached: %+v, %+v, %v", got, freshness, err)
			}
			age(10 * time.Minute)
			if got, freshness, err := tc.get(s); err != nil || !freshness.Stale || got.NameOnPlatform != "old" {
				t.Errorf("stale: %+v, %+v, %v", got, freshness, err)
			}
			s.global = &fakeUbisoft{err: notFound}
			if _, _, err := tc.get(s); !errors.Is(err, ErrNotFound) || !errors.Is(err, notFound) {
				t.Errorf("404: %v", err)
			}
			s.global = &fakeUbisoft{response: tc.empty}
			if _, _, err := tc.get(s); !errors.Is(err, ErrNotFound) || err.Error() != tc.notFoundIs {
				t.Errorf("empty answer: %v", err)
			}
			age(2 * time.Hour)
			s.global = &fakeUbisoft{err: outage}
			if _, _, err := tc.get(s); !errors.Is(err, outage) || errors.Is(err, ErrNotFound) {
				t.Errorf("past retention: %v", err)
			}
		})
	}
}
