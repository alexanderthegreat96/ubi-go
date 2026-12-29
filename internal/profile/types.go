package profile

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"log"
)

type requester interface {
	MakeRequest(ctx context.Context, method, url string, body any, customHeaders map[string]string) (map[string]any, error)
}

type ProfileService struct {
	logger  *log.Logger
	cache   cache.Store // may be nil
	config  *config.Config
	global  requester
	lookups cache.Group[UserProfile]
}

type UserProfile struct {
	IdOnPlatform   string `json:"IdOnPlatform"`
	NameOnPlatform string `json:"NameOnPlatform"`
	PlatformType   string `json:"PlatformType"`
	ProfileId      string `json:"ProfileId"`
	UserId         string `json:"UserId"`
}
