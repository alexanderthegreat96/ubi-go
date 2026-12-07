package api

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/profile"
	"alexanderthegreat96/ubi-go/internal/report"
	"alexanderthegreat96/ubi-go/internal/stats"
	"log"
)

// Handlers holds the services the HTTP handlers depend on. The handlers
// themselves live in per-area files (profile.go, stats.go, report.go,
// system.go), each next to the documentation for its endpoints.
type Handlers struct {
	reportService  *report.ReportService
	logger         *log.Logger
	statsService   *stats.StatsService
	profileService *profile.ProfileService
	authService    *auth.Auth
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
