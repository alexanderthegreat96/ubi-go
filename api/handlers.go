package api

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/profile"
	"alexanderthegreat96/ubi-go/internal/report"
	"alexanderthegreat96/ubi-go/internal/stats"
	"context"
	"log"
)

// The parts of the services the handlers use, so tests can replace them.
type (
	statsProvider interface {
		GetStats(spaceId string, identifiers []string) ([]map[string]any, error)
		GetStatsCardWithMeta(spaceId, identifier string) (map[string]any, cache.Freshness, error)
	}
	profileProvider interface {
		GetProfileByUidWithMeta(uid string) (profile.UserProfile, cache.Freshness, error)
		GetProfileByUsernameWithMeta(username, platform string) (profile.UserProfile, cache.Freshness, error)
	}
	reportSender interface {
		HandleReport(ctx context.Context, payload report.ReportPayload) (map[string]any, error)
	}
	sessionReporter interface {
		Status() auth.Status
	}
)

// Handlers holds the services the HTTP handlers depend on. The handlers
// themselves live in per-area files (profile.go, stats.go, report.go,
// system.go), each next to the documentation for its endpoints.
type Handlers struct {
	reportService  reportSender
	logger         *log.Logger
	statsService   statsProvider
	profileService profileProvider
	authService    sessionReporter
}

func NewHandlers(logger *log.Logger, statsService *stats.StatsService, reportService *report.ReportService, profileService *profile.ProfileService, authService *auth.Auth) *Handlers {
	return &Handlers{
		logger:         logger,
		statsService:   statsService,
		reportService:  reportService,
		profileService: profileService,
		authService:    authService,
	}
}
