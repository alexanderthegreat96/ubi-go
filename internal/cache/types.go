package cache

import (
	"alexanderthegreat96/ubi-go/internal/config"
	"log"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type Cache struct {
	logger        *log.Logger
	client        *redis.Client // nil when running without Redis; it reconnects by itself
	config        *config.Config
	memory        *memoryStore
	retryInterval time.Duration

	mu     sync.Mutex
	down   bool // Redis is skipped until the background check finds it working
	closed chan struct{}

	// Held while changes are made in memory only, and exclusively by the switch
	// back to Redis, so that none of them is missed.
	switching sync.RWMutex
}

type CacheResult struct {
	Key                 string
	Queue               string
	Item                string
	Data                string
	ExpirationInSeconds int
	Message             string
}

type CacheErrorResult struct {
	Error string
}
