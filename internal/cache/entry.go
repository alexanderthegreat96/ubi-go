package cache

import (
	"alexanderthegreat96/ubi-go/internal/upstream"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Store is the part of Cache that entries need.
type Store interface {
	Get(ctx context.Context, key string) (CacheResult, error)
	Put(ctx context.Context, key string, value string, ttl int) (CacheResult, error)
}

// Freshness tells where a value came from. CachedAt is when it was fetched from
// Ubisoft, and is zero for a value that was not cached.
type Freshness struct {
	Cached   bool
	Stale    bool // past its normal lifetime, served because Ubisoft is unavailable
	CachedAt time.Time
}

// Lifetime is in seconds. An entry is fresh for Fresh seconds, or forever if
// that is 0, and is then kept for another Stale seconds in case Ubisoft is
// unavailable.
type Lifetime struct {
	Fresh int
	Stale int
}

func (l Lifetime) ttl() int {
	if l.Fresh <= 0 {
		return 0
	}
	return l.Fresh + max(l.Stale, 0)
}

// Entries used to be stored without a fetch time. Their keys are left alone, so
// neither this version nor an older one misreads the other's data.
const entryKeyPrefix = "v2:"

type entry struct {
	FetchedAt time.Time       `json:"fetchedAt"`
	Data      json.RawMessage `json:"data"`
}

// SaveEntry stores a value fetched just now.
func SaveEntry(ctx context.Context, store Store, key string, value any, life Lifetime) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to encode cache entry: %w", err)
	}
	stored, err := json.Marshal(entry{FetchedAt: time.Now().UTC(), Data: data})
	if err != nil {
		return fmt.Errorf("failed to encode cache entry: %w", err)
	}
	_, err = store.Put(ctx, entryKeyPrefix+key, string(stored), life.ttl())
	return err
}

// LoadEntry reads a value written by SaveEntry. The caller decides whether a
// stale one may be used. Unreadable entries count as a miss.
func LoadEntry[T any](ctx context.Context, store Store, key string, life Lifetime) (T, Freshness, error) {
	var value, none T
	result, err := store.Get(ctx, entryKeyPrefix+key)
	if err != nil {
		return none, Freshness{}, err
	}
	var stored entry
	if json.Unmarshal([]byte(result.Data), &stored) != nil || stored.FetchedAt.IsZero() ||
		len(stored.Data) == 0 || string(stored.Data) == "null" ||
		json.Unmarshal(stored.Data, &value) != nil {
		return none, Freshness{}, ErrCacheMiss
	}

	// The age is checked too, so shorter durations apply to existing entries.
	age := time.Since(stored.FetchedAt)
	if ttl := life.ttl(); ttl > 0 && age >= time.Duration(ttl)*time.Second {
		return none, Freshness{}, ErrCacheMiss
	}
	stale := life.Fresh > 0 && age >= time.Duration(life.Fresh)*time.Second
	return value, Freshness{Cached: true, Stale: stale, CachedAt: stored.FetchedAt}, nil
}

// FetchEntry returns the cached value if it is fresh, and otherwise calls fetch,
// once for concurrent callers. A stale value is returned only if fetch reports
// that Ubisoft is unavailable. store may be nil.
func FetchEntry[T any](ctx context.Context, store Store, group *Group[T], key string, life Lifetime, fetch func() (T, error)) (T, Freshness, error) {
	var cached T
	var freshness Freshness
	if store != nil {
		// Without a readable cache, the value is simply fetched.
		cached, freshness, _ = LoadEntry[T](ctx, store, key, life)
		if freshness.Cached && !freshness.Stale {
			return cached, freshness, nil
		}
	}

	value, err := group.Do(key, func() (T, error) {
		value, err := fetch()
		if err == nil && store != nil {
			// Not caching it only costs another request later.
			_ = SaveEntry(ctx, store, key, value, life)
		}
		return value, err
	})
	if err == nil {
		return value, Freshness{}, nil
	}
	if _, unavailable := upstream.AsUnavailable(err); unavailable && freshness.Cached {
		return cached, freshness, nil
	}
	var none T
	return none, Freshness{}, err
}
