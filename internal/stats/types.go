package stats

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"log"
)

type requester interface {
	MakeRequest(ctx context.Context, method, url string, body any, customHeaders map[string]string) (map[string]any, error)
}

type StatsService struct {
	logger *log.Logger
	cache  cache.Store // may be nil
	global requester
	config *config.Config

	batches cache.Group[map[string]map[string]any]
	cards   cache.Group[map[string]any]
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
