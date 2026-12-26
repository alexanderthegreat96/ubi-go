package stats

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"log"
)

type statsCache interface {
	Get(ctx context.Context, key string) (cache.CacheResult, error)
	Put(ctx context.Context, key string, value string, ttl int) (cache.CacheResult, error)
}

type requester interface {
	MakeRequest(ctx context.Context, method, url string, body any, customHeaders map[string]string) (map[string]any, error)
}

type StatsService struct {
	logger *log.Logger
	cache  statsCache // nil when Redis is unavailable
	global requester
	config *config.Config
}

type PlayerIdentifier struct {
	UserId       string
	PlatformType string
}

type SpaceIdMapping struct {
	Platform string
	SpaceId  string
}

type Game struct {
	Platform string
	SpaceId  string
}

type Stats struct {
}
