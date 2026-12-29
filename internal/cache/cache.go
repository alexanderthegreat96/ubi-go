package cache

import (
	"alexanderthegreat96/ubi-go/internal/config"
	"alexanderthegreat96/ubi-go/internal/constants"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/alexanderthegreat96/envparser/v3"
	"github.com/redis/go-redis/v9"
)

/*
Package cache provides a wrapper around go-redis/v9, falling back to memory when
Redis is unavailable, with convenient methods for:

  - Adding, retrieving, and deleting elements.
  - Managing FIFO queues with optional uniqueness constraints.

Simple cache usage:

	ctx := context.Background()

	cache, err := NewCache(env, logger)
	if err != nil {
	    log.Fatalf("Failed to initialize cache: %v", err)
	}

	// Store an item for 60 seconds
	if _, err := cache.Put(ctx, "greeting", "Hello, world!", 60); err != nil {
	    log.Fatalf("Failed to put item: %v", err)
	}

	// Retrieve an item
	value, err := cache.Get(ctx, "greeting")
	if err != nil {
	    log.Fatalf("Failed to get item: %v", err)
	}
	log.Printf("Cached value: %s", value.Data)

	// Check if it exists
	exists, _ := cache.Exists(ctx, "greeting")
	log.Printf("Key exists? %v", exists)

	// Delete the item
	if _, err := cache.Delete(ctx, "greeting"); err != nil {
	    log.Fatalf("Failed to delete item: %v", err)
	}

Queue processing usage:

	// Enqueue some work (unique items)
	_, _ = cache.EnqueueItemUnique(ctx, "emailQueue", "user1@example.com", "user1")
	_, _ = cache.EnqueueItemUnique(ctx, "emailQueue", "user2@example.com", "user2")

	// Define how to process each queue item
	processEmail := func(email string) error {
	    log.Printf("Sending email to %s", email)
	    time.Sleep(500 * time.Millisecond) // Simulate work
	    return nil
	}

	// Process the queue until empty or context is canceled
	err = cache.ProcessQueue(
	    ctx,
	    "emailQueue", // queue name
	    processEmail, // processFunc
	    true,         // isUnique: clear unique set when done
	    5,            // timeout in seconds for BRPop
	)

	if err != nil {
	    log.Fatalf("Queue processing stopped: %v", err)
	}
*/

// ErrCacheMiss is returned when a cache key is not found.
var ErrCacheMiss = redis.Nil

// ErrRedisUnavailable is returned by operations that can't do without Redis.
var ErrRedisUnavailable = errors.New("redis is unavailable")

const (
	// Successful writes are kept in memory too, so this bounds normal memory use
	// as well as what survives a Redis outage.
	maxMemoryEntries = 1000

	// While Redis is down, requests skip it and it is checked this often.
	redisRetryInterval = 5 * time.Second

	// Bounds one operation, including connecting and retrying.
	redisOperationTimeout = 2 * time.Second

	redisCheckKey = "cache-check"
)

// NewCache always returns a usable cache. Without Redis, whether by choice or
// because of an outage, entries are kept in memory.
func NewCache(env *envparser.EnvData, logger *log.Logger) (*Cache, error) {
	return newCache(env, logger, redisRetryInterval), nil
}

func newCache(env *envparser.EnvData, logger *log.Logger, retryInterval time.Duration) *Cache {
	c := &Cache{
		logger:        logger,
		config:        config.AppConfig(env),
		memory:        newMemoryStore(maxMemoryEntries),
		retryInterval: retryInterval,
		closed:        make(chan struct{}),
	}

	if strings.TrimSpace(c.config.GetRedisHost()) == "" {
		logger.Println("REDIS_HOST is empty, caching in memory only")
		return c
	}

	timeout := constants.DEFAULT_REDIS_TIMEOUT * time.Second
	c.client = redis.NewClient(&redis.Options{
		Addr:                  fmt.Sprintf("%s:%d", c.config.GetRedisHost(), c.config.GetRedisPort()),
		Password:              c.config.GetRedisPass(),
		DB:                    0,
		DialTimeout:           timeout,
		ReadTimeout:           timeout,
		WriteTimeout:          timeout,
		MaxRetries:            constants.DEFAULT_REDIS_RETRIES,
		ContextTimeoutEnabled: true,
	})
	if err := c.checkRedis(); err != nil {
		c.redisFailed(err)
	}
	return c
}

// Close stops the background check and closes the connections to Redis.
func (c *Cache) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.closed:
		return nil
	default:
	}
	close(c.closed)
	c.down = true
	if c.client == nil {
		return nil
	}
	return c.client.Close()
}

func (c *Cache) Put(ctx context.Context, key string, value string, ttl int) (CacheResult, error) {
	if key == "" {
		return CacheResult{}, fmt.Errorf("cache key cannot be empty")
	}
	return c.SetData(ctx, key, value, ttl)
}

func (c *Cache) Get(ctx context.Context, key string) (CacheResult, error) {
	if key == "" {
		return CacheResult{}, fmt.Errorf("no cache key provided")
	}

	fullKey := c.fullKey(key)
	var data string
	err := c.onRedis(ctx, func(ctx context.Context) (err error) {
		data, err = c.client.Get(ctx, fullKey).Result()
		return err
	})
	if errors.Is(err, ErrRedisUnavailable) {
		var ok bool
		if data, ok = c.memory.get(fullKey); ok {
			err = nil
		} else {
			err = ErrCacheMiss
		}
	}
	if err == ErrCacheMiss {
		return CacheResult{Key: fullKey}, ErrCacheMiss
	}
	if err != nil {
		return CacheResult{}, fmt.Errorf("failed to get data: %w", err)
	}
	return CacheResult{Key: fullKey, Data: data}, nil
}

func (c *Cache) Delete(ctx context.Context, key string) (CacheResult, error) {
	if key == "" {
		return CacheResult{}, fmt.Errorf("cache key cannot be empty")
	}
	return c.ResetData(ctx, key)
}

func (c *Cache) Exists(ctx context.Context, key string) (bool, error) {
	if key == "" {
		return false, fmt.Errorf("cache key cannot be empty")
	}
	fullKey := c.fullKey(key)
	var count int64
	err := c.onRedis(ctx, func(ctx context.Context) (err error) {
		count, err = c.client.Exists(ctx, fullKey).Result()
		return err
	})
	if errors.Is(err, ErrRedisUnavailable) {
		_, ok := c.memory.get(fullKey)
		return ok, nil
	}
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (c *Cache) SetData(ctx context.Context, key, data string, expirationInSeconds int) (CacheResult, error) {
	if key == "" {
		return CacheResult{}, fmt.Errorf("no cache key provided")
	}

	fullKey := c.fullKey(key)
	ttl := time.Duration(expirationInSeconds) * time.Second
	err := c.change(ctx, func(ctx context.Context) error {
		return c.client.Set(ctx, fullKey, data, ttl).Err()
	}, func(pending bool) {
		c.memory.set(fullKey, data, ttl, pending)
	})
	if err != nil {
		return CacheResult{}, fmt.Errorf("failed to set data: %w", err)
	}
	return CacheResult{
		Key:                 fullKey,
		Data:                data,
		ExpirationInSeconds: expirationInSeconds,
	}, nil
}

func (c *Cache) ResetData(ctx context.Context, key string) (CacheResult, error) {
	if key == "" {
		return CacheResult{}, fmt.Errorf("no cache key provided")
	}

	fullKey := c.fullKey(key)
	var deleted bool
	err := c.change(ctx, func(ctx context.Context) error {
		count, err := c.client.Del(ctx, fullKey).Result()
		deleted = count > 0
		return err
	}, func(pending bool) {
		_, inMemory := c.memory.get(fullKey)
		deleted = deleted || inMemory
		// A pending deletion is recorded even if memory has no copy: Redis may.
		c.memory.delete(fullKey, pending)
	})
	if err != nil {
		return CacheResult{}, fmt.Errorf("failed to reset data: %w", err)
	}
	if !deleted {
		return CacheResult{}, fmt.Errorf("no data to reset: %w", ErrCacheMiss)
	}
	return CacheResult{
		Key:     fullKey,
		Message: "Data deleted successfully",
	}, nil
}

// Queues live in Redis only: without it, their functions fail at once with
// ErrRedisUnavailable.
func (c *Cache) EnqueueItem(ctx context.Context, queueName, item string) (CacheResult, error) {
	if queueName == "" || item == "" {
		return CacheResult{}, fmt.Errorf("queue name or item cannot be empty")
	}

	fullQueueName := c.fullKey(queueName)
	err := c.onRedis(ctx, func(ctx context.Context) error {
		return c.client.LPush(ctx, fullQueueName, item).Err()
	})
	if err != nil {
		return CacheResult{}, fmt.Errorf("failed to enqueue item: %w", err)
	}
	return CacheResult{
		Queue: fullQueueName,
		Item:  item,
	}, nil
}

func (c *Cache) EnqueueItemUnique(ctx context.Context, queueName, item, itemID string) (CacheResult, error) {
	if queueName == "" || item == "" || itemID == "" {
		return CacheResult{}, fmt.Errorf("queue name, item, or itemID cannot be empty")
	}

	fullQueueName := c.fullKey(queueName)
	uniqueSetName := c.fullKey(queueName + "_set")
	var isMember bool
	err := c.onRedis(ctx, func(ctx context.Context) (err error) {
		isMember, err = c.client.SIsMember(ctx, uniqueSetName, itemID).Result()
		if err != nil || isMember {
			return err
		}
		if err = c.client.LPush(ctx, fullQueueName, item).Err(); err != nil {
			return err
		}
		return c.client.SAdd(ctx, uniqueSetName, itemID).Err()
	})
	if err != nil {
		return CacheResult{}, fmt.Errorf("failed to enqueue unique item: %w", err)
	}
	if isMember {
		return CacheResult{}, fmt.Errorf("failed to enqueue unique item: duplicate item not added: %s", itemID)
	}
	return CacheResult{
		Queue: fullQueueName,
		Item:  item,
	}, nil
}

func (c *Cache) DequeueItem(ctx context.Context, queueName string, timeout int) (CacheResult, error) {
	if queueName == "" {
		return CacheResult{}, fmt.Errorf("queue name cannot be empty")
	}

	fullQueueName := c.fullKey(queueName)
	var item []string
	// Waits for an item, so only the caller's timeout applies.
	err := c.onRedisUnbounded(ctx, func(ctx context.Context) (err error) {
		item, err = c.client.BRPop(ctx, time.Duration(timeout)*time.Second, fullQueueName).Result()
		return err
	})
	if err == redis.Nil {
		return CacheResult{}, fmt.Errorf("failed to dequeue item: queue empty or timeout: %s", fullQueueName)
	}
	if err != nil {
		return CacheResult{}, fmt.Errorf("failed to dequeue item: %w", err)
	}
	return CacheResult{
		Queue: fullQueueName,
		Item:  item[1], // BRPop returns [key, value]
	}, nil
}

func (c *Cache) ProcessQueue(
	ctx context.Context,
	queueName string,
	processFunc func(string) error,
	isUnique bool,
	timeout int,
) error {
	if queueName == "" {
		return fmt.Errorf("queue name cannot be empty")
	}

	fullQueueName := c.fullKey(queueName)
	uniqueSetName := c.fullKey(queueName + "_set")

	defer func() {
		if err := c.clearUniqueIfNeeded(ctx, isUnique, uniqueSetName); err != nil {
			c.logger.Printf("Error during unique set cleanup: %v", err)
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			item, err := c.DequeueItem(ctx, queueName, timeout)
			if err != nil {
				c.logger.Printf("Queue %s is empty or error occurred: %v", fullQueueName, err)
				return nil // cleanup happens via defer
			}
			if item.Item == "" {
				return nil // cleanup happens via defer
			}

			if err := func() error {
				defer func() {
					if r := recover(); r != nil {
						c.logger.Printf("Panic recovered while processing item %s: %v", item.Item, r)
					}
				}()
				return processFunc(item.Item)
			}(); err != nil {
				c.logger.Printf("Error processing item %s: %v", item.Item, err)
			} else {
				c.logger.Printf("Processed item: %s", item.Item)
			}
		}
	}
}

func (c *Cache) ClearCache(ctx context.Context, prefix string) (CacheResult, error) {
	if prefix == "" {
		prefix = c.config.GetRedisGlobalCacheKey()
	}
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}

	deletedKeysCount := 0
	// Many round trips, so the timeout of a single operation doesn't fit.
	err := c.onRedisUnbounded(ctx, func(ctx context.Context) error {
		var cursor uint64
		for {
			keys, nextCursor, err := c.client.Scan(ctx, cursor, prefix+"*", 0).Result()
			if err != nil {
				return err
			}
			if len(keys) > 0 {
				if err := c.client.Del(ctx, keys...).Err(); err != nil {
					return err
				}
				deletedKeysCount += len(keys)
			}
			cursor = nextCursor
			if cursor == 0 {
				return nil
			}
		}
	})
	inMemory := c.memory.deletePrefix(prefix)
	if c.client == nil {
		deletedKeysCount = inMemory
	} else if err != nil {
		return CacheResult{}, fmt.Errorf("failed to clear cache: %w", err)
	}
	return CacheResult{
		Message: fmt.Sprintf("Cleared %d keys with prefix '%s'", deletedKeysCount, prefix),
	}, nil
}

// change applies a change to Redis and to memory, or to memory alone while Redis
// is down. It is then pending, to be copied to Redis later.
func (c *Cache) change(ctx context.Context, onRedis func(context.Context) error, inMemory func(pending bool)) error {
	for {
		err := c.onRedis(ctx, onRedis)
		if err == nil || c.client == nil {
			inMemory(false)
			return nil
		}
		if !errors.Is(err, ErrRedisUnavailable) {
			return err
		}
		if c.changePending(inMemory) {
			return nil
		}
		// Redis came back in the meantime.
	}
}

func (c *Cache) changePending(inMemory func(pending bool)) bool {
	c.switching.RLock()
	defer c.switching.RUnlock()
	if !c.isDown() {
		return false
	}
	inMemory(true)
	return true
}

// onRedis runs an operation on Redis. It returns ErrRedisUnavailable, without
// waiting if Redis is already known to be down, when the caller should do
// without it.
func (c *Cache) onRedis(ctx context.Context, fn func(context.Context) error) error {
	return c.onRedisUnbounded(ctx, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, redisOperationTimeout)
		defer cancel()
		return fn(ctx)
	})
}

func (c *Cache) onRedisUnbounded(ctx context.Context, fn func(context.Context) error) error {
	if c.client == nil || c.isDown() {
		return ErrRedisUnavailable
	}
	err := fn(ctx)
	if err == nil || err == redis.Nil {
		return err
	}
	// The caller gave up, or used a key of another type: Redis itself is fine.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if redis.HasErrorPrefix(err, "WRONGTYPE") {
		return err
	}
	c.redisFailed(err)
	return fmt.Errorf("%w: %w", ErrRedisUnavailable, err)
}

func (c *Cache) isDown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.down
}

// redisFailed makes operations skip Redis until awaitRedis finds it working.
func (c *Cache) redisFailed(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return
	}
	c.down = true
	c.logger.Printf("Redis is unavailable, caching in memory until it is back: %v", err)
	go c.awaitRedis()
}

func (c *Cache) awaitRedis() {
	ticker := time.NewTicker(c.retryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-ticker.C:
		}
		if c.checkRedis() == nil && c.switchToRedis() {
			return
		}
	}
}

// switchToRedis first copies over the changes Redis missed. Otherwise it would
// answer with what it had before the outage, such as an old session.
func (c *Cache) switchToRedis() bool {
	if !c.copyPending() {
		return false
	}

	// Only the few changes made during that copy are left. New ones have to wait,
	// or under load there would always be another.
	c.switching.Lock()
	defer c.switching.Unlock()
	if !c.copyPending() {
		return false
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.closed:
		return true
	default:
	}
	c.down = false
	c.logger.Println("Redis is available again")
	return true
}

// checkRedis writes, as a full or read-only Redis still answers a PING.
func (c *Cache) checkRedis() error {
	ctx, cancel := context.WithTimeout(context.Background(), redisOperationTimeout)
	defer cancel()
	return c.client.Set(ctx, c.fullKey(redisCheckKey), "ok", time.Minute).Err()
}

func (c *Cache) copyPending() bool {
	for _, entry := range c.memory.pendingChanges() {
		if err := c.copyToRedis(entry); err != nil {
			return false
		}
		c.memory.synced(entry)
	}
	return true
}

func (c *Cache) copyToRedis(entry memoryEntry) error {
	ctx, cancel := context.WithTimeout(context.Background(), redisOperationTimeout)
	defer cancel()
	if entry.gone() {
		return c.client.Del(ctx, entry.key).Err()
	}
	var ttl time.Duration
	if !entry.expiresAt.IsZero() {
		// Redis takes 0 as "never expires".
		ttl = max(time.Until(entry.expiresAt), time.Millisecond)
	}
	return c.client.Set(ctx, entry.key, entry.value, ttl).Err()
}

func (c *Cache) fullKey(key string) string {
	return fmt.Sprintf("%s:%s", c.config.GetRedisGlobalCacheKey(), key)
}

// use for clearing elements if they are unique - applies to queues
func (c *Cache) clearUniqueIfNeeded(ctx context.Context, isUnique bool, uniqueSetName string) error {
	if !isUnique {
		return nil
	}

	var typ string
	err := c.onRedis(ctx, func(ctx context.Context) (err error) {
		typ, err = c.client.Type(ctx, uniqueSetName).Result()
		if err != nil || typ != "set" {
			return err
		}
		return c.client.Del(ctx, uniqueSetName).Err()
	})
	if err != nil {
		return fmt.Errorf("failed to clear unique set: %w", err)
	}
	if typ != "set" {
		return fmt.Errorf("failed to clear unique set: set not found: %s", uniqueSetName)
	}
	c.logger.Printf("Unique set '%s' cleared", uniqueSetName)
	return nil
}
