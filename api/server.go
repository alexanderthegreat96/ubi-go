package api

import (
	"alexanderthegreat96/ubi-go/internal/auth"
	"alexanderthegreat96/ubi-go/internal/profile"
	"alexanderthegreat96/ubi-go/internal/report"
	"alexanderthegreat96/ubi-go/internal/stats"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	idleTimeout       = 2 * time.Minute

	// The longest request is a /stats whose last batch starts just before
	// statsBatchBudget is used up. The rest covers that batch, which can take
	// over a minute with all retries and a session renewal.
	writeTimeout = statsBatchBudget + 2*time.Minute

	// Shorter than stop_grace_period in docker-compose.yml, after which Docker
	// kills the process.
	shutdownTimeout = 20 * time.Second
)

type Server struct {
	mux      *http.ServeMux
	logger   *log.Logger
	handlers *Handlers
	keys     KeyValidator
	port     int
}

// NewServer sets up the API. A nil keys validator disables API key authentication.
func NewServer(logger *log.Logger, statsService *stats.StatsService, reportService *report.ReportService, profileService *profile.ProfileService, authService *auth.Auth, keys KeyValidator, port int) *Server {
	mux := http.NewServeMux()
	handlers := NewHandlers(logger, statsService, reportService, profileService, authService)

	s := &Server{
		mux:      mux,
		logger:   logger,
		handlers: handlers,
		keys:     keys,
		port:     port,
	}

	s.setupRoutes()
	return s
}

func (s *Server) setupRoutes() {
	s.mux.HandleFunc("/", s.handlers.RootAPIInfo)
	s.mux.HandleFunc("/report", s.handlers.ReportHandler)
	s.mux.HandleFunc("/health", s.handlers.HealthCheck)
	s.mux.HandleFunc("/ready", s.handlers.ReadyCheck)
	s.mux.HandleFunc("/profile", s.handlers.GetProfile)
	s.mux.HandleFunc("/stats", s.handlers.GetStats)
	s.mux.HandleFunc("/statscard", s.handlers.GetStatsCard)
	s.mux.HandleFunc("/games", s.handlers.GetGames)
	s.mux.HandleFunc("/username/check", s.handlers.CheckUsernameAvailability)

	s.logger.Println("Routes configured")
}

// Handler returns the routes wrapped in all middleware. CORS runs before
// authentication because browsers send preflight requests without the key.
// Recovery runs inside logging, so a panic is logged as the 500 it became.
func (s *Server) Handler() http.Handler {
	var handler http.Handler = s.mux
	if s.keys != nil {
		handler = APIKeyMiddleware(s.keys, s.logger)(handler)
	}
	handler = CORSMiddleware(handler)
	handler = RecoveryMiddleware(s.logger)(handler)
	return LoggingMiddleware(s.logger)(handler)
}

// Start serves until the server fails. Use Run to be able to stop it.
func (s *Server) Start() error {
	return s.Run(context.Background())
}

// Run serves until ctx is cancelled, then lets running requests finish for up to
// shutdownTimeout. It returns nil after a clean shutdown.
func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", s.port))
	if err != nil {
		return err
	}
	s.logger.Printf("API server listening on %s", listener.Addr())
	return s.serve(ctx, listener)
}

func (s *Server) serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          s.logger,
	}

	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	s.logger.Println("Shutting down, waiting for running requests...")
	// ctx is already cancelled, so the deadline needs a context of its own.
	deadline, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(deadline); err != nil {
		return errors.Join(fmt.Errorf("shutdown did not finish cleanly: %w", err), server.Close())
	}
	return nil
}
